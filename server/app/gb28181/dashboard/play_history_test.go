package dashboard

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
	zlmrepo "uvplatform.com/uvp-gb28181/app/gb28181/zlm/repo"
)

func migratePlayHistoryTestSchema(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.AutoMigrate(&gbmodels.GbDevice{}, &gbmodels.GbChannel{}, &gbmodels.GbPlayAttempt{}, &zlmrepo.MetaNode{}))
}

func TestPlayHistoryUsesTerminalDenominatorAndVisibilityScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	migratePlayHistoryTestSchema(t, db)
	location := time.UTC
	now := time.Date(2026, 9, 4, 10, 3, 0, 0, location)
	require.NoError(t, db.Create(&[]gbmodels.GbDevice{
		{DeviceID: "visible", OwnerDeptID: 10},
		{DeviceID: "hidden", OwnerDeptID: 20},
	}).Error)
	finished := now.Add(-time.Minute)
	require.NoError(t, db.Create(&[]gbmodels.GbPlayAttempt{
		{CorrelationID: "s1", DeviceCode: "visible", Outcome: PlayOutcomeSuccess, Reused: true, StartedAt: now.Add(-8 * time.Minute), FinishedAt: &finished},
		{CorrelationID: "f1", DeviceCode: "visible", Outcome: PlayOutcomeFailure, FailureStage: "invite", StartedAt: now.Add(-7 * time.Minute), FinishedAt: &finished},
		{CorrelationID: "p1", DeviceCode: "visible", Outcome: PlayOutcomeStarted, StartedAt: now.Add(-time.Minute)},
		{CorrelationID: "hidden", DeviceCode: "hidden", Outcome: PlayOutcomeSuccess, StartedAt: now.Add(-time.Minute), FinishedAt: &finished},
	}).Error)
	window, err := ResolveHistoryWindow("1h", now, location)
	require.NoError(t, err)
	history, err := NewPlayAttemptStore(db).HistoryScoped(context.Background(), window, 1, 20, func(query *gorm.DB) *gorm.DB {
		return query.Where("gb_device.owner_dept_id = ?", 10)
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, history.Summary.Attempts)
	require.EqualValues(t, 1, history.Summary.Success)
	require.EqualValues(t, 1, history.Summary.Failure)
	require.EqualValues(t, 1, history.Summary.Started)
	require.NotNil(t, history.Summary.Rate)
	require.Equal(t, 0.5, *history.Summary.Rate)
	require.Len(t, history.FailureStages, 1)
	require.Equal(t, "invite", history.FailureStages[0].Key)
	require.ElementsMatch(t, []CountDistribution{{Key: "new", Count: 1, Rate: 0.5}, {Key: "reused", Count: 1, Rate: 0.5}}, history.Reuse)
	require.LessOrEqual(t, len(history.Points), window.MaxPoints)
}

func TestPlayHistoryDoesNotInventRateWithoutTerminalAttempts(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	migratePlayHistoryTestSchema(t, db)
	now := time.Date(2026, 9, 4, 10, 3, 0, 0, time.UTC)
	require.NoError(t, db.Create(&gbmodels.GbDevice{DeviceID: "visible", OwnerDeptID: 10}).Error)
	require.NoError(t, db.Create(&gbmodels.GbPlayAttempt{CorrelationID: "pending", DeviceCode: "visible", Outcome: PlayOutcomeStarted, StartedAt: now.Add(-time.Minute)}).Error)
	window, err := ResolveHistoryWindow("1h", now, time.UTC)
	require.NoError(t, err)
	history, err := NewPlayAttemptStore(db).HistoryScoped(context.Background(), window, 1, 20, nil)
	require.NoError(t, err)
	require.Nil(t, history.Summary.Rate)
	require.EqualValues(t, 1, history.Summary.Started)
	require.Equal(t, StatusOK, history.Status)
}

func TestPlayHistoryMarksStaleStartedAttemptAsPartial(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	migratePlayHistoryTestSchema(t, db)
	now := time.Date(2026, 9, 4, 10, 3, 0, 0, time.UTC)
	require.NoError(t, db.Create(&gbmodels.GbDevice{DeviceID: "visible", OwnerDeptID: 10}).Error)
	require.NoError(t, db.Create(&gbmodels.GbPlayAttempt{CorrelationID: "stale", DeviceCode: "visible", Outcome: PlayOutcomeStarted, StartedAt: now.Add(-10 * time.Minute)}).Error)
	window, err := ResolveHistoryWindow("1h", now, time.UTC)
	require.NoError(t, err)

	history, err := NewPlayAttemptStore(db).HistoryScoped(context.Background(), window, 1, 20, nil)
	require.NoError(t, err)
	require.EqualValues(t, 1, history.Summary.Started)
	require.EqualValues(t, 1, history.Summary.StaleStarted)
	require.Equal(t, StatusPartial, history.Status)
	require.Equal(t, CoveragePartial, history.Coverage)
}

