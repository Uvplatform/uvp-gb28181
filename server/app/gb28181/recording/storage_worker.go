package recording

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/node"
)

type transfer struct {
	cancel  context.CancelFunc
	percent atomic.Int64
}

type metered struct {
	io.Reader
	meter      *transfer
	total      *atomic.Int64
	done, size int64
	ctx        context.Context
}

func (m *metered) Read(buf []byte) (int, error) {
	if e := m.ctx.Err(); e != nil {
		return 0, e
	}
	n, e := m.Reader.Read(buf)
	m.total.Add(int64(n))
	m.done += int64(n)
	if m.size > 0 {
		m.meter.percent.Store(min(99, m.done*100/m.size))
	}
	return n, e
}

func (s *Storage) Start(c *CatalogService) {
	s.catalog = c
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	go func() {
		defer close(s.done)
		var wg sync.WaitGroup
		wg.Go(func() { s.monitorNFS(ctx) })
		slots := make(chan struct{}, 4)
		refill := make(chan struct{}, 1)
		samples := time.NewTicker(time.Hour)
		defer samples.Stop()
		s.sample(ctx, time.Now())
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		defer wg.Wait()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-samples.C:
				s.sample(ctx, now)
				continue
			case <-tick.C:
				s.speed.Store(s.bytes.Swap(0) / 2)
			case <-refill:
			}
			available := cap(slots) - len(slots)
			if available == 0 || ctx.Err() != nil {
				continue
			}
			var list []StorageJob
			if s.db.WithContext(ctx).Where("next_at <= ? AND state <> ?", time.Now(), "paused").Order("next_at, file_id").Limit(available+1).Find(&list).Error != nil {
				continue
			}
			// Drain bursts of simultaneously completed segments without imposing a
			// two-second delay on every batch. Idle queues still use the ticker.
			more := len(list) > available
			for _, j := range list[:min(available, len(list))] {
				slots <- struct{}{}
				wg.Add(1)
				go func() {
					defer wg.Done()
					_ = s.process(ctx, j, false)
					<-slots
					if more {
						select {
						case refill <- struct{}{}:
						default:
						}
					}
				}()
			}
		}
	}()
}

func (s *Storage) Stop() error {
	if s == nil || s.cancel == nil {
		return nil
	}
	s.cancel()
	select {
	case <-s.done:
		return nil
	case <-time.After(10 * time.Second):
		return errors.New("storage shutdown timeout")
	}
}

func (s *Storage) Action(ctx context.Context, id uint64, action string) error {
	db := s.db.WithContext(ctx).Model(&StorageJob{}).Where("file_id = ?", id)
	var r *gorm.DB
	switch action {
	case "pause":
		r = db.Where("purge_pending=0 AND state IN ?", []string{"queued", "running", "failed"}).Update("state", "paused")
		if r.RowsAffected > 0 {
			if m, ok := s.running.Load(id); ok {
				m.(*transfer).cancel()
			}
		}
	case "retry":
		r = db.Where("state IN ?", []string{"paused", "failed"}).Updates(map[string]any{"state": "queued", "next_at": time.Now(), "reason": "", "acknowledged": 0})
	case "ack":
		r = db.Where("state = ?", "failed").Update("acknowledged", 1)
	case "ackPool":
		r = s.db.WithContext(ctx).Model(&Pool{}).Where("id = ?", id).Update("acknowledged", 1)
	default:
		return errors.New("无效任务操作")
	}
	if r.Error != nil || r.RowsAffected == 0 {
		return errors.New("状态已变更，请刷新后重试")
	}
	return nil
}

func (s *Storage) process(parent context.Context, j StorageJob, manual bool) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Minute)
	defer cancel()
	m := &transfer{cancel: cancel}
	if _, busy := s.running.LoadOrStore(j.FileID, m); busy {
		return errors.New("任务执行中")
	}
	defer s.running.Delete(j.FileID)
	now := time.Now()
	// next_at doubles as a recovery lease for interrupted workers.
	query := s.db.WithContext(ctx).Model(&StorageJob{}).Where("file_id = ? AND state = ?", j.FileID, j.State)
	if manual {
		query = query.Where("state <> ? OR next_at <= ?", "running", now)
	} else {
		query = query.Where("next_at <= ? AND state <> ?", now, "paused")
	}
	claim := query.Updates(map[string]any{"state": "running", "next_at": now.Add(32 * time.Minute)})
	if claim.Error != nil || claim.RowsAffected != 1 {
		return errors.New("任务状态已变更")
	}
	j.State = "complete"
	j.NextAt = j.EndAt.AddDate(0, 0, max(j.LocalDays, j.RemoteDays))
	f, e := loadRow[models.GbRecordingFile](s.db.WithContext(ctx), j.FileID)
	if e == nil {
		e = s.advance(ctx, &j, &f, m, now, manual)
	} else {
		e = errors.New("读取录像索引失败")
	}
	if e == nil && j.State == "deleted" {
		return nil
	}
	if e != nil {
		j.Attempts++
		j.State = "failed"
		j.Reason = e.Error()
		j.Acknowledged = 0
		j.NextAt = now.Add(time.Second * time.Duration(15<<min(j.Attempts, 8)))
	} else {
		j.Reason = ""
		j.Attempts = 0
	}
	// A concurrent pause must not be overwritten on completion.
	done := s.db.Model(&StorageJob{}).Where("file_id = ? AND state = ?", j.FileID, "running").Select("*").Omit("file_id").Updates(&j)
	if done.Error != nil {
		return done.Error
	}
	return e
}

