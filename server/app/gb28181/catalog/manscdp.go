package catalog

import (
	"strconv"
	"strings"

	"uvplatform.com/uvp-gb28181/app/gb28181/manscdp"
)

// 可选数值用指针区分未报与显式 0。异常扩展值不影响同包其他通道。
func optionalCode(raw string) *int {
	v, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 15)
	if err != nil {
		return nil
	}
	n := int(v)
	return &n
}

// FromMANSCDP 统一全量应答和订阅通知的字段映射，只接收需要的目录属性。
func FromMANSCDP(it manscdp.CatalogItem) CatalogItem {
	info := it.InfoOrEmpty()
	return CatalogItem{
		DeviceID:        it.DeviceID,
		CatalogType:     it.CatalogType,
		Name:            it.Name,
		Manufacturer:    it.Manufacturer,
		Model:           it.Model,
		Owner:           it.Owner,
		CivilCode:       it.CivilCode,
		ParentID:        it.ParentID,
		BusinessGroupID: it.BusinessGroupID,
		Parental:        it.Parental,
		ParentalPresent: it.ParentalPresent,
		PTZType:         it.PTZType,
		Longitude:       it.Longitude,
		Latitude:        it.Latitude,
		StatusOn:        it.IsOnline(),
		statusOmitted:   strings.TrimSpace(it.Status) == "",
		Address:         strings.TrimSpace(it.Address),
		Secrecy:         optionalCode(it.Secrecy),
		RegisterWay:     optionalCode(it.RegisterWay),

		IPAddress:       it.IPAddress,
		Port:            it.Port,
		RoomType:        manscdp.ParseAttrInt(info.RoomType),
		SupplyLightType: manscdp.ParseAttrInt(info.SupplyLightType),
		DirectionType:   manscdp.ParseAttrInt(info.DirectionType),
		Resolution:      info.Resolution,

		PositionType:             manscdp.ParseAttrInt(info.PositionType),
		UseType:                  manscdp.ParseAttrInt(info.UseType),
		PhotoelectricImagingType: info.PhotoelectricImagingType,
		CapturePositionType:      info.CapturePositionType,
		// 码流编号列表：2022 独有。视频参数面板按它渲染码流分段，
		// 空值 = 设备本次未上报，面板据此退化成"按已知回读行数渲染"。
		StreamNumberList: info.StreamNumberList,
		StreamNum:        optionalCode(it.StreamNum),
		DownloadSpeed:    info.DownloadSpeed,
	}
}
