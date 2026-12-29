package controllers_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/text/encoding/simplifiedchinese"
	"gorm.io/gorm"
	"uvplatform.com/uvp-gb28181/app/gb28181/catalog"
	"uvplatform.com/uvp-gb28181/app/gb28181/catalogprogress"
	"uvplatform.com/uvp-gb28181/app/gb28181/civilcode"
	gbcontrollers "uvplatform.com/uvp-gb28181/app/gb28181/controllers"
	"uvplatform.com/uvp-gb28181/app/gb28181/directory"
	"uvplatform.com/uvp-gb28181/app/gb28181/handler"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/subscribe"
)

type reportedCivilLookup struct{}

func (reportedCivilLookup) Lookup(code string) any {
	if code == "510184" || code == "340200" || code == "350200" {
		return code
	}
	return nil
}

// 保留样本的目录关系，中文名称使用示例。第一个村的前缀和通道不同，四路的物理父级均为平台。
func TestReportedAreaCatalogToChannelList(t *testing.T) {
	r, db := newDeviceMgmtRouter(t)
	r.GET("/tree", gbcontrollers.NewDirectoryController(func() *gorm.DB { return db }).Tree)
	require.NoError(t, db.AutoMigrate(&civilcode.SysCivilCode{}))
	require.NoError(t, db.Create(&[]civilcode.SysCivilCode{{Code: "510000", Name: "四川省", Level: 1}, {Code: "510100", Name: "成都市", ParentCode: "510000", Level: 2}, {Code: "510184", Name: "崇州市", ParentCode: "510100", Level: 3}}).Error)
	const platform = "51018400002000210000"
	require.NoError(t, db.Create(&gbmodels.GbDevice{DeviceID: platform, Name: "平台甲", OwnerDeptID: 1}).Error)
	previous := catalogprogress.Default
	catalogprogress.Default = catalogprogress.NewTracker(time.Minute, time.Minute)
	catalog.SetCivilCodeLookup(reportedCivilLookup{})
	t.Cleanup(func() { catalog.SetCivilCodeLookup(nil) })
	handler.SetCatalogPipeline(catalog.New(db))
	t.Cleanup(func() { handler.SetCatalogPipeline(nil); catalogprogress.Default = previous })
	const street = "5101840098003000"
	areas := [][3]string{
		{"51", platform, "四川"}, {"5101", "51", "成都"}, {"510184", "5101", "崇州"}, {street, "510184", "三江街道"},
		{"51018009840032013901", street, "甲村"}, {"51018400980030053201", street, "胜利社区"}, {"51018400980032023301", street, "乙村"},
		{"-2", "51", "其他"}, {"51018400002160000009", "510184", "备用甲"}, {"51018400002160000008", "510184", "备用乙"}, {"51018400002160000007", "510184", "备用丙"},
	}
	channels := []string{"51018400980032013902", "51018400980030053202", "51018400980030053203", "51018400980032023302"}
	var items []string
	for _, a := range areas {
		items = append(items, fmt.Sprintf(`<Item><DeviceID>%s</DeviceID><Name>%s</Name><ParentID>%s</ParentID><CatalogType>0</CatalogType><CivilCode>%s</CivilCode></Item>`, a[0], a[2], a[1], a[1]))
	}
	for i, idx := range []int{4, 5, 5, 6} {
		items = append(items, fmt.Sprintf(`<Item><DeviceID>%s</DeviceID><Name>摄像机%d</Name><Status>ON</Status><Parental>0</Parental><CatalogType>1</CatalogType><CivilCode>%s</CivilCode><ParentID>%s</ParentID></Item>`, channels[i], i, areas[idx][0], platform))
	}
	send := func(sn int, rows []string) {
		xml := fmt.Sprintf(`<?xml version="1.0" encoding="GB2312"?><Response><CmdType>Catalog</CmdType><SN>%d</SN><DeviceID>%s</DeviceID><SumNum>%d</SumNum><DeviceList Num="%d">%s</DeviceList></Response>`, sn, platform, len(rows), len(rows), strings.Join(rows, ""))
		body, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(xml))
		require.NoError(t, err)
		catalogprogress.Default.BeginQuery(platform, sn, "")
		handler.HandleCatalogResponse(t.Context(), body, platform, "test", "1")
	}
	query := func(path string, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), out))
	}
	list := func(key string) []string {
		var res struct {
			Data struct {
				List []struct{ ChannelID, DeviceName string }
			}
		}
		query("/api/gb28181/device-mgmt/channels?directoryView=administrative&directoryKey="+key, &res)
		var ids []string
		for _, ch := range res.Data.List {
			require.Equal(t, "平台甲", ch.DeviceName)
			ids = append(ids, ch.ChannelID)
		}
		return ids
	}
	// 模拟旧版忽略 CatalogType 后已经入库的目录，再让新版本完整同步。
	legacy := make([]string, len(items))
	strip := strings.NewReplacer("<CatalogType>0</CatalogType>", "", "<CatalogType>1</CatalogType>", "")
	for i, item := range items {
		legacy[i] = strip.Replace(item)
	}
	send(1, legacy)
	for sn := 2; sn <= 4; sn++ {
		send(sn, items)
	}
	var active int64
	require.NoError(t, db.Model(&gbmodels.GbChannel{}).Count(&active).Error)
	require.EqualValues(t, 4, active)
	var res struct {
		Data struct{ List []directory.DirectoryNodeVO }
	}
	query("/tree?view=administrative", &res)
	nodes := map[string]directory.DirectoryNodeVO{}
	var walk func([]directory.DirectoryNodeVO)
	walk = func(tree []directory.DirectoryNodeVO) {
		for _, n := range tree {
			require.Nil(t, n.Device)
			require.NotContains(t, nodes, n.Code)
			nodes[n.Code] = n
			walk(n.Children)
		}
	}
	walk(res.Data.List)
	// 地图点位按通道主键反查挂载区划，再仅展开该节点直属的通道。
	var target gbmodels.GbChannel
	require.NoError(t, db.Where("channel_id = ?", channels[1]).First(&target).Error)
	var parent struct{ Data struct{ Key string } }
	query(fmt.Sprintf("/tree?view=administrative&channelParentId=%d", target.ID), &parent)
	community := nodes[areas[5][0]]
	require.Equal(t, community.Key, parent.Data.Key)
	var branch struct {
		Data struct {
			List  []struct{ ID uint }
			Total int
		}
	}
	query("/api/gb28181/device-mgmt/map/channel-tree?branch=1&directoryView=administrative&directoryKey="+community.Meta["directKey"], &branch)
	require.Equal(t, 2, branch.Data.Total)
	require.Len(t, branch.Data.List, 2)
	require.Equal(t, target.ID, branch.Data.List[0].ID)
	require.Len(t, nodes, 11)
	for _, a := range areas[1:] {
		parent := a[1]
		if len(parent) < 6 {
			parent += strings.Repeat("0", 6-len(parent))
		}
		code := a[0]
		if code == "5101" {
			code = "510100"
		}
		require.Contains(t, nodes[parent].Children, nodes[code], "目录 %s 的直属父级应为 %s", code, parent)
	}
	var normalized int64
	require.NoError(t, db.Model(&gbmodels.GbCatalogNode{}).Where("node_type = ? AND civil_code = ?", gbmodels.NodeTypeChannel, "510184").Count(&normalized).Error)
	require.EqualValues(t, 4, normalized, "通道目录项保留级联使用的标准区划码")
	require.Equal(t, 4, nodes[street].Count)
	require.Equal(t, "三江街道", nodes[street].Name)
	require.Empty(t, nodes[street].Meta["directKey"])
	require.ElementsMatch(t, channels, list(nodes[street].Key))
	require.Empty(t, list(nodes["-2"].Key))
	for i, want := range [][]string{channels[:1], channels[1:3], channels[3:]} {
		n := nodes[areas[i+4][0]]
		require.Equal(t, len(want), n.Count)
		require.ElementsMatch(t, want, list(n.Key))
		require.ElementsMatch(t, want, list(n.Meta["directKey"]))
	}
	send(5, items[:13])
	require.ElementsMatch(t, channels[:2], list(nodes[street].Key))
	require.Empty(t, list(nodes[areas[6][0]].Meta["directKey"]))
	send(6, nil)
	require.Empty(t, list(nodes[street].Key))
}

