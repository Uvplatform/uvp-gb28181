package catalog

import (
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"

	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/model"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/repository"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
)

type resourcePaths struct {
	civil, group []resource.Node
	generated    bool
}

// Only an owner's local classification can decorate an already authorized
// channel. Neither a personal folder nor a received share can add a leaf.
func loadResourcePaths(db *gorm.DB, platform model.GbCascadePlatform, s Snapshot) (map[uint64]resourcePaths, error) {
	var ids []uint64
	for _, item := range s.Items {
		if t, ok := s.LookupPublishedChannel(item.ID); ok {
			ids = append(ids, t.SourceChannelID)
		}
	}
	if len(ids) == 0 || (!platform.PublishCivil && !platform.PublishGroup) || !db.Migrator().HasTable(&resource.Member{}) {
		return nil, nil
	}
	var kinds []string
	if platform.PublishCivil {
		kinds = append(kinds, resource.Civil)
	}
	if platform.PublishGroup {
		kinds = append(kinds, resource.Group)
	}
	type link struct {
		ChannelID           uint64
		NodeID, OwnerDeptID uint
	}
	var links []link
	for part := range slices.Chunk(ids, 400) {
		var rows []link
		err := resource.EffectiveChannels(db).Joins("JOIN gb_resource_node rn ON rn.id=rm.node_id AND rn.owner_dept_id=rm.owner_dept_id").
			Where("rc.id IN ? AND rc.owner_dept_id=rm.owner_dept_id AND rn.tree_kind IN ?", part, kinds).
			Select("rc.id AS channel_id,rm.node_id,rm.owner_dept_id").Order("rm.target_kind,rn.node_code").Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		links = append(links, rows...)
	}
	var leaves []uint
	seen := map[uint]bool{}
	for _, l := range links {
		if !seen[l.NodeID] {
			seen[l.NodeID] = true
			leaves = append(leaves, l.NodeID)
		}
	}
	nodes := map[uint]resource.Node{}
	for part := range slices.Chunk(leaves, 400) {
		var rows []resource.Node
		if err := db.Where("id IN (?)", db.Model(&resource.Path{}).Select("ancestor_id").Where("node_id IN ?", part)).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, n := range rows {
			nodes[n.ID] = n
		}
	}
	paths := map[uint64]resourcePaths{}
	for _, l := range links {
		p := paths[l.ChannelID]
		kind := nodes[l.NodeID].Kind
		// Prefer a direct channel assignment, then the lowest code. A GB
		// channel can publish one parent even when it belongs to several groups.
		if kind == resource.Civil && len(p.civil) > 0 || kind == resource.Group && len(p.group) > 0 {
			continue
		}
		var path []resource.Node
		id := l.NodeID
		for id != 0 && len(path) < 16 {
			n, ok := nodes[id]
			if !ok || n.Kind != kind || n.OwnerDeptID != l.OwnerDeptID || n.Name == "" {
				break
			}
			path = append(path, n)
			id = n.ParentID
		}
		if id != 0 || len(path) == 0 {
			continue
		}
		slices.Reverse(path)
		if kind == resource.Civil {
			p.civil = path
		} else if kind == resource.Group {
			p.group = path
		}
		paths[l.ChannelID] = p
	}
	return paths, nil
}

