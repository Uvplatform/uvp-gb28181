package resource

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	gb "uvplatform.com/uvp-gb28181/app/gb28181/models"
)

type Action string

const (
	Browse Action = "browse"
	Live   Action = "live"
	Record Action = "record"
	PTZ    Action = "ptz"
)

// Recipient is only used on read paths and the three explicit media actions.
// Management, downloads, external sharing and ownership checks continue to
// use the original owner/legacy-device scope.
type Recipient struct{ User, Home uint }

// ResolveRecipient always uses the current active principal and department.
// Never accept a department identifier supplied by the client for a share.
func ResolveRecipient(db *gorm.DB, user uint) (Recipient, error) {
	if user == 0 {
		return Recipient{}, ErrDenied
	}
	var row struct{ DeptID uint }
	res := clean(db).Table("sys_users").Select("dept_id").Where("id=? AND status=1 AND deleted_at IS NULL", user).Limit(1).Find(&row)
	if res.Error != nil {
		return Recipient{}, res.Error
	}
	if res.RowsAffected != 1 {
		return Recipient{}, ErrDenied
	}
	return Recipient{User: user, Home: row.DeptID}, nil
}

func (r Recipient) Grants(db *gorm.DB, action Action) *gorm.DB {
	q := clean(db).Table("gb_resource_grant rg").Where(`((rg.target_type = 'user' AND rg.target_id = ?) OR
 (rg.target_type = 'dept' AND rg.target_id = ? AND rg.target_id <> 0 AND EXISTS
 (SELECT 1 FROM sys_department rt WHERE rt.id=rg.target_id AND rt.deleted_at IS NULL AND (rt.status=1 OR rt.status IS NULL))))`, r.User, r.Home).
		Where("EXISTS (SELECT 1 FROM sys_users ru WHERE ru.id=? AND ru.status=1 AND ru.deleted_at IS NULL AND ru.dept_id=?)", r.User, r.Home)
	switch action {
	case Browse:
		return q
	case Live:
		return q.Where("rg.allow_live = ?", true)
	case Record:
		return q.Where("rg.allow_record = ?", true)
	case PTZ:
		return q.Where("rg.allow_ptz = ?", true)
	default:
		return q.Where("1=0")
	}
}
func (r Recipient) Nodes(db *gorm.DB, kind string, action Action) *gorm.DB {
	granted := r.Grants(db, action).Select("rg.source_id").Where("rg.source_kind=?", Folder)
	subtree := clean(db).Table("gb_resource_path").Select("node_id").Where("ancestor_id IN (?)", granted)
	q := clean(db).Model(&Node{}).Where("(owner_dept_id = ? OR id IN (?))", r.Home, subtree)
	if kind != "" {
		q = q.Where("tree_kind = ?", kind)
	}
	return q
}

// DepartmentSubtrees resolves only active descendants. A disabled/missing
// department never degenerates into the global (zero) department.
func DepartmentSubtrees(db *gorm.DB, roots []uint) (map[uint][]uint, error) {
	out := map[uint][]uint{}
	if len(roots) == 0 {
		return out, nil
	}
	var rows []struct{ ID, ParentID uint }
	if err := clean(db).Table("sys_department").Select("id,parent_id").Where("deleted_at IS NULL AND (status=1 OR status IS NULL)").Find(&rows).Error; err != nil {
		return nil, err
	}
	edges := map[uint][]uint{}
	active := map[uint]bool{}
	for _, r := range rows {
		edges[r.ParentID] = append(edges[r.ParentID], r.ID)
		active[r.ID] = true
	}
	for _, id := range roots {
		if !active[id] || id == 0 {
			continue
		}
		seen := map[uint]bool{id: true}
		queue := []uint{id}
		for i := 0; i < len(queue); i++ {
			for _, child := range edges[queue[i]] {
				if !seen[child] {
					queue = append(queue, child)
					seen[child] = true
				}
			}
		}
		out[id] = queue
	}
	return out, nil
}

// SharedChannels keeps the rights check inside the consuming SQL statement.
// In particular the epoch read for playback/PTZ cannot outlive a transfer.
func (r Recipient) SharedChannels(db *gorm.DB, action Action) (*gorm.DB, error) {
	grants := func(kind string) *gorm.DB {
		return r.Grants(db, action).Where("rg.source_kind = ?", kind).Select("rg.source_id")
	}
	fromNodes := EffectiveChannels(db).Joins("JOIN gb_resource_path rp ON rp.node_id=rm.node_id").Select("rc.id").Where("rp.ancestor_id IN (?)", grants(Folder))
	cond := clean(db).Where("sc.id IN (?)", grants(Channel)).Or("sd.id IN (?)", grants(Device)).Or("sc.id IN (?)", fromNodes)
	var depts []uint
	if err := grants(Department).Distinct().Pluck("rg.source_id", &depts).Error; err != nil {
		return nil, err
	}
	trees, err := DepartmentSubtrees(db, depts)
	if err != nil {
		return nil, err
	}
	for id, ids := range trees {
		cond = cond.Or("(sd.owner_dept_id IN ? AND EXISTS (?))", ids, grants(Department).Where("rg.source_id = ?", id))
	}
	return clean(db).Table("gb_channel sc").Joins("JOIN gb_device sd ON sd.device_id=sc.device_id AND sd.owner_dept_id=sc.owner_dept_id AND sd.deleted_at IS NULL").Where("sc.deleted_at IS NULL").Where(cond), nil
}

// Available is also used by small standalone databases that predate the
// resource migration. Missing tables never expand the caller's visibility.
func Available(db *gorm.DB) bool {
	return clean(db).Migrator().HasTable(&Grant{})
}

func (r Recipient) Extend(db *gorm.DB, action Action, idColumn string, device bool, base *gorm.DB) *gorm.DB {
	if r.User == 0 || !Available(db) {
		return base
	}
	shared, err := r.SharedChannels(db, action)
	if err != nil {
		db.AddError(err)
		return base
	}
	field := "sc.id"
	if device {
		field = "sd.id"
	}
	return base.Or(clause.Expr{SQL: idColumn + " IN (?)", Vars: []any{shared.Select(field)}})
}

// A shared channel must not disclose device configuration, stream identifiers,
// recording settings or snapshots. Return only the information used for browsing.
func ChannelSummary(ch gb.GbChannel) gb.GbChannel {
	return gb.GbChannel{ID: ch.ID, DeviceID: ch.DeviceID, ChannelID: ch.ChannelID, ChannelType: ch.ChannelType, Name: ch.Name, Alias: ch.Alias,
		Status: ch.Status, StatusEvent: ch.StatusEvent, AudioEnabled: ch.AudioEnabled, PTZType: ch.PTZType, Longitude: ch.Longitude, Latitude: ch.Latitude, CatalogPresent: ch.CatalogPresent}
}
