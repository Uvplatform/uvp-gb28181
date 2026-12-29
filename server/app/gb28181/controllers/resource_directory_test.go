package controllers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	cascade "uvplatform.com/uvp-gb28181/app/gb28181/cascade/model"
	ctl "uvplatform.com/uvp-gb28181/app/gb28181/controllers"
	gb "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
	"uvplatform.com/uvp-gb28181/app/global/app"
	"uvplatform.com/uvp-gb28181/app/global/consts"
	"uvplatform.com/uvp-gb28181/app/models"
	"uvplatform.com/uvp-gb28181/app/utils/datascope"
)

type resourceFixture struct {
	t    *testing.T
	r    *gin.Engine
	db   *gorm.DB
	user uint
}

func newResourceFixture(t *testing.T) *resourceFixture {
	f := &resourceFixture{t: t, user: 7}
	f.r, f.db = newDeviceMgmtRouter(t, func(c *gin.Context) {
		c.Set(consts.BindContextKeyName, &app.Claims{ClaimsUser: app.ClaimsUser{UserID: f.user}})
		c.Next()
	})
	db := f.db
	require.NoError(t, db.AutoMigrate(&resource.Node{}, &resource.Path{}, &resource.Member{}, &resource.Grant{}))
	for i := 1; i <= 2; i++ {
		id := uint(i * 10)
		uid := uint(i + 6)
		require.NoError(t, db.Create(&models.SysDepartment{BaseModel: models.BaseModel{ID: id}, Name: fmt.Sprint("部门", i)}).Error)
		require.NoError(t, db.Create(&models.User{BaseModel: models.BaseModel{ID: uid}, DeptID: id, Username: fmt.Sprint("用户", i), Status: 1}).Error)
		require.NoError(t, db.Create(&models.SysRole{BaseModel: models.BaseModel{ID: id}, Status: 1, Name: fmt.Sprint("角色", i), DataScope: int8(2*i - 1)}).Error)
		require.NoError(t, db.Create(&models.SysUserRole{UserID: uid, RoleID: id}).Error)
	}
	d := gb.GbDevice{DeviceID: "37010200001110000001", Name: "门口录像机", OwnerDeptID: 10, DeviceType: "nvr", IP: "192.0.2.30", Status: 1}
	require.NoError(t, db.Create(&d).Error)
	for i := 1; i <= 3; i++ {
		require.NoError(t, db.Create(&gb.GbChannel{DeviceID: d.DeviceID, ChannelID: fmt.Sprintf("3701020000132000000%d", i), OwnerDeptID: 10, Name: fmt.Sprint("镜头", i), Status: 1}).Error)
	}
	dc := ctl.NewDirectoryController(func() *gorm.DB { return db })
	g := f.r.Group("/api/gb28181/device-mgmt")
	g.GET("/directory/tree", dc.Tree)
	g.GET("/resources", dc.Resources)
	g.GET("/resources/cascade-preview", dc.CascadePreview)
	g.POST("/resources", dc.ChangeResources)
	g.GET("/resources/grants", dc.ResourceGrants)
	g.POST("/resources/grants", dc.ApplyResourceGrants)
	return f
}
func (f *resourceFixture) request(path string, body any, want int) gin.H {
	f.t.Helper()
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	encoded, err := json.Marshal(body)
	require.NoError(f.t, err)
	req := httptest.NewRequest(method, "/api/gb28181/device-mgmt/"+path, bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.r.ServeHTTP(w, req)
	require.Equal(f.t, want, w.Code, "%s %s %s", path, encoded, w.Body.String())
	var resp struct {
		Code int
		Data gin.H
	}
	require.NoError(f.t, json.Unmarshal(w.Body.Bytes(), &resp), w.Body.String())
	if want == 200 {
		require.Zero(f.t, resp.Code, w.Body.String())
	}
	return resp.Data
}
func (f *resourceFixture) area(parent uint, name string) uint {
	f.t.Helper()
	data := f.request("resources", gin.H{"action": "create", "kind": "area", "name": name, "parentId": parent}, 200)
	return uint(data["id"].(float64))
}
func (f *resourceFixture) set(id uint, kind string, targets ...int) {
	f.t.Helper()
	f.request("resources", gin.H{"action": "assign", "kind": "area", "id": id, "targetKind": kind, "targets": targets}, 200)
}
func (f *resourceFixture) allowed(action resource.Action) []uint {
	f.t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Set(consts.BindContextKeyName, &app.Claims{ClaimsUser: app.ClaimsUser{UserID: f.user}})
	var ids []uint
	require.NoError(f.t, f.db.Model(&gb.GbChannel{}).Scopes(datascope.ResourceScope(c, "gb_channel.owner_dept_id", "gb_channel.device_id", "gb_channel.id", action, false)).Order("id").Pluck("id", &ids).Error)
	return ids
}
func TestLocalResourceTreeEffectivePlacement(t *testing.T) {
	f := newResourceFixture(t)
	p := f.area(0, "园区")
	south, north := f.area(p, "南门"), f.area(p, "北门")
	f.set(south, "device", 1)
	f.set(north, "channel", 2)
	snapshot := f.request("resources", nil, 200)
	require.Len(t, snapshot["links"], 2)
	tree := f.request("directory/tree?view=area", nil, 200)["list"].([]any)
	require.Len(t, tree, 1)
	root := tree[0].(map[string]any)
	require.EqualValues(t, 1, root["count"])
	require.Len(t, root["children"], 2)
	for key, n := range map[string]int{fmt.Sprintf("node:%d", p): 3, fmt.Sprintf("node:%d", south): 2, fmt.Sprintf("device:%d:1", north): 1} {
		suffix := "?directoryView=area&directoryKey=area:" + key
		data := f.request("channels"+suffix, nil, 200)
		require.EqualValues(t, n, data["total"])
		device := f.request("devices"+suffix, nil, 200)["list"].([]any)[0].(map[string]any)
		require.EqualValues(t, n, device["directoryCount"])
		require.EqualValues(t, 3, device["channelCount"])
	}
	f.request("resources", gin.H{"action": "edit", "kind": "area", "id": p, "parentId": north, "name": "园区"}, 400)
	f.request("resources", gin.H{"action": "delete", "kind": "area", "id": north}, 400)
	f.request("resources", gin.H{"action": "remove", "kind": "area", "id": north, "targetKind": "channel", "targets": []int{2}}, 200)
	require.EqualValues(t, 3, f.request(fmt.Sprintf("channels?directoryView=area&directoryKey=area:node:%d", south), nil, 200)["total"])
	f.request("resources", gin.H{"action": "delete", "kind": "area", "id": north}, 200)
}

func TestResourceAssignmentFilterUsesCurrentDirectoryAndEffectiveChannels(t *testing.T) {
	f := newResourceFixture(t)
	empty := gb.GbDevice{DeviceID: "37010200001110000002", Name: "空录像机", OwnerDeptID: 10}
	require.NoError(t, f.db.Create(&empty).Error)
	a, b := f.area(0, "园区"), f.area(0, "仓库")
	f.set(a, "channel", 1)
	f.set(b, "device", int(empty.ID))
	query := func(target, kind, state, extra string) gin.H {
		t.Helper()
		return f.request(fmt.Sprintf("%s?directoryView=%s&directoryKey=%s:%s:0%s", target, kind, kind, state, extra), nil, 200)
	}
	devices := query("devices", "area", "assigned", "")
	require.EqualValues(t, 1, devices["total"])
	require.EqualValues(t, empty.ID, devices["list"].([]any)[0].(map[string]any)["id"])
	require.EqualValues(t, 1, query("devices", "area", "unassigned", "&q=37010200001110000001")["total"])
	require.EqualValues(t, 1, query("channels", "area", "assigned", "")["total"])
	page := query("channels", "area", "unassigned", "&page=2&pageSize=1")
	require.EqualValues(t, 2, page["total"])
	require.Len(t, page["list"], 1)
	f.set(b, "device", 1)
	require.EqualValues(t, 3, query("channels", "area", "assigned", "")["total"])
	require.EqualValues(t, 0, query("channels", "area", "unassigned", "")["total"])
	require.EqualValues(t, 2, query("devices", "civil", "unassigned", "")["total"])
	require.EqualValues(t, 0, query("channels", "civil", "assigned", "")["total"])
	group := f.request("resources", gin.H{"kind": "group", "action": "create", "name": "安保", "code": "37010200002150000001"}, 200)["id"]
	f.request("resources", gin.H{"kind": "group", "action": "assign", "id": group, "targetKind": "channel", "targets": []int{2}}, 200)
	require.EqualValues(t, 1, query("channels", "group", "assigned", "")["total"])
	require.EqualValues(t, 0, query("devices", "group", "assigned", "")["total"])
	f.request("devices?directoryView=area&directoryKey=area:assigned:1", nil, 400)
	f.request("channels?directoryView=civil&directoryKey=area:unassigned:0", nil, 400)
	f.user = 8
	require.EqualValues(t, 0, query("devices", "area", "assigned", "")["total"])
	require.EqualValues(t, 0, query("channels", "area", "unassigned", "")["total"])
}

func TestResourceGrantChannelBoundariesAndRevocation(t *testing.T) {
	f := newResourceFixture(t)
	root := f.area(0, "共享目录")
	sub := f.area(root, "子目录")
	other := f.area(0, "私有")
	f.set(sub, "device", 1)
	f.set(other, "channel", 2, 3)
	issue := func(kind string, id uint, action string) {
		f.request("resources/grants", gin.H{"sourceKind": kind, "sources": []uint{id}, "targets": []gin.H{{"type": "user", "id": 8}}, action: true}, 200)
	}
	issue("node", root, "live")
	f.user = 8
	require.Equal(t, []uint{1}, f.allowed(resource.Live))
	require.Empty(t, f.allowed(resource.Record))
	require.Empty(t, f.allowed(resource.PTZ))
	require.Len(t, f.request("resources", nil, 200)["nodes"], 2)
	f.request("resources", gin.H{"action": "edit", "kind": "area", "id": root, "name": "修改他人目录"}, 403)
	f.request("resources/grants", gin.H{"sourceKind": "channel", "sources": []int{1}, "targets": []gin.H{{"type": "user", "id": 8}}, "live": true}, 403)
	f.request(fmt.Sprintf("channels?directoryView=area&directoryKey=area:node:%d", other), nil, 400)
	require.EqualValues(t, 1, f.request("channels", nil, 200)["total"])
	device := f.request("devices", nil, 200)["list"].([]any)[0].(map[string]any)
	require.EqualValues(t, 1, device["channelCount"])
	require.Equal(t, true, device["sharedOnly"])
	require.NotEqual(t, "192.0.2.30", device["ip"])
	f.user = 7
	issue("channel", 1, "record")
	issue("channel", 1, "ptz")
	f.set(sub, "channel", 2)
	f.user = 8
	require.Equal(t, []uint{1, 2}, f.allowed(resource.Live))
	require.Equal(t, []uint{1}, f.allowed(resource.Record))
	require.Equal(t, []uint{1}, f.allowed(resource.PTZ))
	f.user = 7
	grants := f.request("resources/grants", nil, 200)["list"].([]any)
	require.Len(t, grants, 2)
	for _, item := range grants {
		g := item.(map[string]any)
		require.Equal(t, "用户2", g["targetName"])
		if g["sourceKind"] == "node" {
			f.request("resources/grants", gin.H{"revoke": []any{g["id"]}}, 200)
		}
	}
	f.user = 8
	require.Empty(t, f.allowed(resource.Live))
	require.Equal(t, []uint{1}, f.allowed(resource.Record))
	require.Empty(t, f.request("resources", nil, 200)["nodes"])
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return resource.Purge(tx, 1, "37010200001110000001", 0) }))
	require.Empty(t, f.allowed(resource.Browse))
}
func TestResourceCivilAndBusinessRules(t *testing.T) {
	f := newResourceFixture(t)
	rows := []resource.Row{{Code: "370102001", Name: "街道"}, {Code: "37", Name: "山东省"}, {Code: "3701", Name: "济南市"}, {Code: "370102", Name: "历下区"}}
	build := func(rows []resource.Row, status int) gin.H {
		return f.request("resources", gin.H{"action": "build", "kind": "civil", "rows": rows}, status)
	}
	require.EqualValues(t, 4, build(rows, 200)["added"])
	require.EqualValues(t, 4, build(rows, 200)["skipped"])
	build([]resource.Row{{Code: "31", Name: "上海"}, {Code: "3701", Name: "冲突"}}, 400)
	build([]resource.Row{{Code: "4101", Name: "缺父级"}}, 400)
	require.Len(t, f.request("resources", nil, 200)["nodes"], 4)
	create := func(code string, parent any, status int) gin.H {
		return f.request("resources", gin.H{"action": "create", "kind": "group", "parentId": parent, "name": code, "code": code}, status)
	}
	create("37010200002160000001", 0, 400)
	group := create("37010200002150000001", 0, 200)
	child := create("37010200002160000001", group["id"], 200)
	create("37010200002160000001", child["id"], 400)
	create("37010200002150000002", child["id"], 400)
	for _, item := range []gin.H{group, child} {
		f.request("resources", gin.H{"action": "assign", "kind": "group", "id": item["id"], "targetKind": "device", "targets": []int{1}}, 200)
	}
	tree := f.request("directory/tree?view=group", nil, 200)["list"].([]any)
	require.EqualValues(t, 1, tree[0].(map[string]any)["count"])
	require.EqualValues(t, 3, f.request(fmt.Sprintf("channels?directoryView=group&directoryKey=group:node:%.0f", group["id"]), nil, 200)["total"])
}

