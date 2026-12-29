package directory

import (
	"context"
	"strings"

	"gorm.io/gorm"

	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
)

type PlacementSource string

const (
	PlacementCatalog  PlacementSource = "catalog"
	PlacementLegacy   PlacementSource = "legacy"
	PlacementDeviceID PlacementSource = "device_id"
	PlacementUnknown  PlacementSource = "unknown"
)

type NationalPlacementVO struct {
	DeviceID     uint            `json:"deviceId"`
	Key          string          `json:"key"`
	RawCode      string          `json:"rawCode"`
	ResolvedCode string          `json:"resolvedCode"`
	Name         string          `json:"name"`
	Source       PlacementSource `json:"source"`
	Reason       UnknownReason   `json:"reason,omitempty"`
}

func ResolveNationalPlacements(ctx context.Context, db *gorm.DB, ownerDeptID uint, lookup CivilCodeLookup) (map[uint]NationalPlacementVO, error) {
	var devices []gbmodels.GbDevice
	if err := db.WithContext(ctx).Where("owner_dept_id = ?", ownerDeptID).Order("id").Find(&devices).Error; err != nil {
		return nil, err
	}
	var nodes []gbmodels.GbCatalogNode
	if err := db.WithContext(ctx).Where("owner_dept_id = ?", ownerDeptID).Order("id").Find(&nodes).Error; err != nil {
		return nil, err
	}

	byID := make(map[uint]gbmodels.GbCatalogNode, len(nodes))
	deviceNodes := make(map[uint][]gbmodels.GbCatalogNode)
	deviceByCode := make(map[string]uint, len(devices))
	for _, device := range devices {
		deviceByCode[device.DeviceID] = device.ID
	}
	for _, node := range nodes {
		byID[node.ID] = node
		if node.DeviceID != nil {
			deviceNodes[*node.DeviceID] = append(deviceNodes[*node.DeviceID], node)
		} else if node.NodeType == gbmodels.NodeTypeDevice {
			if deviceID, ok := deviceByCode[node.Code]; ok {
				deviceNodes[deviceID] = append(deviceNodes[deviceID], node)
			}
		}
	}
	placements := make(map[uint]NationalPlacementVO, len(devices))
	for _, device := range devices {
		placement := NationalPlacementVO{DeviceID: device.ID, Key: "national:unknown", Source: PlacementUnknown}
		// 节点按 id 读取，同一优先级保留最早的有效记录。
		best := priorityUnknown
		consider := func(code string, source PlacementSource, priority placementPriority) {
			if priority <= best || code == "" {
				return
			}
			projected := ProjectCivilCode(code, "", lookup)
			if projected.Reason != "" {
				if best == priorityUnknown {
					placement.Reason = projected.Reason
				}
				return
			}
			best = priority
			placement.Key = projected.Key
			placement.ResolvedCode = projected.Code
			placement.Name = projected.Name
			placement.Source = source
			placement.Reason = ""
		}
		for _, node := range deviceNodes[device.ID] {
			code, source := nearestCivilCode(node, byID)
			if code == "" {
				continue
			}
			priority := deviceAreaPriority(node, byID)
			if best == priorityUnknown || priority > best {
				placement.RawCode = code
			}
			consider(code, source, priority)
		}
		if code := idCivilCode(device.DeviceID); code != "" {
			consider(code, PlacementDeviceID, priorityDeviceID)
			if best == priorityUnknown && placement.RawCode == "" {
				placement.RawCode = code
			}
		} else if best == priorityUnknown && placement.Reason == "" {
			placement.Reason = UnknownInvalidCode
		}
		placements[device.ID] = placement
	}
	return placements, nil
}

type placementPriority int

const (
	priorityUnknown placementPriority = iota
	priorityInherited
	priorityDeviceID
	priorityReported
	priorityManual
)

// resolveBusinessParent 按通道 ParentID 补建的占位设备没有 device_id，
// 所在区划来自先到的子通道。只有 upsertDevice 收到设备项后才会绑定设备主键。
func deviceAreaPriority(node gbmodels.GbCatalogNode, nodes map[uint]gbmodels.GbCatalogNode) placementPriority {
	if node.Source == gbmodels.NodeSourceManual {
		return priorityManual
	}
	if strings.TrimSpace(node.CivilCode) != "" {
		return priorityReported
	}
	// 旧数据的设备项只在直属行政区节点保存区划。
	if node.DeviceID != nil && node.ParentID != nil && nodes[*node.ParentID].NodeType == gbmodels.NodeTypeCivilCode {
		return priorityReported
	}
	return priorityInherited
}

func nearestCivilCode(start gbmodels.GbCatalogNode, byID map[uint]gbmodels.GbCatalogNode) (string, PlacementSource) {
	seen := map[uint]struct{}{}
	node := start
	for {
		if _, exists := seen[node.ID]; exists {
			return "", PlacementUnknown
		}
		seen[node.ID] = struct{}{}
		if strings.TrimSpace(node.CivilCode) != "" {
			source := PlacementCatalog
			if strings.TrimSpace(string(node.Source)) == "" {
				source = PlacementLegacy
			}
			return strings.TrimSpace(node.CivilCode), source
		}
		if node.ParentID == nil {
			return "", PlacementUnknown
		}
		parent, ok := byID[*node.ParentID]
		if !ok {
			return "", PlacementUnknown
		}
		node = parent
	}
}
