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

// 台账「录像计划」列的口径：按通道当前绑定返回计划名称，不是录像写入时的历史快照。
// 停用但绑定仍在仍显示计划名；计划被软删除 / 通道无绑定 / 推流接入为空。
func TestCatalogServiceResolvesRecordingPlanNames(t *testing.T) {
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
		LookupChannelRecordingPlanNames: func(ctx context.Context, channelIDs []uint) (map[uint]string, error) {
			return LookupChannelRecordingPlanNames(ctx, db, channelIDs)
		},
	})

	page, err := service.ListFiles(context.Background(), 7, FileQuery{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, page.List, 5)
	names := map[string]string{}
	for _, item := range page.List {
		names[item.ID] = item.RecordingPlanName
	}
	require.Equal(t, "全天录像", names["501"], "已绑定计划的通道应返回计划名称")
	require.Empty(t, names["502"], "未绑定计划的通道应为空")
	require.Empty(t, names["503"], "推流接入没有通道，恒为空")
	require.Equal(t, "已停用", names["504"], "计划停用但绑定仍在，仍返回计划名称")
	require.Empty(t, names["505"], "计划被软删除后不算关联")

	detail, err := service.FileDetail(context.Background(), 7, 501)
	require.NoError(t, err)
	require.Equal(t, "全天录像", detail.RecordingPlanName)

	// 台账按通道实时判断：解除绑定后立刻翻转，不需要重写历史文件。
	require.NoError(t, db.Where("channel_id = ?", 501).Delete(&models.GbRecordingPlanBinding{}).Error)
	detail, err = service.FileDetail(context.Background(), 7, 501)
	require.NoError(t, err)
	require.Empty(t, detail.RecordingPlanName)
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
		LookupChannelRecordingPlanNames: func(context.Context, []uint) (map[uint]string, error) {
			called = true
			return nil, errors.New("plan table unavailable")
		},
	})

	page, err := service.ListFiles(context.Background(), 7, FileQuery{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.True(t, called)
	require.Len(t, page.List, 2)
	for _, item := range page.List {
		require.Empty(t, item.RecordingPlanName)
	}
}

func TestLookupChannelRecordingPlanNamesHandlesEmptyInput(t *testing.T) {
	result, err := LookupChannelRecordingPlanNames(context.Background(), nil, []uint{1, 2})
	require.NoError(t, err)
	require.Empty(t, result)
}