func TestLocalMediaTreesAndSharedFields(t *testing.T) {
	f := newResourceFixture(t)
	a, b := f.area(0, "共享目录"), f.area(0, "内部目录")
	f.set(a, "device", 1)
	f.set(b, "channel", 2, 3)
	require.NoError(t, f.db.Model(&gb.GbChannel{}).Where("id=1").Updates(map[string]any{"ip_address": "192.0.2.30", "stream_id": "internal"}).Error)
	issue := func(kind string, id uint, right string) {
		f.request("resources/grants", gin.H{"sourceKind": kind, "sources": []uint{id}, "targets": []gin.H{{"type": "user", "id": 8}}, right: true}, 200)
	}
	issue("node", a, "live")
	issue("channel", 2, "record")
	f.user = 8
	live := f.request("channels?mediaUse=live", nil, 200)["list"].([]any)
	require.Len(t, live, 1)
	entry := live[0].(map[string]any)
	require.EqualValues(t, 1, entry["id"])
	require.Empty(t, entry["ipAddress"])
	require.Empty(t, entry["streamId"])
	require.Equal(t, map[string]any{"live": true, "record": false, "ptz": false}, entry["rights"])
	require.EqualValues(t, 2, f.request("channels", nil, 200)["total"])
	require.EqualValues(t, 1, f.request("channels?mediaUse=record", nil, 200)["total"])
	require.EqualValues(t, 1, f.request("devices?mediaUse=record", nil, 200)["list"].([]any)[0].(map[string]any)["channelCount"])
	require.Equal(t, fmt.Sprintf("area:device:%d:1", a), f.request("directory/tree?view=area&mediaUse=live&channelParentId=1", nil, 200)["key"])
	require.Empty(t, f.request("directory/tree?view=area&mediaUse=live&channelParentId=2", nil, 200)["key"])
	require.Equal(t, "area:device:0:1", f.request("directory/tree?view=area&mediaUse=record&channelParentId=2", nil, 200)["key"])
	flat := f.request("channels?directoryView=area&directoryKey=area:direct:0&mediaUse=record", nil, 200)
	require.EqualValues(t, 1, flat["total"])
	require.EqualValues(t, 1, f.request(fmt.Sprintf("channels?directoryView=area&directoryKey=area:direct:%d&mediaUse=live", a), nil, 200)["total"])
	require.EqualValues(t, 1, f.request("directory/tree?view=area&mediaUse=record", nil, 200)["list"].([]any)[0].(map[string]any)["count"])
	f.request(fmt.Sprintf("channels?directoryView=area&directoryKey=area:node:%d&mediaUse=record", a), nil, 400)
	f.user = 7
	require.NoError(t, f.db.Model(&models.User{}).Where("id=8").Update("status", 2).Error)
	f.user = 8
	require.Empty(t, f.allowed(resource.Browse))
}

