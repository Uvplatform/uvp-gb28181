package repository

import (
	"context"
	"slices"

	"gorm.io/gorm"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/model"
)

// DirectoryDraft projects an edit on an isolated in-memory copy. It must not
// invoke runtime synchronization, write a grant, or consume an identity.
func (r *GormRepository) DirectoryDraft(ctx context.Context, platformID, revision uint64, nodes []BusinessNodeInput, bindings []BusinessBindingInput, changes BusinessGroupResourceChanges, publication BusinessGroupPublicationUpdate, authorize BusinessGroupSourceAuthorizer) (*ProjectionSnapshot, error) {
	p, err := r.ProjectionSnapshot(ctx, platformID)
	if err != nil {
		return nil, err
	}
	if p.Revision != revision || p.Platform.ConfigRevision != publication.ExpectedConfigRevision {
		return nil, ErrRevisionConflict
	}
	if err := applyDirectorySettings(&p.Platform, publication); err != nil {
		return nil, err
	}
	tx := r.db.WithContext(ctx)
	remove := make(map[uint64]bool, len(changes.UnshareChannelIDs))
	for _, id := range changes.UnshareChannelIDs {
		remove[id] = true
	}
	p.Channels = slices.DeleteFunc(p.Channels, func(c model.GbCascadeChannelProjection) bool { return remove[c.SourceChannelID] })
	if len(changes.ShareChannelIDs) > 0 {
		for _, id := range changes.ShareChannelIDs {
			if remove[id] {
				return nil, invalidBusinessGroup("同一通道不能同时新增和取消共享")
			}
		}
		plan, err := prepareBusinessGroupShares(tx, p.Platform, changes.ShareChannelIDs, authorize)
		if err != nil {
			return nil, err
		}
		plan.appendToDraft(p)
	}
	var stored []model.GbCascadeBusinessNode
	if p.Platform.PublishGroup {
		stored, err = validatePublishedBusinessGroup(tx, p.Platform, nodes, nil)
	} else {
		stored, err = validateBusinessGroup(tx, p.Platform, nodes, nil)
	}
	if err != nil {
		return nil, err
	}
	allowed := make(map[uint64]bool, len(p.Channels))
	for _, ch := range p.Channels {
		allowed[ch.SourceChannelID] = true
	}
	bindings = excludeBusinessGroupBindings(bindings, changes.UnshareChannelIDs)
	if err := validateTreeBindings(nodes, bindings, allowed); err != nil {
		return nil, err
	}
	p.Nodes = stored
	p.Bindings = nil
	for _, binding := range bindings {
		p.Bindings = append(p.Bindings, model.GbCascadeBusinessBinding{PlatformID: platformID, SourceChannelID: binding.SourceChannelID, NodeCode: binding.NodeCode})
	}
	return p, nil
}

// Device projection IDs are internal links. Use temporary keys above the
// active range. Outbound IDs come from the same allocator used on save.
func (plan *businessSharePlan) appendToDraft(p *ProjectionSnapshot) {
	var maxID uint64
	devices := make(map[uint64]uint64, len(p.Devices))
	for _, d := range p.Devices {
		maxID = max(maxID, d.ID)
		devices[d.SourceDeviceID] = d.ID
	}
	for _, s := range plan.sources {
		source := uint64(s.device.ID)
		if devices[source] != 0 {
			continue
		}
		d, ok := plan.deviceRows[source]
		if !ok {
			v := businessGroupDeviceInput(s.device)
			d = model.GbCascadeDeviceProjection{PlatformID: p.Platform.ID, SourceDeviceID: source, PublishedDeviceID: v.PublishedDeviceID, Name: v.Name, Manufacturer: v.Manufacturer, Model: v.Model, Parental: v.Parental}
		}
		maxID++
		d.ID, d.Active, d.DeletedAt = maxID, true, gorm.DeletedAt{}
		devices[source] = maxID
		p.Devices = append(p.Devices, d)
	}
	for _, input := range plan.channelInputs {
		ch, ok := plan.channelRows[input.SourceChannelID]
		if !ok {
			ch = model.GbCascadeChannelProjection{PlatformID: p.Platform.ID, SourceChannelID: input.SourceChannelID, PublishedChannelID: input.PublishedChannelID, Name: input.Name, PTZAllowed: input.PTZAllowed}
		}
		ch.DeviceProjectionID, ch.Active, ch.DeletedAt = devices[input.SourceDeviceID], true, gorm.DeletedAt{}
		p.Channels = append(p.Channels, ch)
	}
}
