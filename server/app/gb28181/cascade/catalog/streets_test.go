package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/model"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/repository"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
)

func TestStreetPolicyUsesDeclaredParentAndNeverInventsAnAccessUnit(t *testing.T) {
	city := resource.Node{ID: 1, Code: "4419", Name: "东莞市"}
	street := resource.Node{ID: 2, Code: "441900003", Name: "东城街道", ParentID: 1}
	project := repository.ProjectionSnapshot{Platform: model.GbCascadePlatform{PublishCivil: true, PublishGroup: true, LocalDeviceID: "44010000002000000001"}}
	makePaths := func() map[uint64]resourcePaths {
		return map[uint64]resourcePaths{5: {civil: []resource.Node{city, street}}}
	}
	for _, mode := range []string{model.StreetStandard, model.StreetMapping, model.StreetUVP, model.StreetBusiness} {
		paths := makePaths()
		parents, details, err := applyStreetPolicy(project, paths, model.DirectoryOptions{StreetMode: mode})
		require.NoError(t, err)
		if mode == model.StreetUVP {
			require.Equal(t, city.Code, parents[street.Code])
			require.Equal(t, street.Code, details[5].Target)
			require.Len(t, paths[5].civil, 2)
			continue
		}
		require.Empty(t, parents)
		require.Equal(t, []resource.Node{city}, paths[5].civil)
		if mode == model.StreetBusiness {
			nodes := paths[5].group
			require.Len(t, nodes, 2)
			require.Len(t, nodes[0].Code, 20)
			require.Len(t, nodes[1].Code, 20)
			require.Equal(t, "215", nodes[0].Code[10:13])
			require.Equal(t, "216", nodes[1].Code[10:13])
			require.Equal(t, nodes[1].Code, details[5].Target)
			second := makePaths()
			second[7] = resourcePaths{civil: []resource.Node{city, {ID: 3, Code: "441900004", Name: "南城街道", ParentID: 1}}}
			_, _, err := applyStreetPolicy(project, second, model.DirectoryOptions{StreetMode: mode})
			require.NoError(t, err)
			require.Equal(t, nodes, second[5].group)
			require.Equal(t, nodes[0].Code, second[7].group[0].Code)
			require.NotEqual(t, nodes[1].Code, second[7].group[1].Code)
		} else {
			require.Equal(t, model.StreetStandard, details[5].Mode)
			require.Equal(t, city.Code, details[5].Target)
		}
	}
	project.Bindings = []model.GbCascadeBusinessBinding{{SourceChannelID: 5, NodeCode: "44190000002160000001"}}
	paths := makePaths()
	_, _, err := applyStreetPolicy(project, paths, model.DirectoryOptions{StreetMode: model.StreetBusiness})
	require.NoError(t, err)
	require.False(t, paths[5].generated)
	require.Empty(t, paths[5].group)
	project.Platform.PublishCivil = false
	paths = makePaths()
	_, details, err := applyStreetPolicy(project, paths, model.DirectoryOptions{StreetMode: model.StreetUVP})
	require.NoError(t, err)
	require.Empty(t, details)
	require.Equal(t, makePaths(), paths)
}

func TestStreetPolicyRejectsOrphansAndCollisions(t *testing.T) {
	project := repository.ProjectionSnapshot{Platform: model.GbCascadePlatform{PublishCivil: true, PublishGroup: true, LocalDeviceID: "37010000002000000001"}}
	district := resource.Node{ID: 1, Code: "370103", Name: "市中区"}
	street := resource.Node{ID: 2, Code: "370103012", Name: "街道", ParentID: 1}
	for _, nodes := range [][]resource.Node{{street}, {{Code: "370102"}, street}} {
		_, _, err := applyStreetPolicy(project, map[uint64]resourcePaths{1: {civil: nodes}}, model.DirectoryOptions{StreetMode: model.StreetUVP})
		require.ErrorIs(t, err, ErrInvalidProjection)
	}
	paths := map[uint64]resourcePaths{1: {civil: []resource.Node{district, street}}}
	_, _, err := applyStreetPolicy(project, paths, model.DirectoryOptions{StreetMode: model.StreetBusiness})
	require.NoError(t, err)
	project.Nodes = []model.GbCascadeBusinessNode{{Code: paths[1].group[1].Code}}
	var snapshot Snapshot
	require.ErrorIs(t, snapshot.attachGroupPaths(project, paths), ErrInvalidProjection)
}

func TestQueryStreetAndAccessUnitAreSiblings(t *testing.T) {
	const unit, street = "37010301", "370103012"
	s := Snapshot{Items: []CatalogItem{
		{Kind: CatalogItemCivil, ID: "370103"}, {Kind: CatalogItemCivil, ID: unit}, {Kind: CatalogItemCivil, ID: street, ParentID: "370103"},
		{Kind: CatalogItemChannel, ID: "37010000001320000001", CivilCode: unit}, {Kind: CatalogItemChannel, ID: "37010000001320000002", CivilCode: street},
	}}
	for code, want := range map[string][]CatalogItem{unit: {s.Items[1], s.Items[3]}, street: {s.Items[2], s.Items[4]}, "370103": s.Items} {
		items, err := catalogItemsForQuery(s, "37010000002000000001", code)
		require.NoError(t, err)
		require.Equal(t, want, items)
	}
}