func TestPlayHistoryLedgerPaginatesNewestFirstWithNamesAndScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	migratePlayHistoryTestSchema(t, db)
	now := time.Date(2026, 9, 4, 10, 3, 0, 0, time.UTC)
	require.NoError(t, db.Create(&[]gbmodels.GbDevice{
		{DeviceID: "dev-1", Name: "设备原始名", Alias: "南门设备", OwnerDeptID: 10},
		{DeviceID: "dev-hidden", Name: "不可见设备", OwnerDeptID: 20},
	}).Error)
	require.NoError(t, db.Create(&[]gbmodels.GbChannel{
		{DeviceID: "dev-1", ChannelID: "ch-1", Name: "通道原始名", Alias: "南门通道"},
		{DeviceID: "dev-1", ChannelID: "ch-2", Name: "车库通道"},
	}).Error)
	require.NoError(t, db.Create(&zlmrepo.MetaNode{ID: 7, Name: "zlm-bj", MediaServerUUID: "uuid-7"}).Error)
	finished := now.Add(-30 * time.Second)
	require.NoError(t, db.Create(&[]gbmodels.GbPlayAttempt{
		{CorrelationID: "old", DeviceCode: "dev-1", ChannelCode: "ch-1", Outcome: PlayOutcomeFailure, FailureStage: "invite", ReasonCode: "timeout", ReasonMessage: "INVITE 超时", StartedAt: now.Add(-8 * time.Minute), FinishedAt: &finished},
		{CorrelationID: "mid", DeviceCode: "dev-1", ChannelCode: "ch-2", Outcome: PlayOutcomeSuccess, Reused: true, NodeID: 7, StreamID: "stream-1", StartedAt: now.Add(-7 * time.Minute), FinishedAt: &finished},
		{CorrelationID: "new", DeviceCode: "dev-1", ChannelCode: "ch-1", Outcome: PlayOutcomeStarted, StartedAt: now.Add(-6 * time.Minute)},
		{CorrelationID: "hidden", DeviceCode: "dev-hidden", ChannelCode: "ch-x", Outcome: PlayOutcomeSuccess, StartedAt: now.Add(-time.Minute), FinishedAt: &finished},
	}).Error)
	window, err := ResolveHistoryWindow("1h", now, time.UTC)
	require.NoError(t, err)
	scope := func(query *gorm.DB) *gorm.DB { return query.Where("gb_device.owner_dept_id = ?", 10) }
	store := NewPlayAttemptStore(db)

	first, err := store.HistoryScoped(context.Background(), window, 1, 2, scope)
	require.NoError(t, err)
	require.Equal(t, 3, first.Ledger.Total)
	require.Equal(t, 1, first.Ledger.Page)
	require.Equal(t, 2, first.Ledger.PageSize)
	require.Len(t, first.Ledger.Rows, 2)
	require.Equal(t, "new", first.Ledger.Rows[0].LifecycleID)
	require.True(t, first.Ledger.Rows[0].Stale)
	require.Equal(t, PlayOutcomeStarted, first.Ledger.Rows[0].Outcome)
	require.Equal(t, "南门设备", first.Ledger.Rows[0].DeviceName)
	require.Equal(t, "南门通道", first.Ledger.Rows[0].ChannelName)
	require.Equal(t, "mid", first.Ledger.Rows[1].LifecycleID)
	require.Equal(t, PlayOutcomeSuccess, first.Ledger.Rows[1].Outcome)
	require.True(t, first.Ledger.Rows[1].Reused)
	require.EqualValues(t, 7, first.Ledger.Rows[1].NodeID)
	require.Equal(t, "zlm-bj", first.Ledger.Rows[1].NodeName)
	require.EqualValues(t, 0, first.Ledger.Rows[0].NodeID)
	require.Equal(t, "", first.Ledger.Rows[0].NodeName)
	require.Equal(t, "stream-1", first.Ledger.Rows[1].StreamID)
	require.Equal(t, "车库通道", first.Ledger.Rows[1].ChannelName)
	require.False(t, first.Ledger.Rows[1].Stale)

	second, err := store.HistoryScoped(context.Background(), window, 2, 2, scope)
	require.NoError(t, err)
	require.Equal(t, 3, second.Ledger.Total)
	require.Len(t, second.Ledger.Rows, 1)
	require.Equal(t, "old", second.Ledger.Rows[0].LifecycleID)
	require.Equal(t, "invite", second.Ledger.Rows[0].FailureStage)
	require.Equal(t, "timeout", second.Ledger.Rows[0].ReasonCode)
	require.Equal(t, "INVITE 超时", second.Ledger.Rows[0].ReasonMessage)
	require.NotNil(t, second.Ledger.Rows[0].FinishedAt)

	beyond, err := store.HistoryScoped(context.Background(), window, 9, 2, scope)
	require.NoError(t, err)
	require.Equal(t, 3, beyond.Ledger.Total)
	require.Empty(t, beyond.Ledger.Rows)
}
