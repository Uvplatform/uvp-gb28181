package security

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func trendEvent(at time.Time, action Action, count int64) EventAggregate {
	return EventAggregate{BucketAt: at.Truncate(time.Minute), SourceIP: "192.0.2.1", Transport: "UDP", Method: "REGISTER", Action: action, Count: count, FirstSeenAt: at, LastSeenAt: at}
}

func TestTrendReadsPersistedHistoryBeyondRestoredDetailLimit(t *testing.T) {
	ctx := context.Background()
	db := newSecurityStoreTestDB(t)
	store := NewGormStore(db)
	now := time.Date(2026, 12, 27, 16, 17, 33, 0, time.Local)
	rows := []securityEventRow{}
	for i := 0; i < 600; i++ {
		event := trendEvent(now, ActionDrop, 2)
		event.SourceIP = fmt.Sprintf("192.0.%d.%d", i/250, i%250+1)
		rows = append(rows, eventRow(event))
	}
	require.NoError(t, db.CreateInBatches(&rows, 40).Error)
	require.NoError(t, store.IncrementEvents(ctx, []EventAggregate{
		trendEvent(now.Add(-7*24*time.Hour), ActionBan, 8000),
		trendEvent(now.Add(-6*24*time.Hour), ActionBan, 9),
		trendEvent(now.Add(-23*time.Hour), ActionDrop, 12),
		trendEvent(now.Add(-59*time.Minute).UTC(), ActionBan, 3),
		trendEvent(now.Add(-58*time.Minute), ActionDrop, 5),
		trendEvent(now.Add(time.Minute), ActionDrop, 9000),
	}))
	r, err := NewPersistentRuntime(ctx, store, &fakeClock{now: now}, NewUnsupportedFirewallClient(), nil)
	require.NoError(t, err)
	defer func() { require.NoError(t, r.Close(ctx)) }()
	require.Len(t, r.Events(), 500)
	for _, tc := range []struct {
		period, step     time.Duration
		detected, banned int64
	}{
		{time.Hour, time.Minute, 1208, 3},
		{24 * time.Hour, 5 * time.Minute, 1220, 3},
		{7 * 24 * time.Hour, time.Hour, 1229, 12},
		{time.Hour, time.Minute, 1208, 3},
	} {
		series, err := r.Trend(ctx, tc.period, tc.step)
		require.NoError(t, err)
		require.True(t, series.Persistent)
		require.Equal(t, now, series.AsOf)
		require.Equal(t, now.Truncate(time.Minute).Add(time.Minute-tc.period), series.From)
		require.Equal(t, series.From.Truncate(tc.step), series.Points[0].BucketAt)
		require.Equal(t, now.Truncate(tc.step), series.Points[len(series.Points)-1].BucketAt)
		var detected, banned int64
		for i, point := range series.Points {
			require.Equal(t, series.Points[0].BucketAt.Add(time.Duration(i)*tc.step), point.BucketAt)
			detected += point.Detected
			banned += point.Banned
		}
		require.Equal(t, tc.detected, detected)
		require.Equal(t, tc.banned, banned)
		require.Zero(t, series.Points[len(series.Points)/2].Detected)
		require.EqualValues(t, 1200, series.Points[len(series.Points)-1].Detected)
	}
}

func TestTrendRefreshesCommittedMinutesOnceAndRecoversFromQueryFailure(t *testing.T) {
	ctx := context.Background()
	store := NewGormStore(newSecurityStoreTestDB(t))
	now := time.Date(2026, 12, 27, 16, 17, 33, 0, time.Local)
	r, err := NewPersistentRuntime(ctx, store, &fakeClock{now: now}, NewUnsupportedFirewallClient(), nil)
	require.NoError(t, err)
	defer func() { require.NoError(t, r.Close(ctx)) }()
	before, err := r.Trend(ctx, time.Hour, time.Minute)
	require.NoError(t, err)
	require.Len(t, before.Points, 60)
	require.Zero(t, before.Points[59].Detected)
	r.recordAggregate(trendEvent(now, ActionDrop, 7))
	r.recordAggregate(trendEvent(now.Add(-time.Minute), ActionBan, 2))
	require.NoError(t, r.persist.Close(ctx)) // drain the real writer, including the delayed minute
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = r.Trend(canceled, time.Hour, time.Minute)
	require.ErrorIs(t, err, context.Canceled)
	for i := 0; i < 2; i++ {
		current, err := r.Trend(ctx, time.Hour, time.Minute)
		require.NoError(t, err)
		require.EqualValues(t, 7, current.Points[59].Detected)
		require.EqualValues(t, 0, current.Points[59].Banned)
		require.EqualValues(t, 2, current.Points[58].Banned)
	}
	delta := []EventAggregate{trendEvent(now.Add(-time.Minute), ActionBan, 1)}
	require.NoError(t, store.IncrementEvents(ctx, delta))
	r.trend.committed(delta)
	current, err := r.Trend(ctx, time.Hour, time.Minute)
	require.NoError(t, err)
	require.EqualValues(t, 3, current.Points[58].Banned)
	require.EqualValues(t, 7, current.Points[59].Detected)
}

func TestMemoryTrendSurvivesDetailEviction(t *testing.T) {
	p := DefaultPolicy()
	p.MaxEventKeys = 1
	now := time.Now()
	r := NewRuntime(p, &fakeClock{now: now}, nil, nil)
	r.recordAggregate(trendEvent(now.Add(-59*time.Minute), ActionBan, 2))
	r.recordAggregate(trendEvent(now, ActionDrop, 4))
	require.Len(t, r.Events(), 1)
	series, err := r.Trend(context.Background(), time.Hour, time.Minute)
	require.NoError(t, err)
	require.False(t, series.Persistent)
	require.EqualValues(t, 2, series.Points[0].Banned)
	require.EqualValues(t, 4, series.Points[59].Detected)
	_, err = r.Trend(context.Background(), time.Hour, 0)
	require.Error(t, err)
}
