package models

import (
	"context"
	"testing"
	"time"

	"uvplatform.com/uvp-gb28181/app/global/app"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupTestDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, raw.Close()) })
	require.NoError(t, db.AutoMigrate(&GbDevice{}, &GbChannel{}))
	// 底座在查询时关闭 ErrRecordNotFound，测试沿用同一行为。
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("disable_raise_record_not_found", func(g *gorm.DB) {
		g.Statement.RaiseErrorOnNotFound = false
	}))
	previousDB, previousConfig := app.GormDbMysql, app.ConfigYml
	app.GormDbMysql, app.ConfigYml = db, listPagedTestConfig{}
	t.Cleanup(func() { app.GormDbMysql, app.ConfigYml = previousDB, previousConfig })
}

type listPagedTestConfig struct{}

func (listPagedTestConfig) ConfigFileChangeListen(...func()) {}
func (listPagedTestConfig) Get(string) interface{}           { return nil }
func (listPagedTestConfig) GetString(string) string          { return "mysql" }
func (listPagedTestConfig) GetBool(string) bool              { return false }
func (listPagedTestConfig) GetInt(string) int                { return 0 }
func (listPagedTestConfig) GetInt32(string) int32            { return 0 }
func (listPagedTestConfig) GetInt64(string) int64            { return 0 }
func (listPagedTestConfig) GetFloat64(string) float64        { return 0 }
func (listPagedTestConfig) GetDuration(string) time.Duration { return 0 }
func (listPagedTestConfig) GetStringSlice(string) []string   { return nil }
func (listPagedTestConfig) GetUintSlice(string) []uint       { return nil }
func (listPagedTestConfig) Set(string, interface{})          {}
func (listPagedTestConfig) SaveConfig() error                { return nil }

func TestListPaged_DefaultSort(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开 SQLite 失败: %v", err)
	}
	if err := db.AutoMigrate(&GbDevice{}); err != nil {
		t.Fatalf("迁移设备表失败: %v", err)
	}
	originalDB, originalConfig := app.GormDbMysql, app.ConfigYml
	app.GormDbMysql = db
	app.ConfigYml = listPagedTestConfig{}
	t.Cleanup(func() {
		app.GormDbMysql = originalDB
		app.ConfigYml = originalConfig
	})

	now := time.Now()
	latestOnline := now.Add(-time.Minute)
	olderOnline := now.Add(-time.Hour)
	devices := []GbDevice{
		{DeviceID: "online-bravo", Name: "Bravo", Status: DeviceStatusOnline, RegisterTime: &latestOnline, SubscribeCapability: SubscribeUnknown},
		{DeviceID: "online-alpha-old-id", Name: "Alpha", Status: DeviceStatusOnline, RegisterTime: &latestOnline, SubscribeCapability: SubscribeUnknown},
		{DeviceID: "online-alpha-new-id", Name: "Alpha", Status: DeviceStatusOnline, RegisterTime: &latestOnline, SubscribeCapability: SubscribeUnknown},
		{DeviceID: "online-old", Name: "Zulu", Status: DeviceStatusOnline, RegisterTime: &olderOnline, SubscribeCapability: SubscribeUnknown},
		{DeviceID: "offline-newest", Name: "Zulu", Status: DeviceStatusOffline, RegisterTime: &now, SubscribeCapability: SubscribeUnknown},
	}
	if err := db.Create(&devices).Error; err != nil {
		t.Fatalf("创建设备测试数据失败: %v", err)
	}

	list, total, err := ListPaged(context.Background(), 1, 20)
	if err != nil {
		t.Fatalf("查询设备列表失败: %v", err)
	}
	if total != 5 || len(list) != 5 {
		t.Fatalf("设备数量不符: total=%d len=%d", total, len(list))
	}
	want := []string{"online-bravo", "online-alpha-new-id", "online-alpha-old-id", "online-old", "offline-newest"}
	for i := range want {
		if list[i].DeviceID != want[i] {
			t.Fatalf("第 %d 个设备不符: want=%s got=%s", i, want[i], list[i].DeviceID)
		}
	}
}

// TestUpsertInsert T2-测1: Upsert 新设备 → 表里出现,字段正确
func TestUpsertInsert(t *testing.T) {
	setupTestDB(t)
	ctx := context.TODO()
	const did = "34020000001320000099"

	d := &GbDevice{DeviceID: did, Name: "测试设备", Transport: "UDP", IP: "1.2.3.4", Port: 5060, Status: DeviceStatusOnline}
	if err := Upsert(ctx, d); err != nil {
		t.Fatalf("Upsert 插入失败: %v", err)
	}
	got, err := FindByDeviceID(ctx, did)
	if err != nil || got == nil {
		t.Fatalf("插入后查不到: err=%v", err)
	}
	if got.Name != "测试设备" || got.Transport != "UDP" || got.Status != DeviceStatusOnline {
		t.Errorf("字段不符: %+v", got)
	}
}

// TestUpsertUpdate T2-测2: Upsert 已存在 device_id → 更新而非重复插入
func TestUpsertUpdate(t *testing.T) {
	setupTestDB(t)
	ctx := context.TODO()
	const did = "34020000001320000098"

	_ = Upsert(ctx, &GbDevice{DeviceID: did, Name: "旧名", Transport: "UDP"})
	_ = Upsert(ctx, &GbDevice{DeviceID: did, Name: "新名", Transport: "TCP"})

	var count int64
	app.GormDbMysql.Model(&GbDevice{}).Where("device_id = ?", did).Count(&count)
	if count != 1 {
		t.Errorf("期望 1 条记录(更新), 实际 %d 条(重复插入)", count)
	}
	got, _ := FindByDeviceID(ctx, did)
	if got.Name != "新名" || got.Transport != "TCP" {
		t.Errorf("更新未生效: %+v", got)
	}
}

// TestFindByDeviceID T2-测3: 命中/未命中
func TestFindByDeviceID(t *testing.T) {
	setupTestDB(t)
	ctx := context.TODO()
	got, err := FindByDeviceID(ctx, "00000000000000000000")
	if err != nil {
		t.Fatalf("未命中应返回 nil,nil,实际 err=%v", err)
	}
	if got != nil {
		t.Errorf("未命中应返回 nil,实际 %+v", got)
	}
}

// TestUpdateStatus T2-测4: 更新在线状态
func TestUpdateStatus(t *testing.T) {
	setupTestDB(t)
	ctx := context.TODO()
	const did = "34020000001320000097"

	_ = Upsert(ctx, &GbDevice{DeviceID: did, Status: DeviceStatusOnline})
	if err := UpdateStatus(ctx, did, DeviceStatusOffline); err != nil {
		t.Fatalf("UpdateStatus 失败: %v", err)
	}
	got, _ := FindByDeviceID(ctx, did)
	if got.Status != DeviceStatusOffline {
		t.Errorf("期望离线,实际 status=%d", got.Status)
	}
}
