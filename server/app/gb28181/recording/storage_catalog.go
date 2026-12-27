package recording

import (
	"context"
	"strconv"

	"uvplatform.com/uvp-gb28181/app/gb28181/models"
)

type ReplicaDTO struct {
	Policy     string `json:"policy"`
	Original   bool   `json:"original"`
	Local      bool   `json:"local"`
	Remote     bool   `json:"remote"`
	State      string `json:"state"`
	LocalDays  int    `json:"localDays"`
	RemoteDays int    `json:"remoteDays"`
}

func (s *CatalogService) StopStorage() error { return s.storage.Stop() }
func (s *Storage) job(ctx context.Context, id uint64) (StorageJob, error) {
	var j StorageJob
	err := s.db.WithContext(ctx).Where("file_id=?", id).Limit(1).Find(&j).Error
	return j, err
}

func (s *CatalogService) checkAvailability(ctx context.Context, f *models.GbRecordingFile, n catalogNodeSnapshot) error {
	err := catalogAvailabilityError(CatalogAvailability(*f, n.known, n.offline, n.accessible))
	if err != nil && s.storage != nil {
		j, e := s.storage.job(ctx, f.ID)
		if e != nil {
			return e
		}
		if len(j.readyPools()) > 0 {
			return nil
		}
	}
	return err
}

func (s *CatalogService) contentReader(ctx context.Context, f *models.GbRecordingFile) (ContentDownloader, error) {
	var source ContentDownloader
	if n, ok := s.nodes.Get(f.NodeID); ok {
		source = s.newDownloader(n)
	}
	if s.storage != nil {
		j, e := s.storage.job(ctx, f.ID)
		if e != nil {
			return nil, e
		}
		if len(j.readyPools()) > 0 {
			n := s.nodeSnapshot()
			if f.MissingAt != nil || CatalogAvailability(*f, n.known, n.offline, n.accessible) != AvailabilityAvailable {
				source = nil
			}
			return replicaReader{s.storage, j, source}, nil
		}
	}
	if source == nil {
		return nil, ErrCatalogNodeMissing
	}
	return source, nil
}

func (s *CatalogService) enrichStorage(ctx context.Context, files []FileDTO) error {
	if s.storage == nil || len(files) == 0 {
		return nil
	}
	index := map[uint64]int{}
	ids := make([]uint64, len(files))
	for i, f := range files {
		ids[i], _ = strconv.ParseUint(f.ID, 10, 64)
		index[ids[i]] = i
	}
	var jobs []StorageJob
	if e := s.storage.db.WithContext(ctx).Where("file_id IN ?", ids).Find(&jobs).Error; e != nil {
		return e
	}
	for _, j := range jobs {
		i := index[j.FileID]
		f := &files[i]
		f.Storage = &ReplicaDTO{Policy: j.PolicyName, Original: j.Released == 0 && f.MissingAt == nil, Local: j.LocalReady == 1, Remote: j.RemoteReady == 1, State: j.State, LocalDays: j.LocalDays, RemoteDays: j.RemoteDays}
		if len(j.readyPools()) > 0 {
			f.Availability = AvailabilityAvailable
			f.MissingAt = nil
		}
		if j.SizeBytes > 0 {
			n := uint64(j.SizeBytes)
			f.FileSize = &n
		}
		f.RetentionDays = max(j.LocalDays, j.RemoteDays)
		expiry := j.EndAt.AddDate(0, 0, f.RetentionDays)
		f.ExpiresAt = &expiry
	}
	return nil
}
