package controllers_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	pub "uvplatform.com/uvp-gb28181/app/gb28181/cascade/catalog"
	cascade "uvplatform.com/uvp-gb28181/app/gb28181/cascade/model"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/repository"
	"uvplatform.com/uvp-gb28181/app/gb28181/catalog"
	"uvplatform.com/uvp-gb28181/app/gb28181/catalogprogress"
	"uvplatform.com/uvp-gb28181/app/gb28181/civilcode"
	ctl "uvplatform.com/uvp-gb28181/app/gb28181/controllers"
	"uvplatform.com/uvp-gb28181/app/gb28181/directory"
	"uvplatform.com/uvp-gb28181/app/gb28181/handler"
	"uvplatform.com/uvp-gb28181/app/gb28181/manscdp"
	gb "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/protocol"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
	"uvplatform.com/uvp-gb28181/app/gb28181/subscribe"
)

type roundTripLookup struct{ svc *civilcode.Service }

func (l roundTripLookup) Lookup(code string) any { return l.svc.Lookup(code) }

// Two isolated databases. Use the real publication snapshot, encoded MESSAGE
// bodies, upper Catalog handler and the same tree/list APIs as the web client.
func TestCascadeDirectoryRoundTrip(t *testing.T) {
	for _, version := range []protocol.Version{protocol.Version2016, protocol.Version2022} {
		t.Run(string(version), func(t *testing.T) { testCascadeDirectoryRoundTrip(t, version) })
	}
}

