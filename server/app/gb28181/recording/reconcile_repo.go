package recording

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm"
)

type ReconcileCandidate struct {
	NodeID    int64
	VHost     string
	App       string
	Stream    string
	SessionID *uint64
	ChannelID uint
	DeviceID  string
}

type ReconcileUnitResult struct {
	Discovered int
	Inserted   int
	Updated    int
	Missing    int
}

func (r *GormRepo) ListReconcileCandidates(ctx context.Context) ([]ReconcileCandidate, error) {
	var sessions []models.GbRecordingSession
	if err := r.db.WithContext(ctx).Order("id").Find(&sessions).Error; err != nil {
		return nil, err
	}
	var channels []models.GbChannel
	if err := r.db.WithContext(ctx).Unscoped().Where("stream_id IS NOT NULL AND stream_id <> ''").Order("id").Find(&channels).Error; err != nil {
		return nil, err
	}
	result := make([]ReconcileCandidate, 0, len(sessions)+len(channels))
	seen := make(map[string]int)
	for i := range sessions {
		session := sessions[i]
		candidate := ReconcileCandidate{NodeID: session.NodeID, VHost: session.VHost, App: session.App, Stream: session.Stream, SessionID: &session.ID, ChannelID: session.ChannelID, DeviceID: session.DeviceID}
		seen[reconcileCandidateKey(candidate)] = len(result)
		result = append(result, candidate)
	}
	for i := range channels {
		channel := channels[i]
		candidate := ReconcileCandidate{VHost: models.DefaultRecordingVHost, App: models.DefaultRecordingApp, Stream: channel.StreamID, ChannelID: channel.ID, DeviceID: channel.DeviceID}
		key := reconcileCandidateKey(candidate)
		if _, exists := seen[key]; exists {
			continue
		}
		result = append(result, candidate)
	}
	return result, nil
}

func reconcileCandidateKey(candidate ReconcileCandidate) string {
	return fmt.Sprintf("%d\x00%s\x00%s\x00%s", candidate.NodeID, candidate.VHost, candidate.App, candidate.Stream)
}

func (r *GormRepo) SaveReconcileState(ctx context.Context, state *models.GbRecordingReconcileState) error {
	return r.db.WithContext(ctx).Save(state).Error
}

// BackfillAttribution 回填历史录像缺失的归属名称（设备名/通道名/编码/部门）。
//
// ⛔ 为什么需要它：归属名称只在 `loadRecordingSnapshots` **写入那一刻**快照一次。
// 早期版本有两个缺陷叠加：
//
//	① `if result.Error == nil` 判据在装了 `MaskNotDataError` 的生产环境里恒真
//	   ⇒ 通道查不到时拿零值覆盖归属（见 file_upsert.go 的注释）；
//	② `channel_id` 存的是 `gb_channel` 自增主键，通道行被删后主键关联彻底失效。
//
// ⇒ 存量库里已经有一批 `channel_name` / `device_name` 为空的记录，
// 光修写入路径救不回来（那些文件不会再被重新写一遍）。
//
// 这里按 `channel_code`（国标通道编码，稳定标识）反查通道与设备并回填。
// 实测开发库：有编码的记录 100% 能反查回通道与设备。
//
// 幂等：只更新"当前为空"的字段，已经有值的绝不覆盖（避免把用户改过的名字刷掉）。
func (r *GormRepo) BackfillAttribution(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 500
	}
	var files []models.GbRecordingFile
	// 条件：有 channel_code 可供反查，且至少缺一项名称，或 channel_id 指向了已不存在的
	// 通道行（名称早就填过、只是主键后来失效的行也要修）。
	err := r.db.WithContext(ctx).
		Where("channel_code <> ''").
		Where("(channel_name = '' OR device_name = '' OR NOT EXISTS (SELECT 1 FROM gb_channel c WHERE c.id = gb_recording_file.channel_id AND c.channel_id = gb_recording_file.channel_code))").
		Order("id ASC").Limit(limit).Find(&files).Error
	if err != nil {
		return 0, err
	}
	updated := 0
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i := range files {
			file := files[i]
			// 复用写入路径的同一套解析逻辑，保证"回填"与"新写"口径一致
			before := file
			if err := loadRecordingSnapshots(tx, &file); err != nil {
				return err
			}
			updates := map[string]any{}
			if before.ChannelName == "" && file.ChannelName != "" {
				updates["channel_name"] = file.ChannelName
			}
			if before.DeviceName == "" && file.DeviceName != "" {
				updates["device_name"] = file.DeviceName
			}
			if before.ChannelCode == "" && file.ChannelCode != "" {
				updates["channel_code"] = file.ChannelCode
			}
			// 主键已失效但反查到了 ⇒ 顺手修正成有效行的主键
			if before.ChannelID != file.ChannelID {
				updates["channel_id"] = file.ChannelID
			}
			// channel 归属的 owner_id 与 channel_id 同值，跟着一起修
			if before.OwnerType != models.RecordingOwnerPushIngest && before.OwnerID != uint64(file.ChannelID) {
				updates["owner_id"] = file.ChannelID
			}
			if before.DeviceID == "" && file.DeviceID != "" {
				updates["device_id"] = file.DeviceID
			}
			if len(updates) == 0 {
				continue
			}
			if err := tx.Model(&models.GbRecordingFile{}).Where("id = ?", file.ID).Updates(updates).Error; err != nil {
				return err
			}
			updated++
		}
		return nil
	})
	return updated, err
}

