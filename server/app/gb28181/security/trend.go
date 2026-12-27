package security

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// TrendPoint counts event occurrences, not rows or distinct origins. A ban
// counts once when created; subsequent hits are detected events only.
type TrendPoint struct {
	BucketAt time.Time `json:"bucketAt"`
	Detected int64     `json:"detected"`
	Banned   int64     `json:"banned"`
}

type Trend struct {
	From          time.Time    `json:"from"`
	AsOf          time.Time    `json:"asOf"`
	BucketSeconds int64        `json:"bucketSeconds"`
	Points        []TrendPoint `json:"points"`
	Persistent    bool         `json:"persistent"`
}

func (s *GormStore) TrendMinutes(ctx context.Context, from, until time.Time) ([]TrendPoint, error) {
	// bucket_at is already minute-aligned and leads the event table's unique index.
	// SQLite sorts timestamp text by wall time. Ban hits can be UTC while other
	// events use local time, so include both ranges and filter by instant below.
	query := s.db.WithContext(ctx).Model(&securityEventRow{})
	if s.db.Name() == "sqlite" {
		const format = "2006-01-02 15:04:05"
		query = query.Where("(bucket_at >= ? AND bucket_at < ?) OR (bucket_at >= ? AND bucket_at < ?)",
			from.Local().Format(format), until.Local().Format(format), from.UTC().Format(format), until.UTC().Format(format))
	} else {
		query = query.Where("bucket_at >= ? AND bucket_at < ?", from, until)
	}
	var rows []TrendPoint
	err := query.Select("bucket_at, SUM(count) AS detected, SUM(CASE WHEN action = ? THEN count ELSE 0 END) AS banned", string(ActionBan)).
		Group("bucket_at").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := rows[:0]
	for _, row := range rows {
		if !row.BucketAt.Before(from) && row.BucketAt.Before(until) {
			result = append(result, row)
		}
	}
	return result, nil
}

const trendRetention = 7 * 24 * time.Hour

// One cache per runtime, independent of the bounded detail list. Only chart
// readers wait for SQL. The persistence worker marks late commits atomically.
type trendHistory struct {
	mu                  sync.Mutex
	minutes             map[int64]TrendPoint
	from, until, loaded time.Time
	dirty               atomic.Int64
}

func (h *trendHistory) committed(items []EventAggregate) {
	if len(items) == 0 {
		return
	}
	first := items[0].BucketAt.Unix()
	for _, item := range items[1:] {
		first = min(first, item.BucketAt.Unix())
	}
	for {
		previous := h.dirty.Load()
		if previous != 0 && previous <= first {
			return
		}
		if h.dirty.CompareAndSwap(previous, first) {
			return
		}
	}
}

func (h *trendHistory) add(row TrendPoint) {
	if h.minutes == nil {
		h.minutes = make(map[int64]TrendPoint)
	}
	key := row.BucketAt.Unix()
	old := h.minutes[key]
	row.Detected += old.Detected
	row.Banned += old.Banned
	h.minutes[key] = row
}

// The memory-only fallback has no SQL writer. Keep a bounded rolling series
// even if thousands of distinct sources evict detail rows within a minute.
func (h *trendHistory) record(item EventAggregate) {
	h.mu.Lock()
	defer h.mu.Unlock()
	row := TrendPoint{BucketAt: item.BucketAt, Detected: item.Count}
	if item.Action == ActionBan {
		row.Banned = item.Count
	}
	if h.until.Before(item.BucketAt) {
		h.until = item.BucketAt
		cutoff := h.until.Add(-trendRetention).Unix()
		if len(h.minutes) >= int(trendRetention/time.Minute) {
			for key := range h.minutes {
				if key <= cutoff {
					delete(h.minutes, key)
				}
			}
		}
	}
	if item.BucketAt.After(h.until.Add(-trendRetention)) {
		h.add(row)
	}
}

func (h *trendHistory) refresh(ctx context.Context, store Store, from, until, now time.Time) error {
	// Full reads are needed only for a wider period, time jumps or an occasional
	// refresh of historical data. Normal polls re-read just the changed suffix.
	start := h.until
	full := h.from.IsZero() || from.Before(h.from) || until.Before(h.until) || now.Sub(h.loaded) >= 5*time.Minute
	dirty := h.dirty.Swap(0)
	if full {
		start = from
	} else if dirty != 0 && dirty < start.Unix() {
		start = time.Unix(max(dirty, h.from.Unix()), 0).In(now.Location())
	}
	if !start.Before(until) {
		return nil
	}
	rows, err := store.TrendMinutes(ctx, start, until)
	if err != nil {
		h.from = time.Time{} // retry the entire requested range on the next poll
		return err
	}
	if full {
		h.minutes = make(map[int64]TrendPoint, len(rows))
		h.from, h.loaded = from, now
	} else {
		for at := start; at.Before(h.until); at = at.Add(time.Minute) {
			delete(h.minutes, at.Unix())
		}
	}
	for _, row := range rows {
		h.add(row)
	}
	h.until = until
	return nil
}

func (r *Runtime) Trend(ctx context.Context, duration, step time.Duration) (Trend, error) {
	if duration < time.Minute || duration > trendRetention || step < time.Minute || step > duration || duration%time.Minute != 0 || step%time.Minute != 0 {
		return Trend{}, errors.New("invalid security trend window")
	}
	h := &r.trend
	h.mu.Lock()
	defer h.mu.Unlock()
	now := r.clock.Now()
	until := now.Truncate(time.Minute).Add(time.Minute)
	from := until.Add(-duration)
	if r.store != nil {
		if err := h.refresh(ctx, r.store, from, until, now); err != nil {
			return Trend{}, err
		}
	}
	first := from.Truncate(step)
	result := Trend{From: from, AsOf: now, BucketSeconds: int64(step / time.Second), Persistent: r.store != nil}
	for at := first; at.Before(until); at = at.Add(step) {
		result.Points = append(result.Points, TrendPoint{BucketAt: at})
	}
	for at := from; at.Before(until); at = at.Add(time.Minute) {
		row := h.minutes[at.Unix()]
		bucket := &result.Points[at.Sub(first)/step]
		bucket.Detected += row.Detected
		bucket.Banned += row.Banned
	}
	return result, nil
}
