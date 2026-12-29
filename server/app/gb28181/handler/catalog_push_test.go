package handler

import (
	"github.com/emiago/sipgo/sip"
	"github.com/emiago/sipgo/siptest"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"testing"
	"time"
	"uvplatform.com/uvp-gb28181/app/gb28181/catalogprogress"
	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
	gb "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/protocol"
	"uvplatform.com/uvp-gb28181/app/global/app"
)

func TestCatalogPushSchedulesOnlyVerifiedRefreshWithoutSupersedingQuery(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&gb.GbDevice{}, &gb.GbDeviceStatusEvent{}))
	oldDB, oldConfig, oldTracker := app.GormDbSqlite, app.ConfigYml, catalogprogress.Default
	app.GormDbSqlite = db
	app.ConfigYml = keepaliveEndpointConfig{deviceInfoTestConfig{dbType: "sqlite"}, true}
	tracker := catalogprogress.NewTracker(time.Minute, time.Minute)
	catalogprogress.Default = tracker
	t.Cleanup(func() {
		app.GormDbSqlite, app.ConfigYml, catalogprogress.Default = oldDB, oldConfig, oldTracker
		_ = raw.Close()
	})
	registered, expiry := time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	device := gb.GbDevice{DeviceID: "37010000002000000001", OwnerDeptID: 1, Status: gb.DeviceStatusOnline, IP: "127.0.0.1", Port: 5070, Transport: "UDP", RegisterTime: &registered, RegisterExpireAt: &expiry}
	require.NoError(t, db.Create(&device).Error)
	sender := &catalogQuerySender{tracker: tracker, sent: make(chan catalogQuerySend, 4)}
	h := NewMessageHandler(gbconfig.Config{})
	h.SetCatalogTrigger(&uacCatalogTrigger{uac: sender})
	send := func(marker, from, source string) {
		t.Helper()
		// A push SN must not be treated as a response even on an accidental match.
		req := recordInfoRequest(catalogResponseBody(48, 0, device.DeviceID))
		req.RemoveHeader("From")
		req.AppendHeader(&sip.FromHeader{Address: sip.Uri{User: from, Host: device.IP}})
		req.AppendHeader(sip.NewHeader(protocol.CatalogPushHeader, marker))
		req.SetSource(source)
		req.SetTransport("UDP")
		tx := siptest.NewServerTxRecorder(req)
		h.Handle(req, tx)
		require.Len(t, tx.Result(), 1)
		require.Equal(t, 200, tx.Result()[0].StatusCode)
	}
	receive := func() int {
		t.Helper()
		select {
		case result := <-sender.sent:
			require.True(t, result.registered)
			require.Equal(t, device.DeviceID, result.query.DeviceID)
			return result.query.SN
		case <-time.After(time.Second):
			t.Fatal("missing tracked reverse query")
		}
		return 0
	}
	const endpoint = "127.0.0.1:5070"
	tracker.BeginQuery(device.DeviceID, 48, "")
	send(protocol.CatalogPushPart, device.DeviceID, endpoint)
	send(protocol.CatalogPushFinal, "another-device", endpoint)
	send(protocol.CatalogPushFinal, device.DeviceID, "127.0.0.2:5070")
	send(protocol.CatalogPushFinal, device.DeviceID, "127.0.0.1:55070")
	_, ok := tracker.AcceptQuery(device.DeviceID, 48)
	require.True(t, ok)
	tracker.CompleteQuery(device.DeviceID, 48)
	select {
	case <-sender.sent:
		t.Fatal("invalid or partial push initiated a query")
	case <-time.After(20 * time.Millisecond):
	}
	send(protocol.CatalogPushFinal, device.DeviceID, endpoint)
	first := receive()
	send(protocol.CatalogPushFinal, device.DeviceID, endpoint)
	send(protocol.CatalogPushFinal, device.DeviceID, endpoint)
	_, ok = tracker.AcceptQuery(device.DeviceID, first)
	require.True(t, ok, "an ongoing query must not be superseded")
	tracker.CompleteQuery(device.DeviceID, first)
	second := receive()
	require.NotEqual(t, first, second)
	tracker.CompleteQuery(device.DeviceID, second)
	select {
	case <-sender.sent:
		t.Fatal("trailing pushes were not coalesced")
	case <-time.After(20 * time.Millisecond):
	}
}
