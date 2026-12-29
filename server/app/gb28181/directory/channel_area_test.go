package directory

import (
	"testing"

	"github.com/stretchr/testify/require"

	"uvplatform.com/uvp-gb28181/app/gb28181/civilcode"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
)

func TestChannelAreaCompatibility(t *testing.T) {
	lookup := fakeCivilCodes{
		"350200": {Code: "350200", Name: "厦门市"},
		"350203": {Code: "350203", Name: "思明区"},
		"350100": {Code: "350100", Name: "福州市"},
		"340200": {Code: "340200", Name: "芜湖市"},
	}
	const device = "35020000001180000001"
	const channel = "35020000001310000001"
	for _, tc := range []struct{ name, device, channel, raw, want string }{
		{"一致", device, channel, "350200", "350200"},
		{"跨省冲突", device, channel, "340200", "350200"},
		{"同省跨市冲突", device, channel, "350100", "350200"},
		{"同市下属区县", device, channel, "350203", "350203"},
		{"跨区域接入", device, "35010000001310000001", "340200", "340200"},
		{"非标设备编码", "350200-vendor", channel, "340200", "340200"},
		{"通道编码无法识别", device, "350200-vendor", "340200", "340200"},
		{"区划为空", device, channel, "", "350200"},
		{"区划未知", device, channel, "999999", "350200"},
		{"均无效", device, "99999900001310000001", "000000", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch := gbmodels.GbChannel{DeviceID: tc.device, ChannelID: tc.channel, CivilCode: tc.raw}
			got := channelArea(&ch, lookup)
			require.Equal(t, tc.want, got.ResolvedCivilCode)
			require.NotEmpty(t, got.ResolvedCivilName)
			require.Equal(t, tc.raw, ch.CivilCode)
		})
	}
}

func TestChannelAreaPreservesReportedDirectoryOnlyForItsSource(t *testing.T) {
	db := newPlacementDB(t)
	require.NoError(t, db.AutoMigrate(&civilcode.SysCivilCode{}))
	require.NoError(t, db.Create(&[]civilcode.SysCivilCode{{Code: "350200", Name: "厦门市"}, {Code: "340200", Name: "芜湖市"}}).Error)
	const source = "35020000002000000001"
	for _, code := range []string{"340200", "village-1"} {
		node := gbmodels.GbCatalogNode{OwnerDeptID: 10, NodeType: gbmodels.NodeTypeReportedArea, Source: gbmodels.NodeSourceCatalog,
			SourceDeviceID: source, Code: code, Name: "下级目录", Path: "/"}
		require.NoError(t, db.Create(&node).Error)
	}
	ch := gbmodels.GbChannel{ID: 1, OwnerDeptID: 10, DeviceID: source, ChannelID: "35020000001310000001", CivilCode: "340200"}
	list := []gbmodels.GbChannel{ch, ch, ch, ch}
	list[1].ID, list[1].OwnerDeptID = 2, 11
	list[2].ID, list[2].DeviceID = 3, "35020000002000000002"
	list[3].ID, list[3].CivilCode = 4, "village-1"
	areas, err := ResolveChannelAreas(t.Context(), db, list)
	require.NoError(t, err)
	require.Equal(t, "340200", areas[1].ResolvedCivilCode)
	require.Equal(t, "350200", areas[2].ResolvedCivilCode)
	require.Equal(t, "350200", areas[3].ResolvedCivilCode)
	require.Equal(t, ChannelArea{"village-1", "下级目录"}, areas[4])
}
