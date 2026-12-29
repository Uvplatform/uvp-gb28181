package controllers

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
	dir "uvplatform.com/uvp-gb28181/app/gb28181/directory"
	gb "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
	"uvplatform.com/uvp-gb28181/app/middleware"
	"uvplatform.com/uvp-gb28181/app/models"
	"uvplatform.com/uvp-gb28181/app/utils/authoritytx"
	"uvplatform.com/uvp-gb28181/app/utils/datascope"
)

func resourceRecipient(c *gin.Context, db *gorm.DB) (resource.Recipient, error) {
	return resource.ResolveRecipient(db.WithContext(c.Request.Context()), currentOperatorID(c))
}

func resourceAccess(c *gin.Context, db *gorm.DB) (resource.Access, error) {
	var a resource.Access
	recipient, err := resourceRecipient(c, db)
	if err != nil {
		return a, err
	}
	access, err := datascope.ResolveOwnerDeptAccessByUserID(c.Request.Context(), db, recipient.User)
	if err != nil {
		return a, err
	}
	return resource.Access{User: recipient.User, Home: recipient.Home, All: access.FullAccess, Departments: access.DeptIDs}, nil
}

func (dc *DirectoryController) mutation(c *gin.Context, fn func(*gorm.DB, resource.Access) (any, error)) {
	db := dc.db()
	if db == nil {
		dc.Fail(c, "DB 未就绪", nil, http.StatusServiceUnavailable)
		return
	}
	ctx := c.Request.Context()
	var result any
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritytx.Acquire(ctx, tx); err != nil {
			return err
		}
		a, err := resourceAccess(c, tx)
		if err != nil {
			return err
		}
		result, err = fn(tx, a)
		return err
	})
	if err != nil {
		if errors.Is(err, resource.ErrDenied) || errors.Is(err, datascope.ErrOwnerDeptAccessDenied) {
			dc.Fail(c, resource.ErrDenied.Error(), nil, http.StatusForbidden)
			return
		}
		dc.Fail(c, resourceMessage(err), err, http.StatusBadRequest)
		return
	}
	dc.Success(c, result)
}
func resourceMessage(err error) string {
	// Return business validation messages; avoid disclosing SQL/driver errors.
	for _, ch := range err.Error() {
		if ch >= 0x4e00 && ch <= 0x9fff {
			return err.Error()
		}
		break
	}
	return "处理资源目录失败，请刷新后重试"
}

func (dc *DirectoryController) ChangeResources(c *gin.Context) {
	var in resource.Change
	if err := c.ShouldBindJSON(&in); err != nil {
		dc.Fail(c, "目录参数错误", err, http.StatusBadRequest)
		return
	}
	dc.mutation(c, func(tx *gorm.DB, a resource.Access) (any, error) {
		out, err := resource.ChangeTree(tx, a, in)
		if err == nil {
			middleware.MarkSensitiveOperation(c, map[string]any{"module": "资源目录", "action": in.Action, "kind": in.Kind, "nodeId": out.ID, "targetKind": in.TargetKind, "targets": in.Targets, "added": out.Added, "assigned": out.Assigned})
		}
		return out, err
	})
}

