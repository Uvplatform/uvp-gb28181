package dashboard

import (
	"context"
	"sort"
	"time"
)

type PlayHistoryPoint struct {
	BucketStart time.Time `json:"bucketStart"`
	Success     uint64    `json:"success"`
	Failure     uint64    `json:"failure"`
	Started     uint64    `json:"started"`
	Rate        *float64  `json:"rate"`
}

type PlayHistorySummary struct {
	Attempts     uint64   `json:"attempts"`
	Success      uint64   `json:"success"`
	Failure      uint64   `json:"failure"`
	Started      uint64   `json:"started"`
	StaleStarted uint64   `json:"staleStarted"`
	Rate         *float64 `json:"rate"`
}

type CountDistribution struct {
	Key   string  `json:"key"`
	Count uint64  `json:"count"`
	Rate  float64 `json:"rate"`
}

// PlayLedgerRow 是点播台账里的一条明细（一次点播请求）。
// ⛔ 台账列出时间范围内全部点播记录（含进行中 / 超时未终态），
// 而 Summary.Attempts（成功率分母）只统计已有终态的成功 + 失败。
// 两者条数天然可以不同：前端必须把口径写在表头说明里，别让人拿去对账时误判。
type PlayLedgerRow struct {
	LifecycleID   string     `json:"lifecycleId"`
	DeviceCode    string     `json:"deviceCode"`
	DeviceName    string     `json:"deviceName"`
	ChannelCode   string     `json:"channelCode"`
	ChannelName   string     `json:"channelName"`
	Outcome       string     `json:"outcome"`
	FailureStage  string     `json:"failureStage"`
	ReasonCode    string     `json:"reasonCode"`
	ReasonMessage string     `json:"reasonMessage"`
	Reused        bool       `json:"reused"`
	NodeID        int64      `json:"nodeId"`
	NodeName      string     `json:"nodeName"`
	StreamID      string     `json:"streamId"`
	Stale         bool       `json:"stale"`
	StartedAt     time.Time  `json:"startedAt"`
	FinishedAt    *time.Time `json:"finishedAt"`
}

type PlayLedgerPage struct {
	Rows     []PlayLedgerRow `json:"rows"`
	Total    int             `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"pageSize"`
}

type PlayHistory struct {
	Range         HistoryRange        `json:"range"`
	From          time.Time           `json:"from"`
	To            time.Time           `json:"to"`
	BucketSeconds int64               `json:"bucketSeconds"`
	Timezone      string              `json:"timezone"`
	Points        []PlayHistoryPoint  `json:"points"`
	Summary       PlayHistorySummary  `json:"summary"`
	FailureStages []CountDistribution `json:"failureStages"`
	Reuse         []CountDistribution `json:"reuse"`
	Ledger        PlayLedgerPage      `json:"ledger"`
	Status        SectionStatus       `json:"status"`
	Coverage      Coverage            `json:"coverage"`
}

