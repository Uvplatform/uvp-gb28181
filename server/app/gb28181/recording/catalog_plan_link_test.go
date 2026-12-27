package recording

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/node"
)

// 台账「录像计划」列的口径：按通道当前绑定判断，不是录像写入时的历史快照。
// 停用但绑定仍在算已关联；计划被软删除 / 通道无绑定 / 推流接入算未关联。
func TestCatalogServiceMarksRecordingPlanAssociation(t *testing.T) {
	db := newCatalogServiceDB(t)
	require.NoError(t, db.AutoMigrate(&models.GbRecordingPlan{}, &models.GbRecordingPlanBinding{}, &models.GbRecordingRetiredChannelRetention{}))
	start := time.Date(2026, 8, 10, 9, 0, 0, 0, time.UTC)

	planned := catalogFile(501, 10, 1, start, "planned.mp4")
	unplanned := catalogFile(502, 10, 1, start, "unplanned.mp4")
	push := catalogFile(503, 10, 1, start, "push.mp4")
	push.ChannelID, push.OwnerType, push.OwnerID = 0, models.RecordingOwnerPushIngest, 503
	disabledPlanChannel := catalogFile(504, 10, 1, start, "disabled-plan.mp4")
	deletedPlanChannel := catalogFile(505, 10, 1, start, "deleted-plan.mp4")
	for _, file := range []models.GbRecordingFile{planned, unplanned, push, disabledPlanChannel, deletedPlanChannel} {
		require.NoError(t, db.Create(&file).Error)
	}

	plan := models.GbRecordingPlan{Name: "全天录像", Status: 1, Version: 1, OwnerDeptID: 10, RetentionDays: 30}
	require.NoError(t, db.Create(&plan).Error)
	require.NoError(t, db.Create(&models.GbRecordingPlanBinding{PlanID: plan.ID, ChannelID: 501, OwnerDeptID: 10, AssignedAt: start}).Error)

	disabled := models.GbRecordingPlan{Name: "已停用", Status: 0, Version: 1, OwnerDeptID: 10}
	require.NoError(t, db.Create(&disabled).Error)
	require.NoError(t, db.Create(&models.GbRecordingPlanBinding{PlanID: disabled.ID, ChannelID: 504, OwnerDeptID: 10, AssignedAt: start}).Error)

	deleted := models.GbRecordingPlan{Name: "已删除", Status: 1, Version: 1, OwnerDeptID: 10}
	require.NoError(t, db.Create(&deleted).Error)
	require.NoError(t, db.Create(&models.GbRecordingPlanBinding{PlanID: deleted.ID, ChannelID: 505, OwnerDeptID: 10, AssignedAt: start}).Error)
	require.NoError(t, db.Delete(&deleted).Error)

	service := NewCatalogService(CatalogServiceConfig{
		Repo:  NewGormRepo(db),
		Nodes: catalogTestNodes{nodes: map[int64]*node.Node{1: {ID: 1, State: node.StateActive}}},
		ResolveAccess: func(context.Context, uint) (CatalogAccess, error) {
			return CatalogAccess{DeptIDs: []uint{10}}, nil
		},
		RetentionDays: func() int { return 7 },
		LookupChannelRetentionDays: func(ctx context.Context, channelIDs []uint) (map[uint]int, error) {
			return LookupChannelRetentionDays(ctx, db, channelIDs)
		},
		LookupChannelRecordingPlans: func(ctx context.Context, channelIDs []uint) (map[uint]bool, error) {
			return LookupChannelRecordingPlans(ctx, db, channelIDs)
		},
	})

	page, err := service.ListFiles(context.Background(), 7, FileQuery{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, page.List, 5)
	linked := map[string]bool{}
	for _, item := range page.List {
		linked[item.ID] = item.HasRecordingPlan
	}
	require.True(t, linked["501"], "已绑定计划的通道应为已关联")
	require.False(t, linked["502"], "未绑定计划的通道应为未关联")
	require.False(t, linked["503"], "推流接入没有通道，恒为未关联")
	require.True(t, linked["504"], "计划停用但绑定仍在，仍算已关联")
	require.False(t, linked["505"], "计划被软删除后不算关联")

	detail, err := service.FileDetail(context.Background(), 7, 501)
	require.NoError(t, err)
	require.True(t, detail.HasRecordingPlan)

	// 台账按通道实时判断：解除绑定后立刻翻转，不需要重写历史文件。
	require.NoError(t, db.Where("channel_id = ?", 501).Delete(&models.GbRecordingPlanBinding{}).Error)
	detail, err = service.FileDetail(context.Background(), 7, 501)
	require.NoError(t, err)
	require.False(t, detail.HasRecordingPlan)
}

// 计划表查询异常不能把整页台账拖挂：按未关联展示即可。
func TestCatalogServiceDegradesWhenPlanLookupFails(t *testing.T) {
	db := newCatalogServiceDB(t)
	start := time.Date(2026, 8, 10, 9, 0, 0, 0, time.UTC)
	require.NoError(t, db.Create(&[]models.GbRecordingFile{
		catalogFile(601, 10, 1, start, "a.mp4"),
		catalogFile(602, 10, 1, start, "b.mp4"),
	}).Error)

	called := false
	service := NewCatalogService(CatalogServiceConfig{
		Repo:  NewGormRepo(db),
		Nodes: catalogTestNodes{nodes: map[int64]*node.Node{1: {ID: 1, State: node.StateActive}}},
		ResolveAccess: func(context.Context, uint) (CatalogAccess, error) {
			return CatalogAccess{DeptIDs: []uint{10}}, nil
		},
		LookupChannelRecordingPlans: func(context.Context, []uint) (map[uint]bool, error) {
			called = true
			return nil, errors.New("plan table unavailable")
		},
	})

	page, err := service.ListFiles(context.Background(), 7, FileQuery{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.True(t, called)
	require.Len(t, page.List, 2)
	for _, item := range page.List {
		require.False(t, item.HasRecordingPlan)
	}
}

func TestLookupChannelRecordingPlansHandlesEmptyInput(t *testing.T) {
	result, err := LookupChannelRecordingPlans(context.Background(), nil, []uint{1, 2})
	require.NoError(t, err)
	require.Empty(t, result)
}
