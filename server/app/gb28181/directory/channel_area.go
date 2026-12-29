package directory

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"uvplatform.com/uvp-gb28181/app/gb28181/civilcode"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
)

// ChannelArea 仅用于本地展示。原 civilCode 继续供上报目录关联和级联使用。
type ChannelArea struct {
	ResolvedCivilCode string `json:"resolvedCivilCode"`
	ResolvedCivilName string `json:"resolvedCivilName"`
}

type areaDictionary map[string]*civilcode.SysCivilCode

func (d areaDictionary) Lookup(code string) *civilcode.SysCivilCode { return d[code] }

func channelArea(ch *gbmodels.GbChannel, lookup CivilCodeLookup) ChannelArea {
	raw := strings.TrimSpace(ch.CivilCode)
	reported := lookup.Lookup(raw)
	prefix := idCivilCode(ch.ChannelID)
	derived := lookup.Lookup(prefix)
	// 两个编码都指向同一区划时才纠正跨省市冲突。保留同市区县、跨区域
	// 设备和通道各自的上报值，省级编码也不参与同省跨市判断。
	if derived != nil && (reported == nil ||
		(prefix == idCivilCode(ch.DeviceID) && differentCities(prefix, raw))) {
		return ChannelArea{derived.Code, derived.Name}
	}
	if reported != nil {
		return ChannelArea{reported.Code, reported.Name}
	}
	return ChannelArea{ResolvedCivilName: "未知行政区"}
}

func differentCities(a, b string) bool {
	if len(a) != 6 || len(b) != 6 {
		return false
	}
	if a[:2] != b[:2] {
		return true
	}
	return a[2:4] != "00" && b[2:4] != "00" && a[:4] != b[:4]
}

// ResolveChannelAreas 按一页通道批量读取相关区划和下级目录，避免逐行查询或加载整张字典。
func ResolveChannelAreas(ctx context.Context, db *gorm.DB, channels []gbmodels.GbChannel) (map[uint]ChannelArea, error) {
	result := make(map[uint]ChannelArea, len(channels))
	if len(channels) == 0 {
		return result, nil
	}
	var codes, sources, rawCodes []string
	var departments []uint
	seen := make(map[string]bool)
	for i := range channels {
		ch := &channels[i]
		raw := strings.TrimSpace(ch.CivilCode)
		prefix := idCivilCode(ch.ChannelID)
		for _, code := range []string{raw, prefix} {
			if len(code) == 6 && validDigits(code) && !seen[code] {
				seen[code] = true
				codes = append(codes, code)
			}
		}
		if raw != "" && raw != prefix {
			departments = append(departments, ch.OwnerDeptID)
			sources = append(sources, ch.DeviceID)
			rawCodes = append(rawCodes, raw)
		}
	}
	dict := areaDictionary{}
	if len(codes) != 0 {
		var rows []civilcode.SysCivilCode
		if err := db.WithContext(ctx).Select("code, name").Where("code IN ?", codes).Find(&rows).Error; err != nil {
			return nil, err
		}
		for i := range rows {
			dict[rows[i].Code] = &rows[i]
		}
	}
	type identity struct {
		dept         uint
		device, code string
	}
	reported := map[identity]ChannelArea{}
	if len(sources) != 0 {
		var nodes []gbmodels.GbCatalogNode
		err := db.WithContext(ctx).Select("owner_dept_id, source_device_id, code, name").
			Where("source = ? AND node_type = ? AND owner_dept_id IN ? AND source_device_id IN ? AND code IN ?",
				gbmodels.NodeSourceCatalog, gbmodels.NodeTypeReportedArea, departments, sources, rawCodes).Find(&nodes).Error
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			reported[identity{n.OwnerDeptID, n.SourceDeviceID, n.Code}] = ChannelArea{n.Code, n.Name}
		}
	}
	for i := range channels {
		ch := &channels[i]
		area, ok := reported[identity{ch.OwnerDeptID, ch.DeviceID, strings.TrimSpace(ch.CivilCode)}]
		if !ok {
			area = channelArea(ch, dict)
		}
		result[ch.ID] = area
	}
	return result, nil
}