func (s *Storage) advance(ctx context.Context, j *StorageJob, f *models.GbRecordingFile, m *transfer, now time.Time, manual bool) error {
	db := s.db.WithContext(ctx)
	ld, rd := j.EndAt.AddDate(0, 0, j.LocalDays), j.EndAt.AddDate(0, 0, j.RemoteDays)
	if manual || j.Purge == 1 || (!now.Before(j.NextAt) && j.Digest != "" && (j.RemoteID == 0 || j.RemoteReady == 1 || j.RemoteDays < j.LocalDays)) {
		if j.Purge == 0 {
			r := db.Model(&StorageJob{}).Where("file_id=? AND state=?", j.FileID, "running").Update("purge_pending", 1)
			if r.Error != nil || r.RowsAffected != 1 {
				return errors.New("删除状态保存失败")
			}
			j.Purge = 1
		}
		if j.Released == 0 {
			if e := s.catalog.deleteOriginal(ctx, f); e != nil {
				return errors.New("源文件删除失败")
			}
			j.Released = 1
		}
		for _, id := range []uint64{j.LocalID, j.RemoteID} {
			if id == 0 {
				continue
			}
			if e := s.remove(ctx, id, j.ObjectName); e != nil {
				return e
			}
			if id == j.LocalID {
				j.LocalReady = 0
			} else {
				j.RemoteReady = 0
			}
		}
		e := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Delete(&models.GbRecordingFile{}, j.FileID).Error; err != nil {
				return err
			}
			return tx.Where("file_id = ?", j.FileID).Delete(&StorageJob{}).Error
		})
		if e == nil {
			j.State = "deleted"
		} else {
			return errors.New("清理录像索引失败")
		}
		return e
	}
	if j.LocalID == 0 && j.RemoteID == 0 {
		if now.Before(ld) {
			return nil
		}
		return s.advance(ctx, j, f, m, now, true)
	}
	hadLocal := j.LocalReady == 1
	if j.LocalID != 0 && j.LocalReady == 0 && j.Released == 0 {
		if e := s.copyTo(ctx, j, f, m, j.LocalID); e != nil {
			return e
		}
		j.LocalReady = 1
	}
	hadRemote := j.RemoteReady == 1
	if j.RemoteID != 0 && j.RemoteReady == 0 {
		if now.Before(j.TransferAt) {
			j.State = "queued"
			j.NextAt = j.TransferAt
		} else if j.RemoteDays >= j.LocalDays || now.Before(rd) || j.Digest == "" {
			if e := s.copyTo(ctx, j, f, m, j.RemoteID); e != nil {
				return e
			}
			j.RemoteReady = 1
		}
	}
	// Recheck the surviving copy at the actual eviction boundary.
	if hadRemote && !now.Before(ld) && (j.LocalReady == 1 || j.Released == 0) {
		d, e := s.open(ctx, j.RemoteID)
		if e != nil {
			return errors.New("远端不可达，保留本地副本")
		}
		e = s.verify(ctx, d, j, j.Digest)
		d.close()
		if e != nil {
			j.RemoteReady = 0
			return e
		}
	}
	if hadLocal && (j.Released == 0 || (j.RemoteReady == 1 && !now.Before(rd) && now.Before(ld))) {
		d, e := s.open(ctx, j.LocalID)
		if e != nil {
			return errors.New("本地存储不可达，保留其他副本")
		}
		e = s.verify(ctx, d, j, j.Digest)
		d.close()
		if e != nil {
			if j.Released == 0 {
				j.LocalReady = 0
			}
			return e
		}
	}
	// Commit the verified fallback before releasing anything on the media node.
	if j.Released == 0 && (j.LocalReady == 1 || (!now.Before(ld) && j.RemoteReady == 1)) {
		if err := s.checkpoint(ctx, j); err != nil {
			return err
		}
		if err := s.catalog.deleteOriginal(ctx, f); err != nil {
			return errors.New("副本已校验，源文件释放失败")
		}
		j.Released = 1
	}
	if j.LocalDays > 0 && now.Before(ld) {
		if ld.Before(j.NextAt) {
			j.NextAt = ld
		}
	} else if j.LocalReady == 1 && j.RemoteReady == 1 {
		if err := s.remove(ctx, j.LocalID, j.ObjectName); err != nil {
			return err
		}
		j.LocalReady = 0
	}
	if j.RemoteDays > 0 && now.Before(rd) {
		if rd.Before(j.NextAt) {
			j.NextAt = rd
		}
	} else if j.RemoteReady == 1 && now.Before(ld) {
		if j.LocalID == 0 {
			// The media node is the last remaining copy after remote retention expires.
			n, ok := s.catalog.nodes.Get(f.NodeID)
			if !ok || n.State == node.StateOffline || f.MissingAt != nil {
				return errors.New("媒体节点不可用，保留远端副本")
			}
			resp, e := s.catalog.newDownloader(n).DownloadFile(ctx, f.FilePath, "")
			if e != nil || resp == nil {
				return errors.New("源文件不可读，保留远端副本")
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != 200 || !validDigest(resp.Body, j.SizeBytes, j.Digest) {
				return errors.New("源文件校验失败，保留远端副本")
			}
		}
		if err := s.remove(ctx, j.RemoteID, j.ObjectName); err != nil {
			return err
		}
		j.RemoteReady = 0
	}
	return nil
}

