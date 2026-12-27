package controllers_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	gbcontrollers "uvplatform.com/uvp-gb28181/app/gb28181/controllers"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
	basemodels "uvplatform.com/uvp-gb28181/app/models"
)

func TestMapDirectoryLocationScope(t *testing.T) {
	r, db := newDeviceMgmtRouter(t)
	directory := gbcontrollers.NewDirectoryController(func() *gorm.DB { return db })
	r.GET("/tree", directory.Tree)
	require.NoError(t, db.Create(&[]basemodels.SysDepartment{
		{BaseModel: basemodels.BaseModel{ID: 10}, Name: "园区"},
		{BaseModel: basemodels.BaseModel{ID: 20}, Name: "外场"},
	}).Error)
	require.NoError(t, db.Create(&[]gbmodels.GbDevice{
		{DeviceID: "D1", Name: "Gate NVR", DeviceType: "nvr", OwnerDeptID: 10, Status: gbmodels.DeviceStatusOnline},
		{DeviceID: "D2", Name: "Warehouse", DeviceType: "ipc", OwnerDeptID: 10, Status: gbmodels.DeviceStatusOnline},
		{DeviceID: "D3", Name: "Gate IPC", DeviceType: "ipc", OwnerDeptID: 20, Status: gbmodels.DeviceStatusOffline},
	}).Error)
	require.NoError(t, db.Create(&[]gbmodels.GbChannel{
		{DeviceID: "D1", ChannelID: "C1", Name: "East", OwnerDeptID: 10, Latitude: 36, Longitude: 117, Status: gbmodels.ChannelStatusOffline},
		{DeviceID: "D1", ChannelID: "C2", Name: "West", OwnerDeptID: 10, Status: gbmodels.ChannelStatusOnline},
		{DeviceID: "D2", ChannelID: "C3", Name: "North", OwnerDeptID: 10, Latitude: 36},
		{DeviceID: "D3", ChannelID: "C4", Name: "South", OwnerDeptID: 20, Latitude: 40, Longitude: 116, Status: gbmodels.ChannelStatusOnline},
	}).Error)

	get := func(url string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		return unmarshal(t, w)["data"].(map[string]any)
	}
	const base = "/api/gb28181/device-mgmt/map/"
	const dept = "directoryView=department&directoryKey=department:dept:10"
	stats := get(base + "no-coord-count?" + dept + "&limit=1&minLat=41&maxLat=42")
	require.EqualValues(t, 3, stats["total"])
	require.EqualValues(t, 1, stats["located"])
	require.EqualValues(t, 2, stats["count"])
	const filter = "assetKind=device&q=Gate&status=online&deviceType=nvr"
	stats = get(base + "no-coord-count?" + filter)
	require.EqualValues(t, 2, stats["total"])
	require.EqualValues(t, 1, stats["count"])
	require.EqualValues(t, 1, get(base + "markers?" + filter)["total"])
	require.Len(t, get(base + "clusters?" + filter)["clusters"], 1)
	require.EqualValues(t, 0, get(base + "no-coord-count?" + dept + "&assetKind=channel&status=online")["located"])
	require.EqualValues(t, 0, get(base + "no-coord-count?assetKind=device&deviceType=platform")["total"])

	const tree = "/tree?view=department&sync=1"
	full := get(tree)
	countDevices := func(data map[string]any) int {
		n := 0
		for _, root := range data["list"].([]any) {
			n += len(root.(map[string]any)["children"].([]any))
		}
		return n
	}
	require.Equal(t, 3, countDevices(full))
	filtered := get(tree + "&locatedOnly=1&since=" + full["revision"].(string))
	require.True(t, filtered["reset"].(bool))
	require.Len(t, filtered["list"], 2)
	require.Equal(t, 2, countDevices(filtered))
	for _, tc := range []struct{ query, want string }{
		{"assetKind=device&q=Gate&status=online", "D1"},
		{"assetKind=channel&status=online", "D3"},
		{"assetKind=channel&q=East", "D1"},
	} {
		roots := get(tree + "&locatedOnly=1&" + tc.query)["list"].([]any)
		require.Len(t, roots, 1)
		leaves := roots[0].(map[string]any)["children"].([]any)
		require.Len(t, leaves, 1)
		require.Equal(t, tc.want, leaves[0].(map[string]any)["device"].(map[string]any)["deviceId"])
	}
}

func TestMapBranchPageAndFocus(t *testing.T) {
	r, db := newDeviceMgmtRouter(t)
	rows := make([]gbmodels.GbChannel, 0, 65)
	for i := 1; i <= 64; i++ {
		rows = append(rows, gbmodels.GbChannel{DeviceID: "NVR", ChannelID: fmt.Sprintf("C%d", i), Name: "门口", Latitude: 36, Longitude: 117, Status: gbmodels.ChannelStatusOnline})
	}
	rows[0].Longitude = 0
	rows[51].Alias = "目标"
	rows[51].Status = gbmodels.ChannelStatusOffline
	rows = append(rows, gbmodels.GbChannel{DeviceID: "other", ChannelID: "other-C1"})
	require.NoError(t, db.Create(&rows).Error)
	const path = "/api/gb28181/device-mgmt/map/channel-tree?branch=1&deviceId=NVR"
	get := func(params string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path+params, nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		return unmarshal(t, w)["data"].(map[string]any)
	}
	first := get("&page=1")
	require.EqualValues(t, 64, first["total"])
	require.Len(t, first["list"], 50)
	unlocated := first["list"].([]any)[0].(map[string]any)
	require.Equal(t, "C1", unlocated["channelId"])
	require.EqualValues(t, 0, unlocated["longitude"])
	second := get(fmt.Sprintf("&focusId=%d&locatedOnly=1&minLat=40&maxLat=41", rows[51].ID))
	require.EqualValues(t, 63, second["total"])
	require.EqualValues(t, 2, second["page"])
	require.Len(t, second["list"], 13)
	focused := second["list"].([]any)[0].(map[string]any)
	require.Equal(t, "目标", focused["alias"])
	require.Equal(t, "NVR", focused["deviceId"])
	require.EqualValues(t, rows[51].ID, focused["id"])
	require.EqualValues(t, 117, focused["longitude"])
	require.EqualValues(t, 1, get("&assetKind=channel&status=offline")["total"])
	require.EqualValues(t, 2, get("&page=9999")["page"])
}