func (store *PlayAttemptStore) HistoryScoped(ctx context.Context, window HistoryWindow, page, pageSize int, scope QueryScope) (PlayHistory, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 10
	}
	if pageSize > 100 {
		pageSize = 100
	}
	result := PlayHistory{
		Range: window.Range, From: window.From, To: window.To,
		BucketSeconds: int64(window.Bucket.Seconds()), Timezone: window.Timezone,
		Points: []PlayHistoryPoint{}, FailureStages: []CountDistribution{}, Reuse: []CountDistribution{},
		Ledger: PlayLedgerPage{Rows: []PlayLedgerRow{}, Page: page, PageSize: pageSize},
		Status: StatusEmpty, Coverage: CoverageNotStarted,
	}
	type attemptRow struct {
		ID            uint64
		CorrelationID string
		DeviceCode    string
		DeviceName    string
		ChannelCode   string
		ChannelName   string
		Outcome       string
		FailureStage  string
		ReasonCode    string
		ReasonMessage string
		Reused        bool
		NodeID        int64
		NodeName      string
		StreamID      string
		StartedAt     time.Time
		FinishedAt    *time.Time
	}
	var rows []attemptRow
	dbQuery := store.db.WithContext(ctx).
		Table("gb_play_attempt AS attempt").
		Joins("JOIN gb_device ON gb_device.device_id = attempt.device_code AND gb_device.deleted_at IS NULL").
		Joins("LEFT JOIN gb_channel ON gb_channel.device_id = attempt.device_code AND gb_channel.channel_id = attempt.channel_code").
		// 节点名称来自 meta_node（节点被删时为 NULL，前端回退显示节点编号）
		Joins("LEFT JOIN meta_node ON meta_node.id = attempt.node_id").
		Select(`attempt.id, attempt.correlation_id, attempt.device_code,
			COALESCE(NULLIF(gb_device.alias, ''), NULLIF(gb_device.name, ''), attempt.device_code) AS device_name,
			attempt.channel_code,
			COALESCE(NULLIF(gb_channel.alias, ''), NULLIF(gb_channel.name, ''), attempt.channel_code) AS channel_name,
			attempt.outcome, attempt.failure_stage, attempt.reason_code, attempt.reason_message,
			attempt.reused, attempt.node_id, COALESCE(meta_node.name, '') AS node_name, attempt.stream_id, attempt.started_at, attempt.finished_at`).
		Where("attempt.started_at >= ? AND attempt.started_at <= ?", window.From, window.To)
	if scope != nil {
		dbQuery = scope(dbQuery)
	}
	if err := dbQuery.Order("attempt.started_at ASC, attempt.id ASC").Scan(&rows).Error; err != nil {
		return PlayHistory{}, err
	}

	pointTotals := make(map[int64]PlayHistoryPoint)
	failureStages := make(map[string]uint64)
	reuse := map[string]uint64{"new": 0, "reused": 0}
	staleCutoff := window.To.Add(-playAttemptStaleAfter)
	ledger := make([]PlayLedgerRow, 0, len(rows))
	for _, row := range rows {
		stale := row.Outcome == PlayOutcomeStarted && !row.StartedAt.After(staleCutoff)
		ledger = append(ledger, PlayLedgerRow{
			LifecycleID: row.CorrelationID, DeviceCode: row.DeviceCode, DeviceName: row.DeviceName,
			ChannelCode: row.ChannelCode, ChannelName: row.ChannelName, Outcome: row.Outcome,
			FailureStage: row.FailureStage, ReasonCode: row.ReasonCode, ReasonMessage: row.ReasonMessage,
			Reused: row.Reused, NodeID: row.NodeID, NodeName: row.NodeName, StreamID: row.StreamID, Stale: stale,
			StartedAt: row.StartedAt, FinishedAt: row.FinishedAt,
		})
		start := bucketStart(row.StartedAt, window)
		point := pointTotals[start.Unix()]
		point.BucketStart = start
		switch row.Outcome {
		case PlayOutcomeSuccess:
			point.Success++
			result.Summary.Success++
		case PlayOutcomeFailure:
			point.Failure++
			result.Summary.Failure++
			stage := row.FailureStage
			if stage == "" {
				stage = "unknown"
			}
			failureStages[stage]++
		case PlayOutcomeStarted:
			point.Started++
			result.Summary.Started++
			if stale {
				result.Summary.StaleStarted++
			}
		}
		if row.Outcome == PlayOutcomeSuccess || row.Outcome == PlayOutcomeFailure {
			if row.Reused {
				reuse["reused"]++
			} else {
				reuse["new"]++
			}
		}
		pointTotals[start.Unix()] = point
	}
	// 台账按最新在前；查询是正序，倒序切片即可（同一秒内 id 大的在前）。
	result.Ledger.Total = len(ledger)
	from := (page - 1) * pageSize
	for index := len(ledger) - 1 - from; index >= 0 && len(result.Ledger.Rows) < pageSize; index-- {
		result.Ledger.Rows = append(result.Ledger.Rows, ledger[index])
	}
	result.Summary.Attempts = result.Summary.Success + result.Summary.Failure
	if result.Summary.Attempts > 0 {
		rate := float64(result.Summary.Success) / float64(result.Summary.Attempts)
		result.Summary.Rate = &rate
	}
	for start := bucketStart(window.From, window); !start.After(bucketStart(window.To, window)); start = start.Add(window.Bucket) {
		point := pointTotals[start.Unix()]
		point.BucketStart = start
		terminal := point.Success + point.Failure
		if terminal > 0 {
			rate := float64(point.Success) / float64(terminal)
			point.Rate = &rate
		}
		result.Points = append(result.Points, point)
	}
	if len(result.Points) > window.MaxPoints {
		result.Points = result.Points[len(result.Points)-window.MaxPoints:]
	}
	for key, count := range failureStages {
		result.FailureStages = append(result.FailureStages, CountDistribution{Key: key, Count: count, Rate: float64(count) / float64(result.Summary.Failure)})
	}
	for key, count := range reuse {
		if result.Summary.Attempts == 0 {
			continue
		}
		result.Reuse = append(result.Reuse, CountDistribution{Key: key, Count: count, Rate: float64(count) / float64(result.Summary.Attempts)})
	}
	sort.Slice(result.FailureStages, func(i, j int) bool { return result.FailureStages[i].Key < result.FailureStages[j].Key })
	sort.Slice(result.Reuse, func(i, j int) bool { return result.Reuse[i].Key < result.Reuse[j].Key })
	if len(rows) > 0 {
		result.Status, result.Coverage = StatusOK, CoverageComplete
	}
	if result.Summary.StaleStarted > 0 {
		result.Status, result.Coverage = StatusPartial, CoveragePartial
	}
	return result, nil
}