func TestReportedAreaHiddenSource(t *testing.T) {
	r, db := newDeviceMgmtRouter(t, withClaims(42))
	seedDeptScopedUser(t, db, 42, 10)
	require.NoError(t, db.AutoMigrate(&civilcode.SysCivilCode{}))
	for _, dept := range []uint{10, 11} {
		code := fmt.Sprintf("510184000020002100%02d", dept)
		require.NoError(t, db.Create(&gbmodels.GbDevice{DeviceID: code, OwnerDeptID: dept}).Error)
		n := gbmodels.GbCatalogNode{Code: "same", Name: "社区", NodeType: gbmodels.NodeTypeReportedArea, SourceDeviceID: code, OwnerDeptID: dept, Path: "/"}
		require.NoError(t, db.Create(&n).Error)
		require.NoError(t, db.Create(&gbmodels.GbChannel{DeviceID: code, ChannelID: "51018400980030053202", CivilCode: "same", OwnerDeptID: dept}).Error)
		for _, prefix := range []string{"administrative:catalog:", "administrative:direct:catalog:"} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/api/gb28181/device-mgmt/channels?directoryView=administrative&directoryKey=%s%d", prefix, n.ID), nil))
			require.Equal(t, 200, w.Code, w.Body.String())
			require.Equal(t, dept == 10, strings.Contains(w.Body.String(), code), w.Body.String())
		}
	}
}

