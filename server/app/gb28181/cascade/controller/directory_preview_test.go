package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/catalog"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/model"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/repository"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/service"
	"uvplatform.com/uvp-gb28181/app/gb28181/civilcode"
	gb "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
	"uvplatform.com/uvp-gb28181/app/global/app"
	"uvplatform.com/uvp-gb28181/app/global/consts"
	sys "uvplatform.com/uvp-gb28181/app/models"
)

func TestDirectoryDraftIsScopedReadOnlyAndAgreesWithSave(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	require.NoError(t, db.AutoMigrate(
		&model.GbCascadePlatform{}, &model.GbCascadeDeviceProjection{}, &model.GbCascadeChannelProjection{}, &model.GbCascadeBusinessNode{}, &model.GbCascadeBusinessBinding{}, &civilcode.SysCivilCode{},
		&resource.Node{}, &resource.Member{}, &resource.Path{},
		&gb.GbDevice{}, &gb.GbChannel{}, &gb.GbDeviceGrant{}, &sys.User{}, &sys.SysRole{}, &sys.SysUserRole{}, &sys.SysDepartment{},
	))
	require.NoError(t, db.Create(&sys.User{Username: "scoped-user", Password: "hash", Status: 1, DeptID: 10}).Error)
	require.NoError(t, db.Create(&sys.SysRole{Status: 1, DataScope: 3}).Error)
	require.NoError(t, db.Create(&sys.SysUserRole{UserID: 1, RoleID: 1}).Error)
	repo := repository.NewGormRepository(db)
	platform := &model.GbCascadePlatform{Name: "上级", LocalDeviceID: "37010000002000000001", UpstreamServerID: "37010000002000000002"}
	require.NoError(t, repo.CreatePlatform(t.Context(), platform))
	for i := 1; i <= 2; i++ {
		device := gb.GbDevice{DeviceID: fmt.Sprintf("3701020000111000000%d", i), Name: "设备", OwnerDeptID: uint(10 * i)}
		require.NoError(t, db.Create(&device).Error)
		channel := gb.GbChannel{DeviceID: device.DeviceID, ChannelID: fmt.Sprintf("3701020000132000000%d", i), Name: fmt.Sprint("通道", i), OwnerDeptID: device.OwnerDeptID}
		require.NoError(t, db.Create(&channel).Error)
	}
	ctrl := NewManagementController(service.NewManagementService(repo, nil, nil, nil), db)
	require.NoError(t, db.Create(&gb.GbChannel{DeviceID: "37010200001110000001", ChannelID: "37010200001320000003", Name: "基层单位通道", OwnerDeptID: 10}).Error)
	require.NoError(t, db.Create(&[]resource.Node{
		{ID: 1, OwnerDeptID: 10, Kind: resource.Civil, Code: "370102", Name: "历下区"},
		{ID: 2, OwnerDeptID: 10, Kind: resource.Civil, Code: "370102002", Name: "街道", ParentID: 1},
		{ID: 3, OwnerDeptID: 10, Kind: resource.Civil, Code: "37010203", Name: "基层单位", ParentID: 1},
	}).Error)
	require.NoError(t, db.Create(&[]resource.Path{{NodeID: 2, AncestorID: 2}, {NodeID: 2, AncestorID: 1}, {NodeID: 3, AncestorID: 3}, {NodeID: 3, AncestorID: 1}}).Error)
	require.NoError(t, db.Create(&[]resource.Member{
		{NodeID: 2, OwnerDeptID: 10, Dimension: resource.Civil, TargetKind: "channel", TargetID: 1},
		{NodeID: 3, OwnerDeptID: 10, Dimension: resource.Civil, TargetKind: "channel", TargetID: 3},
	}).Error)
	checker := &cascadePermissionCheckerFake{}
	ctrl.permissionChecker = checker
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(consts.BindContextKeyName, &app.Claims{ClaimsUser: app.ClaimsUser{UserID: 1, Username: "scoped-user"}})
		c.Next()
	})
	const path = "/platforms/:id/business-group"
	router.GET(path, ctrl.GetBusinessGroup)
	router.PUT(path, ctrl.ReplaceBusinessGroup)
	router.POST(path+"/preview", ctrl.PreviewBusinessGroup)
	changes := gin.H{"shareChannelIds": []int{1}}
	options := model.DirectoryOptions{GroupSource: model.GroupResource, StreetMode: model.StreetMapping, StreetMappings: map[string]string{"370102002": "37010203"}}
	data := gin.H{"expectedProjectionRevision": 0, "expectedConfigRevision": 1, "publishCivil": true, "publishGroup": true, "directoryOptions": options, "nodes": []any{}, "bindings": []any{}, "resourceChanges": changes}
	request := func(method string, want int) []byte {
		t.Helper()
		payload, err := json.Marshal(data)
		require.NoError(t, err)
		url := fmt.Sprintf("/platforms/%d/business-group", platform.ID)
		if method == http.MethodPost {
			url += "/preview"
		}
		req := httptest.NewRequest(method, url, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, want, res.Code, res.Body.String())
		return res.Body.Bytes()
	}
	require.Contains(t, string(request("GET", 200)), `"groupSource":"resource"`)
	changes["shareChannelIds"] = []int{2}
	request("POST", 404)
	changes["shareChannelIds"] = []int{1}
	var result struct {
		List []catalog.PreviewRow `json:"list"`
	}
	require.NoError(t, json.Unmarshal(request("POST", 200), &result))
	require.Len(t, result.List, 1)
	require.Equal(t, "通道1", result.List[0].Name)
	require.Zero(t, checker.calls)
	request("PUT", 403)
	checker.allowed = true
	data["expectedConfigRevision"] = 6
	request("POST", 409)
	request("PUT", 409)
	data["expectedConfigRevision"] = 1
	data["directoryOptions"] = gin.H{"streetMode": "mapping", "streetMappings": gin.H{"370102002": "37010201", "370102003": "37010201"}}
	request("POST", 400)
	request("PUT", 400)
	// Both mappings are valid in isolation. A newly authorized native unit
	// collides with the mapping only after resolving the new channel paths.
	data["directoryOptions"] = options
	changes["shareChannelIds"] = []int{1, 3}
	require.Contains(t, string(request("POST", 400)), "37010203")
	require.Contains(t, string(request("PUT", 400)), "37010203")
	changes["shareChannelIds"] = []int{1}
	before, err := repo.ProjectionSnapshot(t.Context(), platform.ID)
	require.NoError(t, err)
	require.Zero(t, before.Revision)
	require.EqualValues(t, 1, before.Platform.ConfigRevision)
	require.Empty(t, before.Platform.DirectoryOptionsJSON)
	require.Empty(t, before.Channels)
	require.Empty(t, before.Devices)
	data["directoryOptions"] = options
	var saved businessGroupResponse
	require.NoError(t, json.Unmarshal(request("PUT", 200), &saved))
	require.Equal(t, options, saved.DirectoryOptions)
	require.True(t, saved.PublishCivil && saved.PublishGroup)
	require.EqualValues(t, 1, saved.Revision)
	require.EqualValues(t, 2, saved.ConfigRevision)
	require.Empty(t, saved.Nodes)
	require.Len(t, saved.Channels, 1)
	require.Equal(t, result.List[0].PublishedID, saved.Channels[0].PublishedChannelID)
	data["expectedProjectionRevision"] = 1
	data["expectedConfigRevision"] = 2
	checker.allowed = false
	changes["shareChannelIds"] = []int{}
	changes["unshareChannelIds"] = []int{1}
	require.NoError(t, json.Unmarshal(request("POST", 200), &result))
	require.Empty(t, result.List)
	current, err := repo.ProjectionSnapshot(t.Context(), platform.ID)
	require.NoError(t, err)
	require.Len(t, current.Channels, 1)
	data["directoryOptions"] = model.DirectoryOptions{GroupSource: model.GroupResource, StreetMode: model.StreetUVP}
	request("PUT", 403)
	data["directoryOptions"] = options
	request("PUT", 200)
}