func TestResourcePreviewUsesPublishedDirectoryWithoutChangingPlatform(t *testing.T) {
	f := newResourceFixture(t)
	db := f.db
	require.NoError(t, db.AutoMigrate(&cascade.GbCascadePlatform{}, &cascade.GbCascadeChannelProjection{}, &cascade.GbCascadeDeviceProjection{}, &cascade.GbCascadeBusinessNode{}, &cascade.GbCascadeBusinessBinding{}))
	platform := cascade.GbCascadePlatform{ID: 1, Name: "测试上级", Host: "127.0.0.1", LocalDeviceID: "37010000002000000001", UpstreamServerID: "37010000002000000002", PublishCivil: false, PublishGroup: false}
	require.NoError(t, db.Create(&platform).Error)
	device := cascade.GbCascadeDeviceProjection{ID: 1, PlatformID: 1, SourceDeviceID: 1, PublishedDeviceID: "37010200001110000002", Active: true}
	ch := cascade.GbCascadeChannelProjection{ID: 1, PlatformID: 1, SourceChannelID: 1, DeviceProjectionID: 1, Name: "允许发布", PublishedChannelID: "37010200001320000011", Active: true}
	require.NoError(t, db.Create(&device).Error)
	require.NoError(t, db.Create(&ch).Error)
	orphan := cascade.GbCascadeChannelProjection{ID: 2, PlatformID: 1, SourceChannelID: 2, DeviceProjectionID: 999, Name: "缺少设备映射", PublishedChannelID: "37010200001320000012", Active: true}
	require.NoError(t, db.Create(&orphan).Error)
	rows := []resource.Row{{Code: "37", Name: "山东省"}, {Code: "3701", Name: "济南市"}, {Code: "370102", Name: "历下区"}, {Code: "370102001", Name: "街道"}}
	f.request("resources", gin.H{"kind": "civil", "action": "build", "rows": rows}, 200)
	var street resource.Node
	require.NoError(t, db.Where("node_code=?", "370102001").First(&street).Error)
	f.request("resources", gin.H{"kind": "civil", "action": "assign", "id": street.ID, "targetKind": "device", "targets": []int{1}}, 200)
	group := f.request("resources", gin.H{"kind": "group", "action": "create", "name": "安保", "code": "37010200002150000001"}, 200)["id"]
	org := f.request("resources", gin.H{"kind": "group", "action": "create", "name": "南门", "parentId": group, "code": "37010200002160000001"}, 200)["id"]
	f.request("resources", gin.H{"kind": "group", "action": "assign", "id": group, "targetKind": "device", "targets": []int{1}}, 200)
	f.request("resources", gin.H{"kind": "group", "action": "assign", "id": org, "targetKind": "channel", "targets": []int{1}}, 200)
	platforms := f.request("resources/cascade-preview", nil, 200)["list"].([]any)
	require.Len(t, platforms, 1)
	require.NotContains(t, platforms[0], "host")
	path := "resources/cascade-preview?platformId=1"
	require.EqualValues(t, 1, f.request(path, nil, 200)["skipped"])
	preview := func(s string) []any { return f.request(path+s, nil, 200)["list"].([]any) }
	base := preview("")
	require.Len(t, base, 1)
	require.Empty(t, base[0].(map[string]any)["group"])
	require.Empty(t, base[0].(map[string]any)["civil"])
	out := preview("&civil=true&group=true")
	require.Len(t, out, 1)
	got := out[0].(map[string]any)
	require.Equal(t, "山东省 / 济南市 / 历下区", got["civil"])
	require.Equal(t, "安保 / 南门", got["group"])
	require.Equal(t, ch.PublishedChannelID, got["publishedId"])
	require.Equal(t, base, preview(""))
	// Previewing an enabled group switch on a disabled platform must use
	// existing upstream bindings even though the persisted toggle is off.
	require.NoError(t, db.Create(&[]cascade.GbCascadeBusinessNode{
		{PlatformID: 1, Kind: "group", Code: "37010000002150000008", Name: "专用分组"},
		{PlatformID: 1, Kind: "organization", Code: "37010000002160000008", Name: "专用组织", ParentCode: "37010000002150000008"},
	}).Error)
	require.NoError(t, db.Create(&cascade.GbCascadeBusinessBinding{PlatformID: 1, SourceChannelID: 1, NodeCode: "37010000002160000008"}).Error)
	require.Equal(t, "专用分组 / 专用组织", preview("&group=true")[0].(map[string]any)["group"])
	require.Equal(t, base, preview(""))
	empty := f.area(0, "空目录")
	require.Empty(t, preview(fmt.Sprintf("&directoryView=area&directoryKey=area:node:%d", empty)))
	require.EqualValues(t, 0, f.request(path+fmt.Sprintf("&directoryView=area&directoryKey=area:node:%d", empty), nil, 200)["skipped"])
	f.user = 8
	require.Empty(t, preview("&civil=true&group=true"))
	require.EqualValues(t, 0, f.request(path, nil, 200)["skipped"])
	f.user = 7
	var stored cascade.GbCascadeChannelProjection
	require.NoError(t, db.First(&stored, orphan.ID).Error)
	require.True(t, stored.Active)
	require.Equal(t, orphan.DeviceProjectionID, stored.DeviceProjectionID)
	require.NoError(t, db.Model(&gb.GbChannel{}).Where("id=1").Update("catalog_present", false).Error)
	require.Empty(t, preview("&civil=true&group=true"))
}