// Query the same projected keys from device list, map and playback. A device
// leaf carries its direct folder because one NVR can span multiple folders.
func localResourceScope(c *gin.Context, db *gorm.DB, kind, key string) (*directoryDeviceScope, error) {
	db = db.WithContext(c.Request.Context())
	r, err := resourceRecipient(c, db)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(key, ":")
	if len(parts) < 3 || parts[0] != kind {
		return nil, dir.ErrDirectoryFilterInvalid
	}
	id, err := strconv.ParseUint(parts[2], 10, 64)
	if err != nil {
		return nil, dir.ErrDirectoryFilterInvalid
	}
	if id != 0 {
		var n resource.Node
		row := r.Nodes(db, kind, resourceReadAction(c)).Where("id=?", id).Limit(1).Find(&n)
		if row.Error != nil {
			return nil, row.Error
		}
		if row.RowsAffected != 1 {
			return nil, dir.ErrDirectoryFilterInvalid
		}
	}
	scope := &directoryDeviceScope{}
	switch {
	case len(parts) == 3 && id == 0 && (parts[1] == "assigned" || parts[1] == "unassigned"):
		// The assignment picker shows a device's own folders, even when only
		// some of its channels have been placed. Channels include inheritance.
		nodes := r.Nodes(db, kind, resourceReadAction(c)).Select("id")
		scope.DeviceQuery = db.Model(&resource.Member{}).Where("target_kind = ? AND node_id IN (?)", "device", nodes).Select("target_id")
		scope.ChannelQuery = resource.EffectiveChannels(db).Where("rm.node_id IN (?)", nodes).Select("rc.id")
		if parts[1] == "unassigned" {
			scope.DeviceQuery = db.Model(&gb.GbDevice{}).Where("id NOT IN (?)", scope.DeviceQuery).Select("id")
			scope.ChannelQuery = db.Model(&gb.GbChannel{}).Where("id NOT IN (?)", scope.ChannelQuery).Select("id")
		}
	case len(parts) == 3 && parts[1] == "node" && id > 0:
		scope.DeviceQuery = resource.SubtreeDevices(db, uint(id)).Select("rd.id")
		scope.ChannelQuery = resource.SubtreeChannels(db, uint(id)).Select("rc.id")
	case len(parts) == 3 && parts[1] == "direct":
		if id != 0 {
			scope.ChannelQuery = resource.EffectiveChannels(db).Where("rm.node_id=?", id).Select("rc.id")
		} else {
			assigned := resource.EffectiveChannels(db).Where("rm.node_id IN (?)", r.Nodes(db, kind, resourceReadAction(c)).Select("id")).Select("rc.id")
			scope.ChannelQuery = db.Model(&gb.GbChannel{}).Where("id NOT IN (?)", assigned).Select("id")
		}
		scope.DeviceQuery = db.Model(&gb.GbDevice{}).Where("device_id IN (?)", db.Model(&gb.GbChannel{}).Where("id IN (?)", scope.ChannelQuery).Select("device_id")).Select("id")
	case len(parts) == 4 && parts[1] == "device":
		device, err := strconv.ParseUint(parts[3], 10, 64)
		if err != nil || device == 0 {
			return nil, dir.ErrDirectoryFilterInvalid
		}
		if id != 0 {
			scope.DeviceQuery = resource.SubtreeDevices(db, uint(id)).Where("rm.node_id=? AND rd.id=?", id, device).Select("rd.id")
			scope.ChannelQuery = resource.EffectiveChannels(db).Where("rm.node_id=? AND rd.id=?", id, device).Select("rc.id")
		} else {
			// Loose devices remain accessible without a synthetic 'unassigned' folder.
			scope.DeviceQuery = db.Model(&gb.GbDevice{}).Where("id=?", device).Select("id")
			assigned := resource.EffectiveChannels(db).Where("rm.node_id IN (?) AND rd.id=?", r.Nodes(db, kind, resourceReadAction(c)).Select("id"), device).Select("rc.id")
			scope.ChannelQuery = db.Model(&gb.GbChannel{}).Where("device_id IN (?) AND id NOT IN (?)", db.Model(&gb.GbDevice{}).Where("id=?", device).Select("device_id"), assigned).Select("id")
		}
	default:
		return nil, dir.ErrDirectoryFilterInvalid
	}
	return scope, nil
}

type resourceDevice struct {
	ID                                uint
	DeviceID, Name, Alias, DeviceType string
	Status                            int
	OwnerDeptID                       uint
}
type resourceChannel struct {
	ID       uint
	DeviceID string
	Status   int
}
type resourceCount struct{ total, online int }
type resourcePlacement struct{ node, device uint }
type resourceFolder struct {
	resource.Node
	Devices  int  `json:"devices"`
	Channels int  `json:"channels"`
	ReadOnly bool `json:"readOnly"`
}
type resourceSnapshot struct {
	DeviceKeys map[string]uint `json:"deviceKeys,omitempty"`
	// Only channels with an explicit placement need a reverse device lookup.
	// Suppressed lists visible device links that a private override masks,
	// without disclosing the name or identifier of the private destination.
	ChannelDevices map[uint]uint   `json:"channelDevices,omitempty"`
	Suppressed     map[uint][]uint `json:"suppressed,omitempty"`
	ServerID       string          `json:"serverId,omitempty"`
	focusKey       string
	access         resource.Access
	Nodes          []resourceFolder  `json:"nodes"`
	Links          []resource.Member `json:"links"`
	Home           uint              `json:"home"`
	placements     map[resourcePlacement]resourceCount
	devices        map[uint]resourceDevice
	online         map[uint]int
}

