package resource

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"
)

type Row struct {
	Code string `json:"code"`
	Name string `json:"name"`
}
type Change struct {
	Action   string `json:"action"`
	Kind     string `json:"kind"`
	ID       uint   `json:"id"`
	ParentID uint   `json:"parentId"`
	Row
	TargetKind string `json:"targetKind"`
	Targets    []uint `json:"targets"`
	Rows       []Row  `json:"rows"`
}
type Result struct {
	ID       uint `json:"id,omitempty"`
	Added    int  `json:"added"`
	Skipped  int  `json:"skipped"`
	Assigned int  `json:"assigned"`
}

var civilCode = regexp.MustCompile(`^([0-9]{2}|[0-9]{4}|[0-9]{6}|[0-9]{8}|[0-9]{9})$`)
var nationalCode = regexp.MustCompile(`^[0-9]{20}$`)

func civilParent(code string) string {
	if len(code) == 9 {
		switch code[:6] {
		case "441900", "442000", "460400":
			return code[:4]
		}
		return code[:6]
	}
	if len(code) < 2 {
		return ""
	}
	return code[:len(code)-2]
}
func validName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= 80 && !strings.ContainsAny(name, "\r\n\t\x00")
}

func pathOf(n Node, nodes map[uint]Node) ([]Path, error) {
	path := []Path{{n.ID, n.ID}}
	for up := n.ParentID; up != 0; {
		parent, ok := nodes[up]
		if !ok || up == n.ID || len(path) >= 16 {
			return nil, errors.New("上级目录不存在、存在循环或超过 16 层")
		}
		path = append(path, Path{n.ID, up})
		up = parent.ParentID
	}
	return path, nil
}

// ChangeTree runs under the authority gate shared by transfers, grants and
// catalog edits. Validate the entire operation before committing any part.
func ChangeTree(tx *gorm.DB, a Access, in Change) (Result, error) {
	var out Result
	if !Local(in.Kind) || a.User == 0 || !a.Owns(a.Home) {
		return out, ErrDenied
	}
	if in.Action == "build" && in.Kind == Civil {
		return buildCivil(tx, a, in.Rows)
	}
	var n Node
	if in.Action != "create" {
		res := tx.Where("owner_dept_id = ? AND tree_kind = ? AND id = ?", a.Home, in.Kind, in.ID).Limit(1).Find(&n)
		if res.Error != nil {
			return out, res.Error
		}
		if res.RowsAffected != 1 {
			return out, ErrDenied
		}
		out.ID = n.ID
	}
	switch in.Action {
	case "assign", "remove", "match":
		return assignMembers(tx, a, n, in)
	case "delete":
		var count int64
		for _, q := range []*gorm.DB{
			tx.Model(&Node{}).Where("parent_id = ?", n.ID),
			tx.Model(&Member{}).Where("node_id = ?", n.ID),
			tx.Model(&Grant{}).Where("source_kind = ? AND source_id = ?", Folder, n.ID),
		} {
			if err := q.Count(&count).Error; err != nil {
				return out, err
			}
			if count > 0 {
				return out, errors.New("请先移除子目录、直属资源和本目录授权")
			}
		}
		if err := tx.Where("node_id = ?", n.ID).Delete(&Path{}).Error; err != nil {
			return out, err
		}
		return out, tx.Delete(&n).Error
	case "create", "edit":
	default:
		return out, errors.New("目录操作不支持")
	}
	var all []Node
	if err := tx.Where("owner_dept_id = ? AND tree_kind = ?", a.Home, in.Kind).Find(&all).Error; err != nil {
		return out, err
	}
	index := make(map[uint]Node, len(all)+1)
	for _, v := range all {
		index[v.ID] = v
	}
	if in.Action == "create" {
		id, err := newID()
		if err != nil {
			return out, err
		}
		n = Node{ID: id, Kind: in.Kind, OwnerDeptID: a.Home, CreatedBy: a.User, ParentID: in.ParentID, Code: strings.TrimSpace(in.Code)}
		out.ID = id
	} else if in.Kind != Area && (in.ParentID != n.ParentID || (in.Code != "" && in.Code != n.Code)) {
		return out, errors.New("行政区划和业务分组仅支持修改名称")
	}
	oldParent := n.ParentID
	n.Name = strings.TrimSpace(in.Name)
	if !validName(n.Name) {
		return out, errors.New("目录名称需为 1 至 80 个字符")
	}
	if in.Kind == Area {
		n.Code = ""
		n.ParentID = in.ParentID
	}
	if n.ParentID != 0 && index[n.ParentID].ID == 0 {
		return out, errors.New("上级目录不存在")
	}
	if in.Kind == Civil && (!civilCode.MatchString(n.Code) || civilParent(n.Code) != index[n.ParentID].Code) {
		return out, errors.New("请使用与上级区划匹配的 2、4、6、8 或 9 位数字编码")
	}
	if in.Kind == Group {
		t := "215"
		if n.ParentID != 0 {
			t = "216"
		}
		if !nationalCode.MatchString(n.Code) || n.Code[10:13] != t {
			return out, fmt.Errorf("请输入 20 位国标编码，第 11 至 13 位应为 %s", t)
		}
	}
	for _, v := range all {
		if v.ID == n.ID {
			continue
		}
		if n.Code != "" && n.Code == v.Code {
			return out, errors.New("目录编码已存在")
		}
		if v.ParentID == n.ParentID && strings.EqualFold(v.Name, n.Name) {
			return out, errors.New("同级目录名称已存在")
		}
	}
	index[n.ID] = n
	paths, err := pathOf(n, index)
	if err != nil {
		return out, err
	}
	if in.Action == "create" {
		if err = tx.Create(&n).Error; err != nil {
			return out, err
		}
		out.Added = 1
		return out, tx.Create(&paths).Error
	}
	if oldParent != n.ParentID {
		// A move can place the subtree under an existing dynamic grant.
		if err = checkSources(tx, a, Folder, []uint{n.ID}); err != nil {
			return out, err
		}
		// Rebuild only the moved subtree. Ancestors outside the subtree lose
		// inherited access immediately; explicit grants follow the moved node.
		var descendants []uint
		if err = tx.Model(&Path{}).Where("ancestor_id = ?", n.ID).Pluck("node_id", &descendants).Error; err != nil {
			return out, err
		}
		for start := 0; start < len(descendants); start += 300 {
			chunk := descendants[start:min(start+300, len(descendants))]
			var rows []Path
			for _, id := range chunk {
				sub, err := pathOf(index[id], index)
				if err != nil {
					return out, err
				}
				rows = append(rows, sub...)
			}
			if err = tx.Where("node_id IN ?", chunk).Delete(&Path{}).Error; err != nil {
				return out, err
			}
			if err = tx.CreateInBatches(&rows, 300).Error; err != nil {
				return out, err
			}
		}
	}
	return out, tx.Model(&n).Updates(map[string]any{"parent_id": n.ParentID, "name": n.Name}).Error
}

