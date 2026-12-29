// Package resource manages local directories. Reported Catalog nodes and the
// organization tree remain owned by their respective services.
package resource

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

const (
	Area       = "area"
	Civil      = "civil"
	Group      = "group"
	Device     = "device"
	Channel    = "channel"
	Folder     = "node"
	Department = "department"
)

func Local(kind string) bool { return kind == Area || kind == Civil || kind == Group }

// IDs must round-trip through the JavaScript number type. Generating them in
// the application also lets a single batch reference parents within that batch.
func newID() (uint, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	return uint(binary.BigEndian.Uint64(b[:])&((1<<52)-1)) + 1, nil
}

type Node struct {
	ID          uint      `gorm:"primaryKey;autoIncrement:false" json:"id"`
	OwnerDeptID uint      `json:"ownerDeptId"`
	ParentID    uint      `json:"parentId"`
	Kind        string    `gorm:"column:tree_kind" json:"kind"`
	Code        string    `gorm:"column:node_code" json:"code"`
	Name        string    `json:"name"`
	CreatedBy   uint      `json:"-"`
	CreatedAt   time.Time `json:"-"`
	UpdatedAt   time.Time `json:"-"`
}

func (Node) TableName() string { return "gb_resource_node" }

// Path includes the node itself. A subtree filter is an indexed join, even
// when a province contains thousands of streets.
type Path struct {
	NodeID     uint `gorm:"primaryKey;autoIncrement:false"`
	AncestorID uint `gorm:"primaryKey;autoIncrement:false"`
}

func (Path) TableName() string { return "gb_resource_path" }

type Member struct {
	NodeID      uint      `json:"nodeId"`
	OwnerDeptID uint      `json:"-"`
	Dimension   string    `json:"-"`
	TargetKind  string    `json:"targetKind"`
	TargetID    uint      `json:"targetId"`
	CreatedBy   uint      `json:"-"`
	CreatedAt   time.Time `json:"-"`
}

func (Member) TableName() string { return "gb_resource_member" }
func (n Node) dimension() string {
	if n.Kind == Group {
		return fmt.Sprintf("group:%d", n.ID)
	}
	return n.Kind
}

type Rights struct {
	Live   bool `gorm:"column:allow_live" json:"live"`
	Record bool `gorm:"column:allow_record" json:"record"`
	PTZ    bool `gorm:"column:allow_ptz" json:"ptz"`
}
type Grant struct {
	ID          uint   `gorm:"primaryKey;autoIncrement:false" json:"id"`
	OwnerDeptID uint   `json:"-"` // department that maintains the grant
	SourceKind  string `json:"sourceKind"`
	SourceID    uint   `json:"sourceId"`
	TargetType  string `json:"targetType"`
	TargetID    uint   `json:"targetId"`
	Rights      `gorm:"embedded"`
	CreatedBy   uint      `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (Grant) TableName() string { return "gb_resource_grant" }

// Access is resolved from the authenticated user, never from request fields.
// Home isolates local taxonomies. Owner scope limits what may be assigned or
// shared; a received grant never confers the right to re-share a resource.
type Access struct {
	User, Home  uint
	All         bool
	Departments []uint
}

func (a Access) Owner(db *gorm.DB, column string) *gorm.DB {
	if a.All {
		return db
	}
	if len(a.Departments) == 0 {
		return db.Where("1=0")
	}
	return db.Where(column+" IN ?", a.Departments)
}
func (a Access) Owns(id uint) bool {
	if a.All {
		return true
	}
	for _, d := range a.Departments {
		if id == d {
			return true
		}
	}
	return false
}

var ErrDenied = errors.New("没有权限或资源已发生变化，请刷新后重试")

// Purge removes fixed grants and memberships in the same transaction as a
// transfer or deletion. Dynamic directory grants stay with the directory.
func Purge(tx *gorm.DB, deviceID uint, code string, channelID uint) error {
	if !tx.Migrator().HasTable(&Member{}) {
		return nil
	}
	for _, p := range []struct{ table, prefix string }{{"gb_resource_member", "target"}, {"gb_resource_grant", "source"}} {
		q := tx.Table(p.table)
		if channelID != 0 {
			q = q.Where(p.prefix+"_kind = ? AND "+p.prefix+"_id = ?", Channel, channelID)
		} else {
			q = q.Where("("+p.prefix+"_kind = ? AND "+p.prefix+"_id = ?) OR ("+p.prefix+"_kind = ? AND "+p.prefix+"_id IN (SELECT id FROM gb_channel WHERE device_id = ?))", Device, deviceID, Channel, code)
		}
		if err := q.Delete(&Member{}).Error; err != nil {
			return err
		}
	}
	return nil
}
