package catalog

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/model"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/repository"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
)

func TestResourcePublicationBatchesKeepSourceFilter(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	type row struct {
		ID      uint64
		Present bool
	}
	const table = "publication_source"
	require.NoError(t, db.Table(table).AutoMigrate(&row{}))
	var rows []row
	var ids, want []uint64
	for id := uint64(1); id <= 805; id++ {
		current := id%7 != 0
		rows, ids = append(rows, row{id, current}), append(ids, id)
		if current {
			want = append(want, id)
		}
	}
	require.NoError(t, db.Table(table).CreateInBatches(&rows, 200).Error)
	got, err := loadPublicationRows[row](db.Table(table).Select("id").Where("present = ?", true), "id IN ?", ids)
	require.NoError(t, err)
	var actual []uint64
	for _, r := range got {
		actual = append(actual, r.ID)
	}
	require.ElementsMatch(t, want, actual)
}

func TestResourcePathsPublishNativeParentsAndScopedLeaves(t *testing.T) {
	p := model.GbCascadePlatform{ID: 9, LocalDeviceID: "37010000002000000101", PublishGroup: true}
	d := model.GbCascadeDeviceProjection{ID: 7, PlatformID: p.ID, SourceDeviceID: 4, PublishedDeviceID: "37010000001110000001", Active: true}
	a := model.GbCascadeChannelProjection{ID: 13, PlatformID: p.ID, DeviceProjectionID: d.ID, SourceChannelID: 5, PublishedChannelID: "37010000001320000010", Active: true, PTZAllowed: true}
	b := a
	b.ID, b.SourceChannelID, b.PublishedChannelID, b.PTZAllowed = 14, 6, "37010000001320000011", false
	projection := repository.ProjectionSnapshot{Platform: p, Devices: []model.GbCascadeDeviceProjection{d}, Channels: []model.GbCascadeChannelProjection{a, b}}
	root := resource.Node{ID: 1, Kind: resource.Group, Code: "37010000002150000001", Name: "安防"}
	org := resource.Node{ID: 2, Kind: resource.Group, ParentID: 1, Code: "37010000002160000001", Name: "南门"}
	paths := map[uint64]resourcePaths{5: {group: []resource.Node{root, org}}, 6: {group: []resource.Node{root}}}
	publish := func(proj repository.ProjectionSnapshot) Snapshot {
		snap, err := Build(proj, SourceFacts{})
		require.NoError(t, err)
		snap.attachGroupPaths(proj, paths)
		return snap.Publish(proj.Platform, PublicationSettings{})
	}
	out := publish(projection)
	require.Equal(t, 5, out.SumNum)
	require.False(t, out.HasPublishedID(d.PublishedDeviceID))
	require.True(t, out.HasPublishedID(p.LocalDeviceID))
	byCode := map[string]CatalogItem{}
	for _, item := range out.Items {
		byCode[item.ID] = item
	}
	require.Equal(t, p.LocalDeviceID, byCode[root.Code].ParentID)
	require.Equal(t, root.Code, byCode[org.Code].BusinessGroupID)
	require.Equal(t, p.LocalDeviceID+"/"+org.Code, byCode[a.PublishedChannelID].ParentID)
	require.Empty(t, byCode[a.PublishedChannelID].BusinessGroupID)
	require.Equal(t, p.LocalDeviceID+"/"+root.Code, byCode[b.PublishedChannelID].ParentID)
	for _, ch := range projection.Channels {
		target, ok := out.LookupPublishedChannel(ch.PublishedChannelID)
		require.True(t, ok)
		require.Equal(t, PublishedChannelTarget{PlatformID: p.ID, SourceDeviceID: d.SourceDeviceID, SourceChannelID: ch.SourceChannelID, PTZAllowed: ch.PTZAllowed}, target)
	}
	for target, want := range map[string][]string{root.Code: {root.Code, org.Code, a.PublishedChannelID, b.PublishedChannelID}, org.Code: {org.Code, a.PublishedChannelID}} {
		rows, err := SubscriptionItems(out, p.LocalDeviceID, target)
		require.NoError(t, err)
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		require.ElementsMatch(t, want, ids)
	}
	// Existing platform bindings take priority over local classification.
	projection.Nodes = []model.GbCascadeBusinessNode{
		{PlatformID: p.ID, Code: "37010000002150000002", Kind: "group", Name: "平台分组"},
		{PlatformID: p.ID, ParentCode: "37010000002150000002", Code: "37010000002160000002", Kind: "organization", Name: "平台组织"},
	}
	projection.Bindings = []model.GbCascadeBusinessBinding{{PlatformID: p.ID, SourceChannelID: 5, NodeCode: projection.Nodes[1].Code}}
	explicit := publish(projection)
	require.False(t, explicit.HasPublishedID(org.Code))
	for _, item := range explicit.Items {
		if item.ID == a.PublishedChannelID {
			require.Equal(t, p.LocalDeviceID+"/"+projection.Nodes[1].Code, item.ParentID)
		}
	}
	// A code conflict must not create partial folders or replace an existing item.
	projection.Nodes[0].Code = root.Code
	projection.Nodes[1].ParentCode = root.Code
	conflict := publish(projection)
	for _, item := range conflict.Items {
		if item.ID == b.PublishedChannelID {
			require.Equal(t, p.LocalDeviceID, item.ParentID)
		}
		if item.ID == root.Code {
			require.Equal(t, "平台分组", item.Name)
		}
	}
}