func (r *GormRepo) ApplyReconcileUnit(ctx context.Context, candidate ReconcileCandidate, recordDate time.Time, files []zlm.MP4RecordFile, now time.Time) (ReconcileUnitResult, error) {
	result := ReconcileUnitResult{}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		seen := make(map[string]struct{}, len(files))
		for _, listed := range files {
			key := BuildFileKey(candidate.NodeID, listed.FilePath)
			seen[key] = struct{}{}
			date := recordDate
			file := &models.GbRecordingFile{
				SessionID: candidate.SessionID, ChannelID: candidate.ChannelID, DeviceID: candidate.DeviceID,
				NodeID: candidate.NodeID, VHost: candidate.VHost, App: candidate.App, Stream: candidate.Stream,
				FileKey: key, FileName: listed.FileName, FilePath: listed.FilePath, Folder: listed.Folder, URL: listed.URL,
				MetadataState: models.RecordingMetadataPartial, Source: models.RecordingFileSourceReconcile,
				RecordDate: &date, DiscoveredAt: now, LastSeenAt: &now, UpdatedAt: now,
			}
			// 重启期间漏掉 on_record_mp4 回调的文件只能靠对账发现；先从文件名
			// 恢复时间信息，避免开始时间为空导致按时间范围/按通道查询不到。
			if startTime, timeLen := parseReconcileFileTimes(listed.FileName, date); startTime != nil {
				file.StartTime = startTime
				if timeLen != nil {
					file.TimeLen = timeLen
					file.MetadataState = models.RecordingMetadataComplete
				}
			}
			if err := loadRecordingSnapshots(tx, file); err != nil {
				return err
			}
			created, updated, err := upsertCatalogFile(tx, file, now)
			if err != nil {
				return err
			}
			result.Discovered++
			if created {
				if err := r.indexStorage(tx, file, now); err != nil {
					return err
				}
				result.Inserted++
			}
			if updated {
				result.Updated++
			}
		}

		var existing []models.GbRecordingFile
		query := tx.Where("node_id = ? AND vhost = ? AND app = ? AND stream = ? AND record_date = ?", candidate.NodeID, candidate.VHost, candidate.App, candidate.Stream, recordDate)
		if r.storage != nil {
			query = query.Where("NOT EXISTS (SELECT 1 FROM gb_storage_job sj WHERE sj.file_id=gb_recording_file.id AND sj.released=1)")
		}
		if err := query.Find(&existing).Error; err != nil {
			return err
		}
		for i := range existing {
			file := existing[i]
			if _, found := seen[file.FileKey]; found {
				continue
			}
			misses := file.ReconcileMissCount + 1
			updates := map[string]any{"reconcile_miss_count": misses, "updated_at": now}
			if misses >= 2 && file.MissingAt == nil {
				updates["missing_at"] = now
				result.Missing++
			}
			if err := tx.Model(&models.GbRecordingFile{}).Where("id = ?", file.ID).Updates(updates).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return result, err
}

// RepairMetadata rotates through incomplete rows so one damaged file cannot
// block the rest of the window. Never change attribution or overwrite a hook
// that arrived while the media node was serving the range requests.
func (r *GormRepo) RepairMetadata(ctx context.Context, client ContentDownloader, nodeID int64, start, end time.Time, after uint64) (uint64, error) {
	const limit = 128
	var files []models.GbRecordingFile
	pending := func(tx *gorm.DB) *gorm.DB {
		return tx.Where("node_id = ? AND source = ? AND metadata_state = ? AND missing_at IS NULL AND reconcile_miss_count = 0 AND start_time IS NOT NULL", nodeID, models.RecordingFileSourceReconcile, models.RecordingMetadataPartial)
	}
	q := pending(r.db.WithContext(ctx)).Where("record_date >= ? AND record_date < ?", start, end.AddDate(0, 0, 1))
	if err := q.Where("id > ?", after).Order("id").Limit(limit).Find(&files).Error; err != nil {
		return after, err
	}
	if len(files) == 0 && after != 0 {
		return r.RepairMetadata(ctx, client, nodeID, start, end, 0)
	}
	budget, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for i := range files {
		if budget.Err() != nil {
			return after, ctx.Err()
		}
		f := &files[i]
		after = f.ID
		size, ms, ok := ProbeMP4(budget, client, f.FilePath)
		if !ok {
			continue
		}
		seconds, bytes := float64(ms)/1000, uint64(size)
		f.TimeLen, f.FileSize, f.MetadataState = &seconds, &bytes, models.RecordingMetadataComplete
		err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			result := pending(tx.Model(&models.GbRecordingFile{})).Where("id=? AND file_key=?", f.ID, f.FileKey).
				Updates(map[string]any{"file_size": bytes, "time_len": seconds, "metadata_state": models.RecordingMetadataComplete})
			if result.Error != nil || result.RowsAffected == 0 {
				return result.Error
			}
			return r.indexStorage(tx, f, r.currentTime())
		})
		if err != nil {
			return after, err
		}
	}
	if len(files) < limit {
		return 0, nil
	}
	return after, nil
}
