package handler

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/emiago/sipgo/sip"
	"uvplatform.com/uvp-gb28181/app/gb28181/manscdp"
	gb "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/protocol"
	"uvplatform.com/uvp-gb28181/app/global/app"
)

// A push is a hint, never an authoritative snapshot. Only query a currently
// registered peer, using its saved endpoint. Ordinary query replies have no
// marker and go through the normal SN, completeness and NOTIFY checks.
func (h *MessageHandler) handleCatalogPush(ctx context.Context, req *sip.Request, head *manscdp.MessageHead) bool {
	marker := req.GetHeader(protocol.CatalogPushHeader)
	if marker == nil {
		return false
	}
	if marker.Value() != protocol.CatalogPushFinal || h.catalogTrigger == nil || head.XMLName.Local != "Response" ||
		head.DeviceID == "" || head.DeviceID != ptzDeviceCode(req, "") {
		return true
	}
	response, err := manscdp.ParseCatalogResponse(req.Body())
	if err != nil || response.SN <= 0 || !response.SumNumPresent || response.DeviceList.Num != len(response.DeviceList.Items) || response.SumNum < response.DeviceList.Num {
		return true
	}
	h.refreshCatalog(ctx, head.DeviceID, req.Source(), req.Transport())
	return true
}

func (h *MessageHandler) refreshCatalog(ctx context.Context, id, source, transport string) {
	ip, port, err := net.SplitHostPort(source)
	if err != nil || net.ParseIP(ip) == nil || app.DB() == nil {
		return
	}
	device, err := gb.FindByDeviceID(ctx, id)
	now := time.Now()
	if err != nil || device == nil || !net.ParseIP(ip).Equal(net.ParseIP(device.IP)) || device.Port < 1 || device.Port > 65535 ||
		!strings.EqualFold(device.Transport, transport) || device.RegisterTime == nil || device.RegisterTime.After(now) ||
		device.RegisterExpireAt == nil || !device.RegisterExpireAt.After(now) || device.Status != gb.DeviceStatusOnline {
		return
	}
	// A TCP reconnect can use a new source port. The destination always comes
	// from the registered endpoint, never the Contact header on this MESSAGE.
	if strings.EqualFold(transport, "UDP") && port != strconv.Itoa(device.Port) {
		return
	}
	dest := net.JoinHostPort(device.IP, strconv.Itoa(device.Port))
	if trigger, ok := h.catalogTrigger.(*uacCatalogTrigger); ok {
		trigger.trigger(ctx, id, dest, device.Transport, func() { h.refreshCatalog(ctx, id, source, transport) })
	} else {
		h.catalogTrigger.Trigger(ctx, id, dest, device.Transport)
	}
}
