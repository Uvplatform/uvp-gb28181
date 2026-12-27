package controllers

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
	gbdirectory "uvplatform.com/uvp-gb28181/app/gb28181/directory"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
)

// 设备模式下，目录和地图都按所属设备的名称、编码和在线状态匹配。
func filterDirectoryDevices(c *gin.Context, devices *gorm.DB) *gorm.DB {
	if keyword := strings.TrimSpace(c.Query("q")); keyword != "" {
		devices = devices.Where("name LIKE ? OR device_id LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	switch c.Query("status") {
	case "online":
		devices = devices.Where("status = ?", gbmodels.DeviceStatusOnline)
	case "offline":
		devices = devices.Where("status = ?", gbmodels.DeviceStatusOffline)
	}
	return devices
}

func filterDirectoryResources(c *gin.Context, db *gorm.DB, tree []gbdirectory.DirectoryNodeVO) ([]gbdirectory.DirectoryNodeVO, error) {
	keyword := strings.TrimSpace(c.Query("q"))
	status := c.Query("status")
	locatedOnly := c.Query("locatedOnly") == "1"
	if keyword == "" && status == "" && !locatedOnly {
		return tree, nil
	}
	devices := db.WithContext(c.Request.Context()).Model(&gbmodels.GbDevice{}).Scopes(ownerDeptScope(c))
	channels := db.WithContext(c.Request.Context()).Model(&gbmodels.GbChannel{}).Scopes(ownerDeptScope(c))
	if locatedOnly {
		channels = channels.Where(mapLocatedCondition)
	}
	byChannel := c.Query("assetKind") == "channel"
	if byChannel {
		channels = filterDirectoryChannels(c, channels)
	} else {
		devices = filterDirectoryDevices(c, devices)
	}
	// 设备叶子和通道叶子分别求交集，保留它们在原目录里的父子关系。
	if byChannel || locatedOnly {
		devices = devices.Where("device_id IN (?)", channels.Session(&gorm.Session{}).Select("device_id"))
	}
	if !byChannel && (keyword != "" || status != "") {
		matchingDevices := db.WithContext(c.Request.Context()).Model(&gbmodels.GbDevice{}).Scopes(ownerDeptScope(c))
		channels = channels.Where("device_id IN (?)", filterDirectoryDevices(c, matchingDevices).Select("device_id"))
	}
	var deviceIDs []uint
	if err := devices.Pluck("id", &deviceIDs).Error; err != nil {
		return nil, err
	}
	allowedDevices := map[uint]bool{}
	for _, id := range deviceIDs {
		allowedDevices[id] = true
	}
	allowedChannels := map[string]uint{}
	if c.Query("view") == "administrative" && hasReportedAreas(tree) {
		var ids []uint
		if err := channels.Pluck("id", &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			allowedChannels[fmt.Sprintf("administrative:channel:%d", id)] = id
		}
	}
	if c.Query("view") == "business" {
		var nodes []gbmodels.GbCatalogNode
		err := db.WithContext(c.Request.Context()).Model(&gbmodels.GbCatalogNode{}).Scopes(ownerDeptScope(c)).
			Select("id", "channel_id").Where("node_type = ? AND channel_id IN (?)", gbmodels.NodeTypeChannel, channels.Select("id")).Find(&nodes).Error
		if err != nil {
			return nil, err
		}
		for _, node := range nodes {
			if node.ChannelID != nil {
				allowedChannels[fmt.Sprintf("business:catalog:%d", node.ID)] = *node.ChannelID
			}
		}
	}
	return gbdirectory.FilterResources(tree, allowedDevices, allowedChannels), nil
}

func hasReportedAreas(tree []gbdirectory.DirectoryNodeVO) bool {
	for _, n := range tree {
		if n.Meta["reported"] == "true" {
			return true
		}
	}
	return false
}

func filterDirectoryChannels(c *gin.Context, channels *gorm.DB) *gorm.DB {
	keyword, status := strings.TrimSpace(c.Query("q")), c.Query("status")
	if keyword != "" {
		channels = channels.Where("name LIKE ? OR alias LIKE ? OR channel_id LIKE ?", "%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%")
	}
	if status == "online" {
		channels = channels.Where("status = ?", gbmodels.ChannelStatusOnline)
	}
	if status == "offline" {
		channels = channels.Where("status = ?", gbmodels.ChannelStatusOffline)
	}

	return channels
}

func administrativeChannelCounts(c *gin.Context, db *gorm.DB) *gorm.DB {
	q := db.Model(&gbmodels.GbChannel{}).Scopes(ownerDeptScope(c))
	if dropped := gbconfig.ChannelTypeFilter(); len(dropped) > 0 {
		q = q.Where("channel_type NOT IN ?", dropped)
	}
	if c.Query("assetKind") == "channel" {
		q = filterDirectoryChannels(c, q)
	}
	return q
}
