package resource

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
)

func uniqueIDs(ids []uint, limit int) ([]uint, error) {
	if len(ids) == 0 || len(ids) > limit {
		return nil, fmt.Errorf("每次请选择 1 至 %d 项", limit)
	}
	seen := make(map[uint]bool, len(ids))
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			return nil, ErrDenied
		}
		if !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out, nil
}

// Use the device and the channel owner together. A stale channel from a
// previous registration/transfer must never become a grantable resource.
func ownedTargets(tx *gorm.DB, a Access, kind string, ids []uint) (*gorm.DB, error) {
	var q *gorm.DB
	switch kind {
	case Device:
		q = a.Owner(tx.Table("gb_device rd"), "rd.owner_dept_id").Where("rd.deleted_at IS NULL AND rd.id IN ?", ids)
	case Channel:
		q = a.Owner(tx.Table("gb_channel rc").Joins("JOIN gb_device rd ON rd.device_id=rc.device_id AND rd.owner_dept_id=rc.owner_dept_id AND rd.deleted_at IS NULL"), "rc.owner_dept_id").Where("rc.deleted_at IS NULL AND rc.id IN ?", ids)
	default:
		return nil, ErrDenied
	}
	var count int64
	if err := q.Session(&gorm.Session{}).Count(&count).Error; err != nil {
		return nil, err
	}
	if int(count) != len(ids) {
		return nil, ErrDenied
	}
	return q, nil
}

func assignMembers(tx *gorm.DB, a Access, n Node, in Change) (Result, error) {
	out := Result{ID: n.ID}
	ids, err := uniqueIDs(in.Targets, 500)
	if err != nil {
		return out, err
	}
	q, err := ownedTargets(tx, a, in.TargetKind, ids)
	if err != nil {
		return out, err
	}
	existing := tx.Where("owner_dept_id = ? AND dimension = ? AND target_kind = ? AND target_id IN ?", a.Home, n.dimension(), in.TargetKind, ids)
	if in.Action == "remove" {
		res := existing.Where("node_id = ?", n.ID).Delete(&Member{})
		out.Assigned = int(res.RowsAffected)
		out.Skipped = len(ids) - out.Assigned
		return out, res.Error
	}
	var current []Member
	if err = existing.Session(&gorm.Session{}).Find(&current).Error; err != nil {
		return out, err
	}
	prev := map[uint]uint{}
	for _, m := range current {
		prev[m.TargetID] = m.NodeID
	}
	if in.Action == "match" {
		if n.Kind != Civil || in.TargetKind != Channel || len(n.Code) != 6 {
			return out, errors.New("只支持按前六位国标编码关联区县通道")
		}
		var matches []struct {
			ID        uint
			ChannelID string
		}
		if err = q.Select("rc.id, rc.channel_id").Where("NOT EXISTS (SELECT 1 FROM gb_resource_member m WHERE m.owner_dept_id=? AND m.dimension=? AND m.target_kind=? AND m.target_id=rd.id)", a.Home, Civil, Device).Find(&matches).Error; err != nil {
			return out, err
		}
		for _, v := range matches {
			if prev[v.ID] == 0 && nationalCode.MatchString(v.ChannelID) && v.ChannelID[:6] == n.Code {
				prev[v.ID] = 0
			} else {
				prev[v.ID] = n.ID
			}
		}
		seen := map[uint]bool{}
		for _, v := range matches {
			seen[v.ID] = true
		}
		for _, id := range ids {
			if !seen[id] {
				prev[id] = n.ID
			}
		}
	}
	var add []Member
	var move []uint
	for _, id := range ids {
		if prev[id] == n.ID {
			out.Skipped++
			continue
		}
		if prev[id] != 0 {
			move = append(move, id)
		}
		add = append(add, Member{NodeID: n.ID, OwnerDeptID: a.Home, Dimension: n.dimension(), TargetKind: in.TargetKind, TargetID: id, CreatedBy: a.User})
	}
	if len(move) > 0 {
		if err = existing.Where("target_id IN ?", move).Delete(&Member{}).Error; err != nil {
			return out, err
		}
	}
	if len(add) > 0 {
		if err = tx.CreateInBatches(&add, 80).Error; err != nil {
			return out, err
		}
	}
	out.Assigned = len(add)
	return out, nil
}

func clean(db *gorm.DB) *gorm.DB { return db.Session(&gorm.Session{NewDB: true, Initialized: true}) }

// EffectiveChannels is shared by list filters, grant checks and cascade
// projection. A channel assignment replaces its device's assignment in that
// department and dimension only. Group membership is additive.
func EffectiveChannels(db *gorm.DB) *gorm.DB {
	return clean(db).Table("gb_resource_member rm").
		Joins("LEFT JOIN gb_channel bound ON rm.target_kind='channel' AND bound.id=rm.target_id AND bound.deleted_at IS NULL").
		Joins("JOIN gb_device rd ON rd.deleted_at IS NULL AND ((rm.target_kind='device' AND rm.target_id=rd.id) OR (rd.device_id=bound.device_id AND rd.owner_dept_id=bound.owner_dept_id))").
		Joins("JOIN gb_channel rc ON rc.device_id = rd.device_id AND rc.owner_dept_id = rd.owner_dept_id AND rc.deleted_at IS NULL AND (rm.target_kind = 'device' OR rm.target_id = rc.id)").
		Where(`(rm.target_kind = 'channel' OR rm.dimension NOT IN ('area','civil') OR NOT EXISTS
    (SELECT 1 FROM gb_resource_member rx WHERE rx.owner_dept_id=rm.owner_dept_id AND rx.target_kind='channel' AND rx.target_id=rc.id AND rx.dimension=rm.dimension))`)
}

func SubtreeChannels(db *gorm.DB, id uint) *gorm.DB {
	return EffectiveChannels(db).Joins("JOIN gb_resource_path rp ON rp.node_id=rm.node_id").Where("rp.ancestor_id = ?", id)
}

// Include explicitly assigned zero-channel devices in the device list.
func SubtreeDevices(db *gorm.DB, id uint) *gorm.DB {
	return clean(db).Table("gb_resource_member rm").Joins("JOIN gb_resource_path rp ON rp.node_id=rm.node_id").
		Joins("LEFT JOIN gb_channel rc ON rm.target_kind='channel' AND rc.id=rm.target_id AND rc.deleted_at IS NULL").
		Joins("JOIN gb_device rd ON rd.deleted_at IS NULL AND ((rm.target_kind='device' AND rd.id=rm.target_id) OR (rd.device_id=rc.device_id AND rd.owner_dept_id=rc.owner_dept_id))").
		Where("rp.ancestor_id = ?", id)
}