func TestResourceDepartmentGrantFollowsActiveHierarchyAndRejectsStaleRevoke(t *testing.T) {
	f := newResourceFixture(t)
	db := f.db
	enabled := int8(1)
	require.NoError(t, db.Create(&models.SysDepartment{BaseModel: models.BaseModel{ID: 30}, Name: "新部门", Status: &enabled}).Error)
	// A grant only covers the source department and its active descendants.
	issue := func(right string) gin.H {
		return f.request("resources/grants", gin.H{"sourceKind": "department", "sources": []int{30}, "targets": []gin.H{{"type": "dept", "id": 20}}, right: true}, 200)
	}
	require.EqualValues(t, 1, issue("live")["changed"])
	old := f.request("resources/grants", nil, 200)["list"].([]any)[0].(map[string]any)
	require.EqualValues(t, 0, issue("live")["changed"])
	f.user = 8
	require.Empty(t, f.allowed(resource.Live))
	require.NoError(t, db.Model(&models.SysDepartment{}).Where("id=?", 10).Update("parent_id", 30).Error)
	require.Equal(t, []uint{1, 2, 3}, f.allowed(resource.Live))
	require.Empty(t, f.allowed(resource.Record))
	f.user = 7
	require.EqualValues(t, 1, issue("record")["changed"])
	f.request("resources/grants", gin.H{"revoke": []any{old["id"]}}, 403)
	latest := f.request("resources/grants", nil, 200)["list"].([]any)[0].(map[string]any)
	require.NotEqual(t, old["id"], latest["id"])
	f.user = 8
	require.Equal(t, []uint{1, 2, 3}, f.allowed(resource.Live))
	require.Equal(t, []uint{1, 2, 3}, f.allowed(resource.Record))
	require.Empty(t, f.allowed(resource.PTZ))
	for _, id := range []uint{30, 20, 10} {
		require.NoError(t, db.Model(&models.SysDepartment{}).Where("id=?", id).Update("status", 2).Error)
		require.Empty(t, f.allowed(resource.Live))
		require.NoError(t, db.Model(&models.SysDepartment{}).Where("id=?", id).Update("status", 1).Error)
	}
	f.user = 7
	f.request("resources/grants", gin.H{"revoke": []any{latest["id"]}}, 200)
	f.user = 8
	require.Empty(t, f.allowed(resource.Browse))
}

