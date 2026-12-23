package migration

import (
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"uvplatform.com/uvp-gb28181/app/gb28181/models"
	migrationsfs "uvplatform.com/uvp-gb28181/resource/database/gb28181"
)

func TestRecordingPlanRetiredChannelsRepairsExistingSQLiteBindings(t *testing.T) {
	const migrationName = "2026-12-22-recording-plan-retired-channels-sqlite.sql"
	sql, err := migrationsfs.FS.ReadFile("migrations/" + migrationName)
	require.NoError(t, err)
	pending, err := needsBaselineUpgrade(migrationName, schemaProbe{})
	require.NoError(t, err)
	require.True(t, pending)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&models.GbChannel{}, &models.GbRecordingPlan{}, &models.GbRecordingPlanBinding{},
		&models.GbRecordingPlanChannelState{}, &models.GbRecordingSession{},
	))
	now := time.Now()
	plan := models.GbRecordingPlan{Name: "全天", OwnerDeptID: 1, RetentionDays: 30}
	require.NoError(t, db.Create(&plan).Error)
	require.NoError(t, db.Create(&[]models.GbChannel{
		{ID: 2, DeviceID: "D1", ChannelID: "cross-dept", OwnerDeptID: 3},
		{ID: 3, DeviceID: "D2", ChannelID: "withdrawn", OwnerDeptID: 1},
		{ID: 4, DeviceID: "D2", ChannelID: "deleted", OwnerDeptID: 1, DeletedAt: &now},
	}).Error)
	require.NoError(t, db.Model(&models.GbChannel{}).Where("id = ?", 3).Update("catalog_present", false).Error)
	for _, id := range []uint{1, 2, 3, 4, 5} {
		require.NoError(t, db.Create(&models.GbRecordingPlanBinding{
			PlanID: plan.ID, ChannelID: id, OwnerDeptID: 1, AssignedAt: now,
		}).Error)
	}
	require.NoError(t, db.Create(&[]models.GbRecordingPlanChannelState{
		{ChannelID: 1, ActualState: models.RecordingStateIdle, StreamID: "stale", LeaseUntil: &now},
		{ChannelID: 3, ActualState: models.RecordingStateIdle},
		{ChannelID: 4, ActualState: models.RecordingStateIdle},
		{ChannelID: 5, ActualState: models.RecordingStateIdle, StreamID: "active"},
	}).Error)
	require.NoError(t, db.Create(&models.GbRecordingSession{
		ChannelID: 5, Stream: "active", State: models.RecordingSessionStateRecording,
	}).Error)

	for range 2 {
		require.NoError(t, (&dbExecutor{db: db}).ExecSQL(string(sql)))
		var bindings, states []uint
		require.NoError(t, db.Model(&models.GbRecordingPlanBinding{}).Order("channel_id").Pluck("channel_id", &bindings).Error)
		require.Equal(t, []uint{2, 3}, bindings)
		require.NoError(t, db.Model(&models.GbRecordingPlanChannelState{}).Order("channel_id").Pluck("channel_id", &states).Error)
		require.Equal(t, []uint{3, 5}, states)
		var archived []models.GbRecordingRetiredChannelRetention
		require.NoError(t, db.Order("channel_id").Find(&archived).Error)
		require.Equal(t, []models.GbRecordingRetiredChannelRetention{
			{ChannelID: 1, RetentionDays: 30},
			{ChannelID: 4, RetentionDays: 30},
			{ChannelID: 5, RetentionDays: 30},
		}, archived)
	}
}