func buildCivil(tx *gorm.DB, a Access, rows []Row) (Result, error) {
	var out Result
	if len(rows) == 0 || len(rows) > 50000 {
		return out, errors.New("请选择 1 至 50000 个区划")
	}
	var all []Node
	if err := tx.Where("owner_dept_id = ? AND tree_kind = ?", a.Home, Civil).Find(&all).Error; err != nil {
		return out, err
	}
	index := make(map[uint]Node, len(all)+len(rows))
	byCode := make(map[string]Node, len(all)+len(rows))
	for _, n := range all {
		index[n.ID] = n
		byCode[n.Code] = n
	}
	sort.SliceStable(rows, func(i, j int) bool { return len(rows[i].Code) < len(rows[j].Code) })
	var added []Node
	var paths []Path
	for _, r := range rows {
		r.Name = strings.TrimSpace(r.Name)
		if !validName(r.Name) || !civilCode.MatchString(r.Code) {
			return out, fmt.Errorf("区划编码或名称无效 %s", r.Code)
		}
		if old, ok := byCode[r.Code]; ok {
			if old.Name != r.Name {
				return out, fmt.Errorf("同一编码对应不同名称 %s", r.Code)
			}
			out.Skipped++
			continue
		}
		parent := civilParent(r.Code)
		if parent != "" && byCode[parent].ID == 0 {
			return out, fmt.Errorf("缺少上级区划 %s", parent)
		}
		id, err := newID()
		if err != nil {
			return out, err
		}
		n := Node{ID: id, Kind: Civil, Code: r.Code, Name: r.Name, OwnerDeptID: a.Home, ParentID: byCode[parent].ID, CreatedBy: a.User}
		sub, err := pathOf(n, index)
		if err != nil {
			return out, err
		}
		index[id] = n
		byCode[n.Code] = n
		paths = append(paths, sub...)
		added = append(added, n)
	}
	out.Added = len(added)
	if len(added) == 0 {
		return out, nil
	}
	if err := tx.CreateInBatches(&added, 80).Error; err != nil {
		return out, err
	}
	return out, tx.CreateInBatches(&paths, 300).Error
}
