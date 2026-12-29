package recordcache

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/mp4join/mp4fixture"
)

func TestCacheWithNoHookUsesMovieMetadataOrFails(t *testing.T) {
	for _, valid := range []bool{true, false} {
		h := newHarness(t, 4, 80*time.Millisecond)
		task := h.create(t, 0)
		h.service.Tick(context.Background())
		h.recorder.addFile("pb-stream-1", "seg.mp4", 0, 0)
		data := mp4fixture.Fragment(mp4fixture.Spec{Samples: 2, Handlers: []string{"vide"}})
		if valid {
			h.recorder.serve("rtp/pb-stream-1/seg.mp4", data)
		}
		h.playback.dropSessions()
		h.service.Tick(context.Background())
		row := h.waitMerge(t, task.TaskID)
		if valid {
			require.Equal(t, gbmodels.RecordCacheStateSucceeded, row.State)
			require.EqualValues(t, len(data), row.FileSize)
			require.Equal(t, 80*time.Millisecond, row.CachedMediaDuration())
			require.NotEmpty(t, row.DecodeSegments()[0].End)
		} else {
			require.Equal(t, gbmodels.RecordCacheStateFailed, row.State)
			require.Contains(t, row.LastError, "时长")
			require.Zero(t, row.FileSize)
		}
	}
}

func TestRepairOldCachePreservesTaskAndFavorite(t *testing.T) {
	repo, db := newFavoriteRepo(t)
	h := newHarness(t, 4, time.Minute)
	row := favoriteRow(t, db, "old", gbmodels.RecordCacheStateSucceeded, true, h.now.Add(time.Hour))
	row.NodeID = 1
	require.NoError(t, row.AppendSegment(gbmodels.RecordCacheSegment{Stream: "pb-old", Name: "old.mp4", Path: "/old.mp4", Start: row.StartTime.Format(time.RFC3339)}))
	require.NoError(t, repo.Update(context.Background(), row))
	data := mp4fixture.Fragment(mp4fixture.Spec{Samples: 2, Handlers: []string{"vide"}})
	h.recorder.serve("/old.mp4", data)
	h.service.repairCacheBatch(context.Background(), repo, 0)
	stored, err := repo.FindByTaskID(context.Background(), "old", nil)
	require.NoError(t, err)
	require.True(t, stored.Favorite)
	require.EqualValues(t, len(data), stored.CachedBytes)
	require.EqualValues(t, len(data), stored.FileSize)
	require.EqualValues(t, 80, stored.DecodeSegments()[0].MS)
	require.NotEmpty(t, stored.DecodeSegments()[0].End)
	require.Equal(t, row.State, stored.State)
	h.service.repairCacheBatch(context.Background(), repo, 0)
	require.Len(t, h.recorder.downloadHits, 1)
}