// Replace source codes before Publish synthesizes civil nodes, so no
// obsolete provincial or county branches are left behind.
func (s *Snapshot) applyCivilPaths(paths map[uint64]resourcePaths) map[string]string {
	names := map[string]string{}
	for id, p := range paths {
		if len(p.civil) == 0 {
			continue
		}
		metadata, ok := s.channelMetadata[id]
		if !ok {
			continue
		}
		valid := true
		for i, n := range p.civil {
			if (!validCivilCode(n.Code) && !isStreetCode(n.Code)) || i > 0 && !strings.HasPrefix(n.Code, p.civil[i-1].Code) {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		for _, n := range p.civil {
			if names[n.Code] == "" || n.Name < names[n.Code] {
				names[n.Code] = n.Name
			}
		}
		metadata.CivilCode = p.civil[len(p.civil)-1].Code
		s.channelMetadata[id] = metadata
	}
	return names
}

func (s *Snapshot) attachGroupPaths(project repository.ProjectionSnapshot, paths map[uint64]resourcePaths) error {
	platform := project.Platform
	if !platform.PublishGroup || len(paths) == 0 || validatePublishedID(platform.LocalDeviceID) != nil || platform.LocalDeviceID[10:13] != "200" {
		return nil
	}
	explicit := map[uint64]bool{}
	for _, b := range project.Bindings {
		explicit[b.SourceChannelID] = true
	}
	for _, c := range project.Channels {
		if c.ParentOverride != "" {
			explicit[c.SourceChannelID] = true
		}
	}
	reserved := map[string]bool{platform.LocalDeviceID: true, platform.UpstreamServerID: true}
	for _, n := range project.Nodes {
		reserved[n.Code] = true
	}
	// A group requires a system parent, as in Build's native business tree.
	// Never repurpose a published channel/device as the system identity.
	if s.HasPublishedID(platform.LocalDeviceID) && !slices.ContainsFunc(s.Items, func(item CatalogItem) bool {
		return item.ID == platform.LocalDeviceID && item.Kind == CatalogItemPlatform
	}) {
		return nil
	}
	// Identical civil codes from distinct departments can share one generated
	// branch, but generated IDs must never collide with real group IDs.
	generated := map[string]string{}
	for _, path := range paths {
		if path.generated {
			for _, n := range path.group {
				if reserved[n.Code] || s.HasPublishedID(n.Code) || (generated[n.Code] != "" && generated[n.Code] != n.Name) {
					return fmt.Errorf("%w: 街道分组编码冲突 %s", ErrInvalidProjection, n.Code)
				}
				generated[n.Code] = n.Name
			}
		}
	}
	added := map[string]uint{}
	var folders, leaves []CatalogItem
	for _, item := range s.Items {
		if item.Kind != CatalogItemChannel {
			folders = append(folders, item)
			continue
		}
		t, ok := s.LookupPublishedChannel(item.ID)
		path := paths[t.SourceChannelID].group
		valid := ok && !explicit[t.SourceChannelID] && len(path) > 0 && !strings.Contains(item.ParentID, "/")
		if valid {
			for i, n := range path {
				code := "215"
				if i > 0 {
					code = "216"
				}
				if !paths[t.SourceChannelID].generated && generated[n.Code] != "" {
					return fmt.Errorf("%w: 本地分组与街道分组编码冲突 %s", ErrInvalidProjection, n.Code)
				}
				if validatePublishedID(n.Code) != nil || n.Code[10:13] != code || reserved[n.Code] || s.HasPublishedID(n.Code) && added[n.Code] != n.ID && generated[n.Code] == "" {
					valid = false
					break
				}
			}
		}
		if valid {
			if !s.HasPublishedID(platform.LocalDeviceID) {
				folders = append(folders, CatalogItem{ID: platform.LocalDeviceID, Kind: CatalogItemPlatform, Name: platform.Name, Status: ResourceStatusOnline})
				s.publishedIDs[platform.LocalDeviceID] = struct{}{}
			}
			for i, n := range path {
				if added[n.Code] != 0 {
					continue
				}
				folder := CatalogItem{ID: n.Code, Kind: CatalogItemBusinessGroup, Name: n.Name, Parental: 1, Status: ResourceStatusOnline}
				if i == 0 {
					folder.ParentID = platform.LocalDeviceID
				} else {
					folder.Kind = CatalogItemVirtualOrganization
					folder.BusinessGroupID = path[0].Code
					if i > 1 {
						folder.ParentID = path[i-1].Code
					}
				}
				folders = append(folders, folder)
				s.publishedIDs[n.Code] = struct{}{}
				added[n.Code] = n.ID
			}
			// Use the same device/organization path as appendChannelItems.
			// Publish replaces the physical parent with the platform, and the
			// edition-specific XML writer emits BusinessGroupID on the org only.
			item.ParentID += "/" + path[len(path)-1].Code
		}
		leaves = append(leaves, item)
	}
	s.Items = append(folders, leaves...)
	s.SumNum = len(s.Items)
	return nil
}
