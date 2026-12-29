package resource

import (
	"errors"

	"gorm.io/gorm"
)

type Target struct {
	Type string
	ID   uint
}
type GrantChange struct {
	SourceKind string   `json:"sourceKind"`
	Sources    []uint   `json:"sources"`
	Targets    []Target `json:"targets"`
	Rights
	Revoke []uint `json:"revoke"`
}

func checkSources(tx *gorm.DB, a Access, kind string, ids []uint) error {
	switch kind {
	case Device, Channel:
		_, err := ownedTargets(tx, a, kind, ids)
		return err
	case Folder:
		var count int64
		if err := tx.Model(&Node{}).Where("owner_dept_id=? AND id IN ?", a.Home, ids).Count(&count).Error; err != nil {
			return err
		}
		if int(count) != len(ids) {
			return ErrDenied
		}
		if !a.All {
			for _, id := range ids {
				if err := SubtreeDevices(tx, id).Where("rd.owner_dept_id NOT IN ?", a.Departments).Limit(1).Count(&count).Error; err != nil {
					return err
				}
				if count != 0 {
					return ErrDenied
				}
			}
		}
	case Department:
		trees, err := DepartmentSubtrees(tx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if len(trees[id]) == 0 {
				return ErrDenied
			}
			for _, dept := range trees[id] {
				if !a.Owns(dept) {
					return ErrDenied
				}
			}
		}
	default:
		return ErrDenied
	}
	return nil
}

// ApplyGrants accepts validated workbench targets. Existing rights are merged
// monotonically. Replacement changes the grant id so a stale revoke cannot
// cancel rights granted in a different administrator's intervening operation.
func ApplyGrants(tx *gorm.DB, a Access, in GrantChange) (int, error) {
	if a.User == 0 || !a.Owns(a.Home) {
		return 0, ErrDenied
	}
	if len(in.Revoke) > 0 {
		ids, err := uniqueIDs(in.Revoke, 500)
		if err != nil {
			return 0, err
		}
		var grants []Grant
		if err = tx.Where("owner_dept_id=? AND id IN ?", a.Home, ids).Find(&grants).Error; err != nil {
			return 0, err
		}
		if len(ids) != len(grants) {
			return 0, ErrDenied
		}
		groups := map[string][]uint{}
		for _, g := range grants {
			groups[g.SourceKind] = append(groups[g.SourceKind], g.SourceID)
		}
		for kind, values := range groups {
			sources, err := uniqueIDs(values, 500)
			if err != nil {
				return 0, err
			}
			if err = checkSources(tx, a, kind, sources); err != nil && !a.All {
				return 0, err
			}
		}
		res := tx.Where("owner_dept_id=? AND id IN ?", a.Home, ids).Delete(&Grant{})
		return int(res.RowsAffected), res.Error
	}
	ids, err := uniqueIDs(in.Sources, 500)
	if err != nil {
		return 0, err
	}
	if (!in.Live && !in.Record && !in.PTZ) || len(in.Targets) == 0 || len(in.Targets) > 100 || len(ids)*len(in.Targets) > 2000 {
		return 0, errors.New("请选择授权对象与权限，单次最多处理 2000 条授权")
	}
	if (in.SourceKind == Folder || in.SourceKind == Department) && len(ids) != 1 {
		return 0, errors.New("请每次授权一个目录")
	}
	if err = checkSources(tx, a, in.SourceKind, ids); err != nil {
		return 0, err
	}
	var previous []Grant
	if err = tx.Where("owner_dept_id=? AND source_kind=? AND source_id IN ?", a.Home, in.SourceKind, ids).Find(&previous).Error; err != nil {
		return 0, err
	}
	type key struct {
		source uint
		target Target
	}
	existing := map[key]Grant{}
	for _, g := range previous {
		existing[key{g.SourceID, Target{g.TargetType, g.TargetID}}] = g
	}
	var replace []uint
	var added []Grant
	for _, id := range ids {
		for _, t := range in.Targets {
			if t.ID == 0 || (t.Type != "user" && t.Type != "dept") {
				return 0, ErrDenied
			}
			old := existing[key{id, t}]
			next := Rights{old.Live || in.Live, old.Record || in.Record, old.PTZ || in.PTZ}
			if next == old.Rights {
				continue
			}
			if old.ID != 0 {
				replace = append(replace, old.ID)
			}
			pk, err := newID()
			if err != nil {
				return 0, err
			}
			added = append(added, Grant{ID: pk, OwnerDeptID: a.Home, CreatedBy: a.User, SourceKind: in.SourceKind, SourceID: id, TargetType: t.Type, TargetID: t.ID, Rights: next})
		}
	}
	for start := 0; start < len(replace); start += 400 {
		if err := tx.Where("id IN ?", replace[start:min(start+400, len(replace))]).Delete(&Grant{}).Error; err != nil {
			return 0, err
		}
	}
	if len(added) > 0 {
		if err = tx.CreateInBatches(&added, 70).Error; err != nil {
			return 0, err
		}
	}
	return len(added), nil
}

type GrantView struct {
	Grant
	SourceName string `json:"sourceName"`
	SourceCode string `json:"sourceCode"`
	TargetName string `json:"targetName"`
	Invalid    bool   `json:"invalid"`
}

func ListGrants(db *gorm.DB, a Access) ([]GrantView, error) {
	var rows []GrantView
	if !a.Owns(a.Home) {
		return nil, ErrDenied
	}
	q := db.Table("gb_resource_grant g").
		Joins("LEFT JOIN gb_resource_node n ON g.source_kind='node' AND n.id=g.source_id AND n.owner_dept_id=g.owner_dept_id").
		Joins("LEFT JOIN sys_department dp ON g.source_kind='department' AND dp.id=g.source_id AND dp.deleted_at IS NULL").
		Joins("LEFT JOIN gb_device d ON g.source_kind='device' AND d.id=g.source_id AND d.deleted_at IS NULL").
		Joins("LEFT JOIN gb_channel c ON g.source_kind='channel' AND c.id=g.source_id AND c.deleted_at IS NULL").
		Joins("LEFT JOIN sys_department t ON g.target_type='dept' AND t.id=g.target_id AND t.deleted_at IS NULL").
		Joins("LEFT JOIN sys_users u ON g.target_type='user' AND u.id=g.target_id AND u.deleted_at IS NULL").
		Where("g.owner_dept_id=?", a.Home)
	if !a.All {
		q = q.Where("(n.id IS NOT NULL OR dp.id IN ? OR d.owner_dept_id IN ? OR c.owner_dept_id IN ?)", a.Departments, a.Departments, a.Departments)
		q = q.Where("(u.dept_id IN ? OR t.id IN ? OR (u.id IS NULL AND t.id IS NULL))", a.Departments, a.Departments)
	}
	err := q.Select(`g.*,COALESCE(n.name,dp.name,NULLIF(d.alias,''),d.name,NULLIF(c.alias,''),c.name,'') AS source_name,
 COALESCE(n.node_code,d.device_id,c.channel_id,'') AS source_code,
 COALESCE(t.name,NULLIF(u.nick_name,''),u.username,'') AS target_name,
 CASE WHEN (t.id IS NOT NULL AND (t.status IS NULL OR t.status=1)) OR u.status=1 THEN 0 ELSE 1 END AS invalid`).
		Order("g.updated_at DESC,g.id").Find(&rows).Error
	return rows, err
}