func TestResourceMovingSubtreeUpdatesInheritedRightsWithoutExposingPrivateOverride(t *testing.T) {
	f := newResourceFixture(t)
	shared := f.area(0, "开放")
	private := f.area(0, "内部")
	sub := f.area(private, "办公区")
	leaf := f.area(sub, "会议室")
	f.set(leaf, "device", 1)
	f.set(private, "channel", 2)
	for _, g := range []struct {
		kind   string
		id     uint
		action string
	}{{"node", shared, "live"}, {"channel", 2, "record"}} {
		f.request("resources/grants", gin.H{"sourceKind": g.kind, "sources": []uint{g.id}, "targets": []gin.H{{"type": "user", "id": 8}}, g.action: true}, 200)
	}
	f.user = 8
	require.Empty(t, f.allowed(resource.Live))
	f.user = 7
	move := func(parent uint) {
		f.request("resources", gin.H{"kind": "area", "action": "edit", "name": "办公区", "id": sub, "parentId": parent}, 200)
	}
	move(shared)
	f.user = 8
	require.Equal(t, []uint{1, 3}, f.allowed(resource.Live))
	require.Equal(t, []uint{2}, f.allowed(resource.Record))
	got := f.request("resources", nil, 200)
	require.Len(t, got["nodes"], 3)
	require.Equal(t, []any{float64(leaf)}, got["suppressed"].(map[string]any)["2"])
	require.Len(t, got["links"], 1)
	for _, node := range got["nodes"].([]any) {
		require.NotEqual(t, "内部", node.(map[string]any)["name"])
	}
	f.user = 7
	move(private)
	f.user = 8
	require.Empty(t, f.allowed(resource.Live))
	require.Equal(t, []uint{2}, f.allowed(resource.Record))
}