// NVR 只分批上报子通道，通道的 CivilCode 与设备、通道两者的编码前缀均冲突。
func TestDirectoryNVRChannelCivilCodeConflict(t *testing.T) {
	r, db := newDeviceMgmtRouter(t)
	r.GET("/tree", gbcontrollers.NewDirectoryController(func() *gorm.DB { return db }).Tree)
	require.NoError(t, db.AutoMigrate(&civilcode.SysCivilCode{}, &gbmodels.GbDeviceConfig{}))
	require.NoError(t, db.Create(&[]civilcode.SysCivilCode{
		{Code: "340000", Name: "安徽省", Level: 1}, {Code: "340200", Name: "芜湖市", ParentCode: "340000", Level: 2},
		{Code: "350000", Name: "福建省", Level: 1}, {Code: "350200", Name: "厦门市", ParentCode: "350000", Level: 2},
	}).Error)
	const nvr = "35020000001180000001"
	device := gbmodels.GbDevice{DeviceID: nvr, Name: "NVR", Model: "DH-NVR4216-HDS3/I", OwnerDeptID: 1, Status: gbmodels.DeviceStatusOnline}
	require.NoError(t, db.Create(&device).Error)
	previous := catalogprogress.Default
	catalogprogress.Default = catalogprogress.NewTracker(time.Minute, time.Minute)
	catalog.SetCivilCodeLookup(reportedCivilLookup{})
	handler.SetCatalogPipeline(catalog.New(db))
	t.Cleanup(func() {
		handler.SetCatalogPipeline(nil)
		catalog.SetCivilCodeLookup(nil)
		catalogprogress.Default = previous
	})
	catalogprogress.Default.BeginQuery(nvr, 128842, "")
	samples := []struct{ code, model, streams, port string }{
		{"35020000001310000001", "DH-IPC-HDBW4453R1-ZYL-PV-SA", "0/1", "<Port>37777</Port>"},
		{"35020000001310000002", "DH-P40T1-PV", "0/1/2/3", "<Port>37777</Port>"},
		{"35020000001310000017", device.Model, "0", ""},
	}
	// 模拟升级前已被父设备型号污染的存量通道，首次刷新应恢复真实型号。
	require.NoError(t, db.Create(&gbmodels.GbChannel{DeviceID: nvr, ChannelID: samples[0].code, Model: device.Model, OwnerDeptID: 1}).Error)
	for i, ch := range samples {
		body := fmt.Sprintf(`<?xml version="1.0" encoding="GB18030" standalone="yes" ?>
<Response><CmdType>Catalog</CmdType><SN>128842</SN><DeviceID>%s</DeviceID><SumNum>3</SumNum>
<DeviceList Num="1"><Item><DeviceID>%s</DeviceID><Name>IPC</Name><Manufacturer>Dahua</Manufacturer>
<Model>%s</Model><Owner>0</Owner><CivilCode>340200</CivilCode><Address>入口</Address><Parental>0</Parental>
<ParentID>%s</ParentID><RegisterWay>1</RegisterWay><Secrecy>0</Secrecy><StreamNum>2</StreamNum>%s<Status>ON</Status>
<Info><PTZType>3</PTZType><DownloadSpeed>1/2/4/8</DownloadSpeed><StreamNumberList>%s</StreamNumberList></Info>
</Item></DeviceList></Response>`, nvr, ch.code, ch.model, nvr, ch.port, ch.streams)
		encoded, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(body))
		require.NoError(t, err)
		handler.HandleCatalogResponse(t.Context(), encoded, nvr, "test", fmt.Sprint(i+1))
	}
	processor := subscribe.NewCatalogProcessor(catalog.New(db))
	notify := func(code, fields string) {
		t.Helper()
		body := fmt.Sprintf(`<Notify><CmdType>Catalog</CmdType><SN>128843</SN><DeviceID>%s</DeviceID><SumNum>1</SumNum>
<DeviceList Num="1"><Item><DeviceID>%s</DeviceID>%s</Item></DeviceList></Notify>`, nvr, code, fields)
		require.NoError(t, processor.Process(t.Context(), &device, subscribe.Notification{Body: []byte(body)}))
	}
	for _, ch := range samples[:2] {
		notify(ch.code, "<Event>UPDATE</Event><Model>"+device.Model+"</Model><Manufacturer>NVR vendor</Manufacturer><LoginName>demo-user</LoginName><Password>demo-secret</Password>")
	}

	query := func(path string, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "demo-user")
		require.NotContains(t, w.Body.String(), "demo-secret")
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), out))
	}
	var tree struct {
		Data struct{ List []directory.DirectoryNodeVO }
	}
	query("/tree?view=administrative", &tree)
	require.Len(t, tree.Data.List, 1)
	province := tree.Data.List[0]
	require.Equal(t, "福建省", province.Name)
	require.Len(t, province.Children, 1)
	city := province.Children[0]
	require.Equal(t, "厦门市", city.Name)
	require.Len(t, city.Children, 1)
	require.Equal(t, nvr, city.Children[0].Code)
	require.Equal(t, 3, city.Children[0].Count)
	require.Equal(t, 3, city.Children[0].OnlineCount)

	const base = "/api/gb28181/device-mgmt/"
	type row struct {
		ID                                                                                    uint
		ChannelID, Name, Manufacturer, Model, Owner, Address, StreamNumberList, DownloadSpeed string
		RegisterWay, Secrecy, StreamNum                                                       *int
		Port                                                                                  int
		DeviceID, CivilCode, ResolvedCivilCode, ResolvedCivilName                             string
	}
	var detailDevice struct {
		Data struct {
			VideoCapability struct {
				MaxDownloadSpeed, CatalogChannelCount, ObservedChannelCount int
			}
		}
	}
	query(fmt.Sprintf("%sdevice/%d", base, device.ID), &detailDevice)
	require.Equal(t, 8, detailDevice.Data.VideoCapability.MaxDownloadSpeed)
	require.Equal(t, 3, detailDevice.Data.VideoCapability.CatalogChannelCount)
	require.Zero(t, detailDevice.Data.VideoCapability.ObservedChannelCount)
	for _, ch := range samples[:2] {
		require.NoError(t, db.Create(&gbmodels.GbDeviceConfig{
			DeviceID: device.ID, TargetCode: ch.code, ConfigType: "VideoParamOpt", PayloadJSON: `{"DownloadSpeed":"1/2/4/8"}`, ObservedAt: time.Now(),
		}).Error)
	}
	query(fmt.Sprintf("%sdevice/%d", base, device.ID), &detailDevice)
	require.Equal(t, 1, detailDevice.Data.VideoCapability.CatalogChannelCount)
	require.Equal(t, 2, detailDevice.Data.VideoCapability.ObservedChannelCount)
	for _, tc := range []struct {
		area              string
		devices, channels int
	}{{"350200", 1, 3}, {"340200", 0, 0}} {
		filter := "directoryView=administrative&directoryKey=administrative:area:" + tc.area
		var devices, channels, branch struct{ Data struct{ List []row } }
		query(base+"devices?"+filter, &devices)
		query(base+"channels?"+filter, &channels)
		query(base+"map/channel-tree?branch=1&deviceId="+nvr+"&"+filter, &branch)
		require.Len(t, devices.Data.List, tc.devices)
		require.Len(t, channels.Data.List, tc.channels)
		require.Len(t, branch.Data.List, tc.channels)
		var stats struct{ Data struct{ Total int } }
		query(base+"map/no-coord-count?"+filter, &stats)
		require.Equal(t, tc.channels, stats.Data.Total)
		if tc.channels > 0 {
			for _, sample := range samples {
				var actual row
				for _, r := range channels.Data.List {
					if r.ChannelID == sample.code {
						actual = r
					}
				}
				require.Equal(t, sample.model, actual.Model)
				require.Equal(t, "Dahua", actual.Manufacturer)
				require.Equal(t, "IPC", actual.Name)
				require.Equal(t, "0", actual.Owner)
				require.Equal(t, "入口", actual.Address)
				require.Equal(t, sample.streams, actual.StreamNumberList)
				require.Equal(t, "1/2/4/8", actual.DownloadSpeed)
				if sample.port == "" {
					require.Zero(t, actual.Port)
				} else {
					require.Equal(t, 37777, actual.Port)
				}
				require.NotNil(t, actual.RegisterWay)
				require.Equal(t, 1, *actual.RegisterWay)
				require.NotNil(t, actual.StreamNum)
				require.Equal(t, 2, *actual.StreamNum)
				require.NotNil(t, actual.Secrecy)
				require.Zero(t, *actual.Secrecy)
			}
			first := channels.Data.List[0]
			require.Equal(t, nvr, first.DeviceID)
			require.Equal(t, "340200", first.CivilCode)
			require.Equal(t, "350200", first.ResolvedCivilCode)
			require.Equal(t, "厦门市", first.ResolvedCivilName)
			var detail struct{ Data row }
			query(fmt.Sprintf("%schannel/%d", base, first.ID), &detail)
			require.Equal(t, first, detail.Data)
		}
	}
	var codes []string
	require.NoError(t, db.Model(&gbmodels.GbChannel{}).Where("device_id = ?", nvr).Pluck("civil_code", &codes).Error)
	require.Equal(t, []string{"340200", "340200", "340200"}, codes)

	// 不带 Event 的目录通知也要保护已有型号。显式零值、真正更换的型号仍然生效。
	code := samples[0].code
	read := func() gbmodels.GbChannel {
		var ch gbmodels.GbChannel
		require.NoError(t, db.Where("device_id = ? AND channel_id = ?", nvr, code).Take(&ch).Error)
		return ch
	}
	notify(code, "<Model>"+device.Model+"</Model><Secrecy>1</Secrecy><StreamNum>invalid</StreamNum>")
	ch := read()
	require.Equal(t, samples[0].model, ch.Model)
	require.Equal(t, 1, *ch.Secrecy)
	require.Equal(t, 2, *ch.StreamNum)
	notify(code, "<Event>UPDATE</Event><Model>replacement-IPC</Model><Secrecy>0</Secrecy><Status>OFF</Status><Info><DownloadSpeed>1/2</DownloadSpeed></Info>")
	ch = read()
	require.Equal(t, "replacement-IPC", ch.Model)
	require.Zero(t, *ch.Secrecy)
	require.Equal(t, "1/2", ch.DownloadSpeed)
	require.Equal(t, gbmodels.ChannelStatusOffline, ch.Status)
}