func testCascadeDirectoryRoundTrip(t *testing.T, version protocol.Version) {
	const lower = "37010000002000000001"
	f := newResourceFixture(t)
	db := f.db
	require.NoError(t, db.AutoMigrate(&cascade.GbCascadeBusinessNode{}, &civilcode.SysCivilCode{}))
	p := cascade.GbCascadePlatform{ID: 1, Name: "上级", LocalDeviceID: lower, UpstreamServerID: "37010000002000000002", PublishCivil: true}
	require.NoError(t, db.Create(&p).Error)
	require.NoError(t, db.Create(&cascade.GbCascadeDeviceProjection{ID: 1, PlatformID: 1, SourceDeviceID: 1, PublishedDeviceID: "37010200001110000002", Active: true}).Error)
	rows := []resource.Row{{Code: "37", Name: "山东省"}, {Code: "3701", Name: "济南市"}, {Code: "370102", Name: "历下区"}, {Code: "370103", Name: "市中区"}, {Code: "370103002", Name: "大观园街道"}, {Code: "370103004", Name: "四里村街道"}, {Code: "370103003", Name: "不共享的街道"}}
	f.request("resources", gin.H{"kind": "civil", "action": "build", "rows": rows}, 200)
	// All channel IDs begin with 370102. Two are deliberately mounted in a
	// different district, so inferring their location from the ID would fail.
	for i, code := range []string{"370102", "370103002", "370103004", "370103003"} {
		id := uint64(i + 1)
		if i < 3 {
			require.NoError(t, db.Create(&cascade.GbCascadeChannelProjection{ID: id, PlatformID: 1, SourceChannelID: id, DeviceProjectionID: 1, Name: fmt.Sprint("通道", id), PublishedChannelID: fmt.Sprintf("3701020000132000001%d", id), Active: true}).Error)
		} else {
			require.NoError(t, db.Create(&gb.GbChannel{DeviceID: "37010200001110000001", OwnerDeptID: 10, ChannelID: "37010200001320000004", Name: "未授权通道"}).Error)
		}
		var n resource.Node
		require.NoError(t, db.Where("node_code=?", code).First(&n).Error)
		f.request("resources", gin.H{"kind": "civil", "action": "assign", "id": n.ID, "targetKind": "channel", "targets": []uint64{id}}, 200)
	}
	r, up := newDeviceMgmtRouter(t)
	r.GET("/tree", ctl.NewDirectoryController(func() *gorm.DB { return up }).Tree)
	require.NoError(t, up.AutoMigrate(&civilcode.SysCivilCode{}))
	require.NoError(t, up.Create(&[]civilcode.SysCivilCode{{Code: "370000", Name: "山东省", Level: 1}, {Code: "370100", Name: "济南市", Level: 2, ParentCode: "370000"}, {Code: "370102", Name: "历下区", Level: 3, ParentCode: "370100"}, {Code: "370103", Name: "市中区", Level: 3, ParentCode: "370100"}}).Error)
	require.NoError(t, up.Create(&gb.GbDevice{DeviceID: lower, Name: "下级", OwnerDeptID: 1, Status: 1}).Error)
	svc := civilcode.NewService(up)
	require.NoError(t, svc.WarmCache(t.Context()))
	prev := catalogprogress.Default
	catalogprogress.Default = catalogprogress.NewTracker(time.Minute, time.Minute)
	catalog.SetCivilCodeLookup(roundTripLookup{svc})
	handler.SetCatalogPipeline(catalog.New(up))
	t.Cleanup(func() {
		handler.SetCatalogPipeline(nil)
		catalog.SetCivilCodeLookup(nil)
		catalogprogress.Default = prev
	})
	get := func(path string, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), out))
	}
	tree := func(view string) map[string]directory.DirectoryNodeVO {
		t.Helper()
		var res struct {
			Data struct{ List []directory.DirectoryNodeVO }
		}
		get("/tree?view="+view, &res)
		all := map[string]directory.DirectoryNodeVO{}
		var walk func([]directory.DirectoryNodeVO)
		walk = func(list []directory.DirectoryNodeVO) {
			for _, n := range list {
				require.NotContains(t, all, n.Name)
				all[n.Name] = n
				walk(n.Children)
			}
		}
		walk(res.Data.List)
		return all
	}
	check := func(view string, n directory.DirectoryNodeVO, want ...string) {
		t.Helper()
		require.NotEmpty(t, n.Key)
		require.Equal(t, len(want), n.Count)
		var res struct {
			Data struct{ List []struct{ Name string } }
		}
		get("/api/gb28181/device-mgmt/channels?directoryView="+view+"&directoryKey="+n.Key, &res)
		var got []string
		for _, ch := range res.Data.List {
			got = append(got, ch.Name)
		}
		require.ElementsMatch(t, want, got)
	}
	profile := protocol.ProfileFor(version)
	store := repository.NewGormRepository(db)
	mappings := map[string]string{"370103002": "37010301", "370103004": "37010302"}
	for i, mode := range []string{cascade.StreetStandard, cascade.StreetMapping, cascade.StreetUVP, cascade.StreetBusiness, cascade.StreetStandard, cascade.StreetBusiness, cascade.StreetUVP} {
		t.Logf("mode=%s", mode)
		options := cascade.DirectoryOptions{StreetMode: mode, StreetMappings: mappings, GroupSource: cascade.GroupResource}
		enabled := mode == cascade.StreetBusiness
		current, err := store.FindPlatform(t.Context(), p.ID)
		require.NoError(t, err)
		require.NoError(t, store.ReplaceBusinessGroupWithOptions(t.Context(), p.ID, current.ProjectionRevision, nil, nil, nil, repository.BusinessGroupResourceChanges{}, repository.BusinessGroupPublicationUpdate{ExpectedConfigRevision: current.ConfigRevision, DirectoryOptions: &options, PublishGroup: &enabled}, nil, nil))
		platform, err := store.FindPlatform(t.Context(), p.ID)
		require.NoError(t, err)
		snapshot, err := pub.PublishedSnapshot(t.Context(), db, store, platform)
		require.NoError(t, err)
		require.Len(t, snapshot.Streets, 2)
		for _, item := range snapshot.Items {
			require.NotContains(t, item.Name, "不共享")
			require.NotContains(t, item.Name, "未授权")
			require.NotEqual(t, "37010300", item.ID)
		}
		preview := f.request("resources/cascade-preview?platformId=1", nil, 200)["list"].([]any)
		require.Len(t, preview, 3)
		for _, row := range preview {
			v := row.(map[string]any)
			if v["name"] == "通道2" {
				civil := "山东省 / 济南市 / 市中区"
				if mode == cascade.StreetUVP || mode == cascade.StreetMapping {
					civil += " / 大观园街道"
				}
				require.Equal(t, civil, v["civil"])
				if enabled {
					require.Equal(t, "市中区 / 大观园街道", v["group"])
				}
			}
		}
		sn := 100 + i
		body, err := manscdp.BuildCatalogQueryWithProfile(profile, lower, sn)
		require.NoError(t, err)
		packets, err := pub.PlanCatalogResponses(profile, lower, snapshot, 2, body)
		require.NoError(t, err)
		catalogprogress.Default.BeginQuery(lower, sn, "")
		// Out-of-order batches, with the channels arriving before the areas.
		for k := len(packets) - 1; k >= 0; k-- {
			if mode != cascade.StreetUVP {
				require.False(t, strings.Contains(string(packets[k].Body), "<CatalogType>"))
				require.NotContains(t, string(packets[k].Body), "370103002")
			}
			handler.HandleCatalogResponse(t.Context(), packets[k].Body, lower, "round-trip", fmt.Sprint(k+1))
		}
		a := tree("administrative")
		check("administrative", a["济南市"], "通道1", "通道2", "通道3")
		check("administrative", a["历下区"], "通道1")
		check("administrative", a["市中区"], "通道2", "通道3")
		require.Equal(t, "true", a["市中区"].Meta["reported"])
		if mode == cascade.StreetUVP || mode == cascade.StreetMapping {
			check("administrative", a["大观园街道"], "通道2")
			check("administrative", a["四里村街道"], "通道3")
			require.Len(t, a["市中区"].Children, 2)
			code := "370103002"
			if mode == cascade.StreetMapping {
				code = mappings[code]
			}
			require.Equal(t, code, a["大观园街道"].Code)
			var ch gb.GbChannel
			require.NoError(t, up.Where("channel_id = ?", "37010200001320000012").Take(&ch).Error)
			require.Equal(t, code, ch.CivilCode)
			var parent struct{ Data struct{ Key string } }
			get(fmt.Sprintf("/tree?view=administrative&channelParentId=%d", ch.ID), &parent)
			require.Equal(t, a["大观园街道"].Key, parent.Data.Key)
			var branch struct{ Data struct{ Total int } }
			get("/api/gb28181/device-mgmt/map/channel-tree?branch=1&directoryView=administrative&directoryKey="+a["大观园街道"].Meta["directKey"], &branch)
			require.Equal(t, 1, branch.Data.Total)
		} else {
			require.NotContains(t, a, "大观园街道")
		}
		b := tree("business")
		if enabled {
			check("business", b["大观园街道"], "通道2")
			check("business", b["四里村街道"], "通道3")
		} else {
			require.Empty(t, b)
		}
	}

	// Withdrawing every grant is an authoritative empty snapshot. A later
	// re-share must restore the street tree without reviving old groups.
	var previous []pub.CatalogItem
	for i, active := range []bool{false, true} {
		require.NoError(t, db.Model(&cascade.GbCascadeChannelProjection{}).Where("platform_id=?", p.ID).Update("active", active).Error)
		platform, err := store.FindPlatform(t.Context(), p.ID)
		require.NoError(t, err)
		snapshot, err := pub.PublishedSnapshot(t.Context(), db, store, platform)
		require.NoError(t, err)
		sn := 200 + i
		body, err := manscdp.BuildCatalogQueryWithProfile(profile, lower, sn)
		require.NoError(t, err)
		packets, err := pub.PlanCatalogResponses(profile, lower, snapshot, 2, body)
		require.NoError(t, err)
		if !active {
			require.Empty(t, snapshot.Items)
			require.Len(t, packets, 1)
		}
		catalogprogress.Default.BeginQuery(lower, sn, "")
		for j, packet := range packets {
			handler.HandleCatalogResponse(t.Context(), packet.Body, lower, "re-share", fmt.Sprint(j+1))
		}
		areas := tree("administrative")
		if active {
			check("administrative", areas["大观园街道"], "通道2")
			check("administrative", areas["四里村街道"], "通道3")
		} else {
			require.NotContains(t, areas, "大观园街道")
			require.NotContains(t, areas, "四里村街道")
		}
		var count int64
		require.NoError(t, up.Model(&gb.GbChannel{}).Where("device_id=? AND catalog_present=?", lower, true).Count(&count).Error)
		require.EqualValues(t, 3*i, count)
		require.Empty(t, tree("business"))
		previous = snapshot.Items
	}

	// Delta notifications have their own encoder and are ingested one event
	// at a time, often in different SIP packets. No full query between changes.
	processor := subscribe.NewCatalogProcessor(catalog.New(up))
	sender := &gb.GbDevice{DeviceID: lower, OwnerDeptID: 1}
	notify := func(mode string) {
		t.Helper()
		platform, err := store.FindPlatform(t.Context(), p.ID)
		require.NoError(t, err)
		platform.PublishGroup = mode == cascade.StreetBusiness
		platform.DirectoryOptionsJSON, err = (cascade.DirectoryOptions{StreetMode: mode, GroupSource: cascade.GroupResource, StreetMappings: mappings}).Encode()
		require.NoError(t, err)
		snapshot, err := pub.PublishedSnapshot(t.Context(), db, store, platform)
		require.NoError(t, err)
		packets, err := pub.PlanCatalogNotifications(profile, lower, 300, pub.DiffCatalog(previous, snapshot.Items), 1, nil)
		require.NoError(t, err)
		for i, packet := range packets {
			if mode != cascade.StreetUVP {
				require.NotContains(t, string(packet.Body), "<CatalogType>")
			}
			require.NoError(t, processor.Process(t.Context(), sender, subscribe.Notification{CallID: "street-update", CSeq: fmt.Sprint(i + 1), Body: packet.Body}))
		}
		previous = snapshot.Items
	}
	for _, mode := range []string{cascade.StreetMapping, cascade.StreetUVP} {
		notify(mode)
		areas := tree("administrative")
		check("administrative", areas["市中区"], "通道2", "通道3")
		check("administrative", areas["大观园街道"], "通道2")
		check("administrative", areas["四里村街道"], "通道3")
	}
	var destination resource.Node
	require.NoError(t, db.Where("node_code=?", "370103004").Take(&destination).Error)
	f.request("resources", gin.H{"kind": "civil", "action": "assign", "id": destination.ID, "targetKind": "channel", "targets": []uint64{2}}, 200)
	notify(cascade.StreetUVP)
	areas := tree("administrative")
	check("administrative", areas["四里村街道"], "通道2", "通道3")
	require.NotContains(t, areas, "大观园街道")
	notify(cascade.StreetBusiness)
	check("business", tree("business")["四里村街道"], "通道2", "通道3")
	notify(cascade.StreetStandard)
	require.Empty(t, tree("business"))
	check("administrative", tree("administrative")["市中区"], "通道2", "通道3")
}
