package catalog

import (
	"context"
	"slices"
	"strings"

	"gorm.io/gorm"

	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/model"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/repository"
	"uvplatform.com/uvp-gb28181/app/gb28181/civilcode"
	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
)

// Limit parameters even when an upstream publishes several thousand channels.
// Start a fresh GORM statement per batch so the IN clauses do not accumulate.
func loadPublicationRows[T any](query *gorm.DB, condition string, ids []uint64) ([]T, error) {
	var out []T
	for part := range slices.Chunk(ids, 400) {
		var rows []T
		if err := query.Session(&gorm.Session{}).Where(condition, part).Find(&rows).Error; err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// PublishedSnapshot is shared by the read-only directory preview, Catalog
// responses and manual pushes. Building one never initiates network traffic.
func PublishedSnapshot(ctx context.Context, db *gorm.DB, store *repository.GormRepository, platform *model.GbCascadePlatform) (Snapshot, error) {
	projection, err := store.ProjectionSnapshot(ctx, platform.ID)
	if err != nil {
		return Snapshot{}, err
	}
	return PublishProjection(ctx, db, projection, platform)
}

// PublishProjection consumes an isolated projection. Preview feeds the same
// projection builder as the SIP responder without committing the draft.
func PublishProjection(ctx context.Context, db *gorm.DB, projection *repository.ProjectionSnapshot, platform *model.GbCascadePlatform) (Snapshot, error) {
	// The preview may override either switch on its private copy. Build and
	// Publish must see the same switches, including explicit platform bindings.
	projection.Platform.PublishGroup = platform.PublishGroup
	projection.Platform.PublishCivil = platform.PublishCivil
	projection.Platform.PublishPlatform = platform.PublishPlatform
	options, err := platform.DirectoryOptions()
	if err != nil {
		return Snapshot{}, err
	}
	if options.GroupSource == model.GroupResource {
		// This is a private copy. Switching back to the upstream tree restores
		// the original bindings without overwriting them on disk.
		projection.Nodes = nil
		projection.Bindings = nil
		for i := range projection.Channels {
			projection.Channels[i].ParentOverride = ""
		}
	}
	facts := SourceFacts{DeviceOnline: map[uint64]bool{}, ChannelOnline: map[uint64]bool{}, ChannelStatusEvent: map[uint64]ResourceStatus{}, ChannelMetadata: map[uint64]ChannelMetadata{}}
	// Read only the resources selected for this upstream, never the entire device catalog.
	type statusRow struct {
		ID     uint64
		Status int
	}
	type channelRow struct {
		ID           uint64
		Status       int
		StatusEvent  string
		Manufacturer string
		Model        string
		Owner        string
		CivilCode    string
		PTZType      int
	}
	var deviceIDs, channelIDs, skipped []uint64
	deviceMappings := make(map[uint64]bool, len(projection.Devices))
	for _, d := range projection.Devices {
		deviceIDs = append(deviceIDs, d.SourceDeviceID)
		deviceMappings[d.ID] = true
	}
	for _, c := range projection.Channels {
		channelIDs = append(channelIDs, c.SourceChannelID)
	}
	if len(deviceIDs) > 0 {
		rows, err := loadPublicationRows[statusRow](db.WithContext(ctx).Table("gb_device").Select("id,status"), "id IN ?", deviceIDs)
		if err != nil {
			return Snapshot{}, err
		}
		for _, r := range rows {
			facts.DeviceOnline[r.ID] = r.Status == 1
		}
	}
	if len(channelIDs) > 0 {
		query := db.WithContext(ctx).Table("gb_channel").Where("catalog_present = ? AND deleted_at IS NULL", true).
			Select("id,status,status_event,manufacturer,model,owner,civil_code,ptz_type")
		channels, err := loadPublicationRows[channelRow](query, "id IN ?", channelIDs)
		if err != nil {
			return Snapshot{}, err
		}
		// 下级的扩展目录编码只在本地展示。向上级仍使用入库时解析的标准区划。
		var extended []uint64
		for _, ch := range channels {
			if ch.CivilCode != "" && len(ch.CivilCode) != 6 {
				extended = append(extended, ch.ID)
			}
		}
		standard := map[uint64]string{}
		if len(extended) > 0 {
			query := db.WithContext(ctx).Select("channel_id,civil_code").
				Where("source = ? AND node_type = ? AND civil_code <> ''", gbmodels.NodeSourceCatalog, gbmodels.NodeTypeChannel)
			nodes, err := loadPublicationRows[gbmodels.GbCatalogNode](query, "channel_id IN ?", extended)
			if err != nil {
				return Snapshot{}, err
			}
			for _, n := range nodes {
				if n.ChannelID == nil {
					continue
				}
				standard[uint64(*n.ChannelID)] = n.CivilCode
			}
		}
		for _, r := range channels {
			if code := standard[r.ID]; code != "" {
				r.CivilCode = code
			}
			facts.ChannelOnline[r.ID] = r.Status == 1
			switch r.StatusEvent {
			case "VLOST":
				facts.ChannelStatusEvent[r.ID] = ResourceStatusVideoLost
			case "DEFECT":
				facts.ChannelStatusEvent[r.ID] = ResourceStatusDefect
			}
			facts.ChannelMetadata[r.ID] = ChannelMetadata{Manufacturer: r.Manufacturer, Model: r.Model, Owner: r.Owner, CivilCode: r.CivilCode, PTZType: r.PTZType}
		}
		// Keep the published mapping reserved, but do not publish resources the
		// source device has withdrawn. Reappearance reuses the same mapping.
		current := projection.Channels[:0]
		for _, channel := range projection.Channels {
			if _, exists := facts.ChannelOnline[channel.SourceChannelID]; !exists {
				continue
			}
			// A stale channel mapping must neither publish without its own
			// active parent nor invalidate other grants on this platform.
			if !deviceMappings[channel.DeviceProjectionID] {
				skipped = append(skipped, channel.SourceChannelID)
				continue
			}
			current = append(current, channel)
		}
		projection.Channels = current
	}
	snapshot, err := Build(*projection, facts)
	if err != nil {
		return Snapshot{}, err
	}
	settings := gbconfig.CurrentCascadeSettings()
	paths, err := loadResourcePaths(db.WithContext(ctx), *platform, snapshot)
	if err != nil {
		return Snapshot{}, err
	}
	streetParents, streets, err := applyStreetPolicy(*projection, paths, options)
	if err != nil {
		return Snapshot{}, err
	}
	names := snapshot.applyCivilPaths(paths)
	if err = snapshot.attachGroupPaths(*projection, paths); err != nil {
		return Snapshot{}, err
	}

	lookup := func(code string) string {
		if name, ok := names[code]; ok {
			return name
		}
		lookupCode := code
		if len(code) < 6 {
			lookupCode += strings.Repeat("0", 6-len(code))
		}
		var row civilcode.SysCivilCode
		if err := db.WithContext(ctx).Where("code = ?", lookupCode).First(&row).Error; err == nil {
			names[code] = row.Name
		} else {
			names[code] = ""
		}
		return names[code]
	}
	snapshot = snapshot.Publish(*platform, PublicationSettings{
		PlatformName: settings.PlatformName, Manufacturer: settings.Manufacturer, Model: settings.Model,
		CivilCode: settings.CivilCode, Address: settings.Address, CivilName: lookup, StreetParents: streetParents,
	})
	snapshot.Streets = streets
	snapshot.SkippedChannelIDs = skipped
	return snapshot, nil
}