// A snapshot contains compact identities, never device configuration. Count
// each device and channel at most once per ancestor, even across sibling groups.
func loadResourceSnapshot(c *gin.Context, db *gorm.DB, r resource.Recipient, kind string) (*resourceSnapshot, error) {
	db = db.WithContext(c.Request.Context())
	var nodes []resource.Node
	if err := r.Nodes(db, kind, resourceReadAction(c)).Order("node_code,name,id").Find(&nodes).Error; err != nil {
		return nil, err
	}
	dq := db.Model(&gb.GbDevice{}).Scopes(resourceDeviceScope(c, resourceReadAction(c)))
	cq := db.Model(&gb.GbChannel{}).Where("deleted_at IS NULL").Scopes(resourceChannelScope(c, resourceReadAction(c)))
	if dropped := gbconfig.ChannelTypeFilter(); len(dropped) > 0 {
		cq = cq.Where("channel_type NOT IN ?", dropped)
	}
	byChannel := c.Query("assetKind") == "channel"
	located := c.Query("locatedOnly") == "1"
	if kind != "" {
		if byChannel {
			cq = filterDirectoryChannels(c, cq)
		} else {
			dq = filterDirectoryDevices(c, dq)
		}
		if located {
			cq = cq.Where(mapLocatedCondition)
		}
	}
	var devices []resourceDevice
	var channels []resourceChannel
	if err := dq.Select("id,device_id,name,alias,device_type,status,owner_dept_id").Order("id").Find(&devices).Error; err != nil {
		return nil, err
	}
	if err := cq.Select("id,device_id,status").Find(&channels).Error; err != nil {
		return nil, err
	}
	snapshot := &resourceSnapshot{Home: r.Home, Nodes: []resourceFolder{}, Links: []resource.Member{}, placements: map[resourcePlacement]resourceCount{}, devices: map[uint]resourceDevice{}, online: map[uint]int{}}
	departments, filtered := datascope.GetOwnerDeptIDsWithDB(c, db)
	snapshot.access = resource.Access{All: !filtered, Departments: departments}
	byCode := map[string]uint{}
	for _, d := range devices {
		snapshot.devices[d.ID] = d
		byCode[d.DeviceID] = d.ID
	}
	if kind == "" {
		snapshot.DeviceKeys = byCode
		snapshot.ChannelDevices = make(map[uint]uint)
		snapshot.Suppressed = make(map[uint][]uint)
		if db.Migrator().HasTable("gb_sip_config") {
			if err := db.Table("gb_sip_config").Where("id = ?", 1).Limit(1).Pluck("server_id", &snapshot.ServerID).Error; err != nil {
				return nil, err
			}
		}
	}
	chanByID := map[uint]resourceChannel{}
	for _, ch := range channels {
		if byCode[ch.DeviceID] != 0 {
			chanByID[ch.ID] = ch
		}
	}
	folders := map[uint]resource.Node{}
	var foreign bool
	for _, n := range nodes {
		folders[n.ID] = n
		foreign = foreign || n.OwnerDeptID != r.Home
	}
	// Only load visible branches of someone else's directory. A direct channel
	// override outside that branch still suppresses device inheritance.
	var members []resource.Member
	if len(nodes) > 0 {
		if err := db.Where("node_id IN (?)", r.Nodes(db, kind, resourceReadAction(c)).Select("id")).Find(&members).Error; err != nil {
			return nil, err
		}
	}
	assigned := map[uint][]uint{}
	direct := map[uint][]uint{}
	type dim struct {
		home, channel uint
		kind          string
	}
	overridden := map[dim]bool{}
	if foreign {
		var overrides []resource.Member
		homes := r.Nodes(db, kind, resourceReadAction(c)).Select("owner_dept_id").Where("owner_dept_id<>?", r.Home)
		if err := db.Select("owner_dept_id,target_id,dimension").Where("owner_dept_id IN (?) AND target_kind='channel' AND dimension IN ('area','civil')", homes).Find(&overrides).Error; err != nil {
			return nil, err
		}
		for _, m := range overrides {
			if _, visible := chanByID[m.TargetID]; visible {
				overridden[dim{m.OwnerDeptID, m.TargetID, m.Dimension}] = true
			}
		}
	}
	for _, m := range members {
		if _, ok := folders[m.NodeID]; !ok {
			continue
		}
		if m.TargetKind == resource.Device {
			if _, ok := snapshot.devices[m.TargetID]; !ok {
				continue
			}
			assigned[m.TargetID] = append(assigned[m.TargetID], m.NodeID)
		} else {
			if _, ok := chanByID[m.TargetID]; !ok {
				continue
			}
			direct[m.TargetID] = append(direct[m.TargetID], m.NodeID)
			overridden[dim{m.OwnerDeptID, m.TargetID, m.Dimension}] = true
			if kind == "" {
				snapshot.ChannelDevices[m.TargetID] = byCode[chanByID[m.TargetID].DeviceID]
			}
		}
		if kind == "" {
			snapshot.Links = append(snapshot.Links, m)
		}
	}
	counts := map[uint]int{}
	seenDevices := map[resourcePlacement]bool{}
	seenChannels := map[resourcePlacement]bool{}
	focus, _ := strconv.ParseUint(c.Query("channelParentId"), 10, 64)
	add := func(id, did uint, ch resourceChannel) {
		if focus > 0 && ch.ID == uint(focus) && snapshot.focusKey == "" {
			snapshot.focusKey = fmt.Sprintf("%s:device:%d:%d", kind, id, did)
		}
		key := resourcePlacement{id, did}
		count := snapshot.placements[key]
		if ch.ID != 0 {
			count.total++
			count.online += ch.Status
		}
		snapshot.placements[key] = count
		for f, depth := id, 0; f != 0 && depth < 16; f, depth = folders[f].ParentID, depth+1 {
			pair := resourcePlacement{f, did}
			if !seenDevices[pair] {
				seenDevices[pair] = true
				counts[f]++
				snapshot.online[f] += snapshot.devices[did].Status
			}
			if ch.ID != 0 {
				seenChannels[resourcePlacement{f, ch.ID}] = true
			}
		}
	}
	hasChannel := map[uint]bool{}
	for _, ch := range chanByID {
		did := byCode[ch.DeviceID]
		hasChannel[did] = true
		ids := direct[ch.ID]
		for _, id := range assigned[did] {
			n := folders[id]
			if n.Kind != resource.Group && overridden[dim{n.OwnerDeptID, ch.ID, n.Kind}] {
				if kind == "" && n.OwnerDeptID != r.Home {
					snapshot.Suppressed[ch.ID] = append(snapshot.Suppressed[ch.ID], id)
				}
				continue
			}
			found := false
			for _, other := range ids {
				if other == id {
					found = true
					break
				}
			}
			if !found {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 && kind != "" {
			add(0, did, ch)
		}
		for _, id := range ids {
			add(id, did, ch)
		}
	}
	if !located && !(byChannel && (c.Query("q") != "" || c.Query("status") != "")) {
		for _, d := range devices {
			if !hasChannel[d.ID] && len(assigned[d.ID]) == 0 && kind != "" {
				add(0, d.ID, resourceChannel{})
			}
			for _, id := range assigned[d.ID] {
				add(id, d.ID, resourceChannel{})
			}
		}
	}
	channelCounts := map[uint]int{}
	for key := range seenChannels {
		channelCounts[key.node]++
	}
	for _, n := range nodes {
		if folders[n.ParentID].ID == 0 {
			n.ParentID = 0
		}
		snapshot.Nodes = append(snapshot.Nodes, resourceFolder{n, counts[n.ID], channelCounts[n.ID], n.OwnerDeptID != r.Home})
	}
	return snapshot, nil
}

func (s *resourceSnapshot) tree(kind string, filter bool) []dir.DirectoryNodeVO {
	children := map[uint][]resourceFolder{}
	leaves := map[uint][]uint{}
	for _, node := range s.Nodes {
		if filter && node.Devices == 0 {
			continue
		}
		children[node.ParentID] = append(children[node.ParentID], node)
	}
	for key := range s.placements {
		leaves[key.node] = append(leaves[key.node], key.device)
	}
	var walk func(uint, int) []dir.DirectoryNodeVO
	walk = func(id uint, depth int) []dir.DirectoryNodeVO {
		out := []dir.DirectoryNodeVO{}
		for _, n := range children[id] {
			out = append(out, dir.DirectoryNodeVO{Key: fmt.Sprintf("%s:node:%d", kind, n.ID), Name: n.Name, Code: n.Code, Type: kind, ReadOnly: n.ReadOnly, Depth: depth, Count: n.Devices, OnlineCount: s.online[n.ID], Children: walk(n.ID, depth+1)})
		}
		ids := leaves[id]
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, did := range ids {
			d := s.devices[did]
			count := s.placements[resourcePlacement{id, did}]
			name := displayName(d.Alias, d.Name)
			if name == "" {
				name = d.DeviceID
			}
			out = append(out, dir.DirectoryNodeVO{Key: fmt.Sprintf("%s:device:%d:%d", kind, id, did), Name: name, Type: "device", Code: d.DeviceID, ReadOnly: true, Depth: depth, Count: count.total, OnlineCount: count.online,
				Device: &dir.DirectoryDeviceVO{ID: d.ID, SharedOnly: !s.access.Owns(d.OwnerDeptID), DeviceID: d.DeviceID, Name: d.Name, Alias: d.Alias, DeviceType: d.DeviceType, Online: d.Status == 1}})
		}
		return out
	}
	return walk(0, 0)
}

func (dc *DirectoryController) Resources(c *gin.Context) {
	db := dc.db()
	if db == nil {
		dc.Fail(c, "DB 未就绪", nil, http.StatusServiceUnavailable)
		return
	}
	dc.localTree(c, db, "")
}
func (dc *DirectoryController) localTree(c *gin.Context, db *gorm.DB, kind string) {
	r, err := resourceRecipient(c, db.WithContext(c.Request.Context()))
	if err != nil {
		dc.Fail(c, "无法读取当前用户的目录", err, http.StatusForbidden)
		return
	}
	s, err := loadResourceSnapshot(c, db, r, kind)
	if err != nil {
		dc.Fail(c, "读取资源目录失败", err, http.StatusInternalServerError)
		return
	}
	if kind == "" {
		dc.Success(c, s)
		return
	}
	if c.Query("channelParentId") != "" {
		dc.Success(c, gin.H{"key": s.focusKey})
		return
	}
	tree := s.tree(kind, c.Query("q") != "" || c.Query("status") != "" || c.Query("locatedOnly") == "1")
	dir.SortOnlineDevicesFirst(tree)
	if c.Query("sync") == "1" {
		scope := fmt.Sprintf("local:%d:%d:%s:%s:%s:%s:%s:%s", r.User, r.Home, kind, resourceReadAction(c), c.Query("assetKind"), c.Query("status"), c.Query("locatedOnly"), c.Query("q"))
		dc.Success(c, dc.syncCache.Sync(scope, c.Query("since"), tree))
		return
	}
	dc.Success(c, gin.H{"list": tree})
}

// Keep operational details (network endpoint, configuration, credentials,
// epoch) out of the device card for recipients of a partial channel grant.
func resourceDeviceSummary(d gb.GbDevice) gb.GbDevice {
	return gb.GbDevice{BaseModel: models.BaseModel{ID: d.ID}, DeviceID: d.DeviceID, Name: d.Name, Alias: d.Alias, DeviceType: d.DeviceType, Status: d.Status}
}
func ownedResources(c *gin.Context, db *gorm.DB, codes []string) (map[string]bool, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	_, scoped := datascope.GetOwnerDeptIDsWithDB(c, db)
	if !scoped {
		return nil, nil
	}
	var owned []string
	if err := db.WithContext(c.Request.Context()).Model(&gb.GbDevice{}).Scopes(ownerDeptScope(c)).Where("device_id IN ?", codes).Pluck("device_id", &owned).Error; err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, code := range owned {
		out[code] = true
	}
	return out, nil
}

// Media trees request a narrower subset of the regular directory. Commands
// independently check the relevant permission, regardless of this parameter.
func resourceReadAction(c *gin.Context) resource.Action {
	switch resource.Action(c.Query("mediaUse")) {
	case resource.Live:
		return resource.Live
	case resource.Record:
		return resource.Record
	default:
		return resource.Browse
	}
}

// Page-bounded queries, never one lookup per row. These flags only guide
// display. Each action still checks effective rights against current DB state.
func sharedChannelRights(c *gin.Context, db *gorm.DB, rows []channelListRow) error {
	var ids []uint
	for i := range rows {
		if rows[i].SharedOnly {
			ids = append(ids, rows[i].ID)
			rows[i].Rights = &resource.Rights{}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	for _, action := range []resource.Action{resource.Live, resource.Record, resource.PTZ} {
		var allowed []uint
		if err := db.WithContext(c.Request.Context()).Model(&gb.GbChannel{}).Scopes(resourceChannelScope(c, action)).Where("id IN ?", ids).Pluck("id", &allowed).Error; err != nil {
			return err
		}
		known := map[uint]bool{}
		for _, id := range allowed {
			known[id] = true
		}
		for i := range rows {
			r := &rows[i]
			if !r.SharedOnly || !known[r.ID] {
				continue
			}
			switch action {
			case resource.Live:
				r.Rights.Live = true
			case resource.Record:
				r.Rights.Record = true
			case resource.PTZ:
				r.Rights.PTZ = true
			}
		}
	}
	return nil
}
