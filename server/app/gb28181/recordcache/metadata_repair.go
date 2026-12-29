package recordcache

import (
	"context"
	"time"

	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/recording"
)

// Older tasks may have succeeded on a file name alone. Repair these separately
// from the playback loop and list requests. Never touch ownership, favorites,
// task state or retention while waiting on a node.
func (s *Service) repairOldCaches(parent context.Context, repo *GormRepo) {
	defer s.wg.Done()
	ctx, cancel := context.WithCancel(s.lifecycle)
	defer cancel()
	stop := context.AfterFunc(parent, cancel)
	defer stop()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	var cursor uint64
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			batch, done := context.WithTimeout(ctx, 15*time.Second)
			cursor = s.repairCacheBatch(batch, repo, cursor)
			done()
			if cursor == 0 {
				timer.Reset(15 * time.Minute)
			} else {
				timer.Reset(time.Minute)
			}
		}
	}
}

func (s *Service) repairCacheBatch(ctx context.Context, repo *GormRepo, after uint64) uint64 {
	const limit = 20
	var tasks []gbmodels.GbRecordCacheTask
	query := repo.db.WithContext(ctx).Where("state=? AND file_size=0 AND node_id>0 AND id>?", gbmodels.RecordCacheStateSucceeded, after)
	if err := query.Order("id").Limit(limit).Find(&tasks).Error; err != nil {
		return after
	}
	for i := range tasks {
		if ctx.Err() != nil {
			return after
		}
		task := &tasks[i]
		after = task.ID
		if !s.repairCacheMetadata(ctx, task) {
			continue
		}
		// A concurrent expiry or deletion wins over the background repair.
		if err := repo.db.WithContext(ctx).Model(&gbmodels.GbRecordCacheTask{}).
			Where("id=? AND task_id=? AND state=? AND file_size=0", task.ID, task.TaskID, gbmodels.RecordCacheStateSucceeded).
			Updates(map[string]any{"file_size": task.FileSize, "cached_bytes": task.CachedBytes, "segments": task.Segments}).Error; err != nil {
			return after
		}
	}
	if len(tasks) < limit {
		return 0
	}
	return after
}

func (s *Service) repairCacheMetadata(ctx context.Context, task *gbmodels.GbRecordCacheTask) bool {
	client, err := s.recorderFor(task.NodeID)
	if err != nil {
		return false
	}
	segments := task.DecodeSegments()
	var total uint64
	for i := range segments {
		seg := &segments[i]
		seg.Parts = seg.Sources()
		if len(seg.Parts) == 0 {
			return false
		}
		for j := range seg.Parts {
			part := &seg.Parts[j]
			if part.Size > 0 && part.MS > 0 {
				continue
			}
			size, ms, ok := recording.ProbeMP4(ctx, client, part.Path)
			if !ok {
				return false
			}
			part.Size, part.MS = size, ms
		}
		recomputeSegment(seg)
		total += uint64(seg.Size)
	}
	if total == 0 || task.EncodeSegments(segments) != nil {
		return false
	}
	task.FileSize, task.CachedBytes = total, total
	return true
}