func (s *Storage) checkpoint(ctx context.Context, j *StorageJob) error {
	r := s.db.WithContext(ctx).Model(&StorageJob{}).Where("file_id=? AND state=?", j.FileID, "running").Updates(map[string]any{"local_ready": j.LocalReady, "remote_ready": j.RemoteReady, "digest": j.Digest, "size_bytes": j.SizeBytes})
	if r.Error == nil && r.RowsAffected == 0 {
		// MySQL may report zero affected rows for an unchanged checkpoint.
		saved, e := s.job(ctx, j.FileID)
		if e != nil || saved.State != "running" || saved.LocalReady != j.LocalReady || saved.RemoteReady != j.RemoteReady || saved.Digest != j.Digest || saved.SizeBytes != j.SizeBytes {
			return errors.New("任务已暂停或状态已变更")
		}
	}
	if r.Error != nil {
		return errors.New("保存副本信息失败")
	}
	return nil
}

func (s *Storage) remove(ctx context.Context, id uint64, name string) error {
	d, e := s.open(ctx, id)
	if e != nil {
		return errors.New("无法连接存储资源")
	}
	defer d.close()
	if d.remove(ctx, name) != nil {
		return errors.New("副本删除失败，请检查权限")
	}
	return nil
}

func (s *Storage) copyTo(ctx context.Context, j *StorageJob, f *models.GbRecordingFile, m *transfer, id uint64) error {
	var original ContentDownloader
	if n, ok := s.catalog.nodes.Get(f.NodeID); ok && n.State != node.StateOffline {
		original = s.catalog.newDownloader(n)
	}
	resp, e := (replicaReader{s, *j, original}).DownloadFile(ctx, f.FilePath, "")
	if e != nil {
		return errors.New("源录像不可读，请检查媒体节点或本地副本")
	}
	defer func() { _ = resp.Body.Close() }()
	if j.SizeBytes <= 0 {
		j.SizeBytes, _ = strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	}
	if j.SizeBytes <= 0 || resp.Header.Get("Content-Length") != "" && resp.Header.Get("Content-Length") != strconv.FormatInt(j.SizeBytes, 10) {
		return errors.New("录像大小异常，保留源文件")
	}
	dest, e := s.open(ctx, id)
	if e != nil {
		return errors.New("无法打开目标存储")
	}
	defer dest.close()
	hash := sha256.New()
	r := &metered{Reader: io.TeeReader(resp.Body, hash), meter: m, total: &s.bytes, size: j.SizeBytes, ctx: ctx}
	if dest.put(ctx, j.ObjectName, r, j.SizeBytes) != nil || r.done != j.SizeBytes {
		return errors.New("写入失败，请检查容量、网络与权限")
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if j.Digest != "" && j.Digest != digest {
		return errors.New("源文件内容已变更")
	}
	if e = s.verify(ctx, dest, j, digest); e != nil {
		return e
	}
	j.Digest = digest
	return nil
}

func (s *Storage) verify(ctx context.Context, d *target, j *StorageJob, digest string) error {
	r, e := d.get(ctx, j.ObjectName, 0, j.SizeBytes, false)
	if e != nil {
		return errors.New("副本回读失败")
	}
	defer func() { _ = r.Close() }()
	if !validDigest(r, j.SizeBytes, digest) {
		return errors.New("副本完整性校验失败")
	}
	return nil
}

func validDigest(r io.Reader, size int64, digest string) bool {
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(r, size+1))
	return e == nil && n == size && hex.EncodeToString(h.Sum(nil)) == digest
}
