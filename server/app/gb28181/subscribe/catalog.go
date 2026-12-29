package subscribe

import (
	"context"
	"strings"
	"sync"
	"time"

	"uvplatform.com/uvp-gb28181/app/gb28181/catalog"
	"uvplatform.com/uvp-gb28181/app/gb28181/catalogprogress"
	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
	"uvplatform.com/uvp-gb28181/app/gb28181/manscdp"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
)

// CatalogProcessor forwards subscription notifications through the established catalog pipeline.
type CatalogProcessor struct {
	pipeline                  *catalog.Pipeline
	ignoreOfflineStatusNotify func() bool
	mu                        sync.Mutex
	buckets                   map[catalogNotifyKey]*catalogNotifyBucket
}

type catalogNotifyKey struct {
	deviceID string
	callID   string
	sn       int
}

type catalogNotifyBucket struct {
	sumNum int
	items  map[string]manscdp.CatalogItem
	order  []string
	timer  *time.Timer
}

func NewCatalogProcessor(pipeline *catalog.Pipeline) *CatalogProcessor {
	return &CatalogProcessor{
		pipeline:                  pipeline,
		ignoreOfflineStatusNotify: gbconfig.IgnoreChannelOfflineStatusNotify,
		buckets:                   make(map[catalogNotifyKey]*catalogNotifyBucket),
	}
}

func (p *CatalogProcessor) aggregate(notify *manscdp.CatalogNotify, callID string) ([]manscdp.CatalogItem, bool) {
	if notify == nil {
		return nil, false
	}
	// 兼容没有 SumNum 的旧设备：按单包通知处理。
	if notify.SumNum <= 0 && len(notify.DeviceList.Items) > 0 {
		return notify.DeviceList.Items, true
	}
	if notify.SumNum == 0 {
		return nil, true
	}

	key := catalogNotifyKey{deviceID: notify.DeviceID, callID: strings.TrimSpace(callID), sn: notify.SN}
	p.mu.Lock()
	defer p.mu.Unlock()
	b := p.buckets[key]
	if b == nil {
		b = &catalogNotifyBucket{
			sumNum: notify.SumNum,
			items:  make(map[string]manscdp.CatalogItem),
		}
		p.buckets[key] = b
	}
	if notify.SumNum > b.sumNum {
		b.sumNum = notify.SumNum
	}
	for _, item := range notify.DeviceList.Items {
		if item.DeviceID == "" {
			continue
		}
		itemKey := item.DeviceID + "\x00" + strings.TrimSpace(item.CatalogType) + "\x00" + strings.ToUpper(strings.TrimSpace(item.Event))
		if _, exists := b.items[itemKey]; !exists {
			b.order = append(b.order, itemKey)
		}
		b.items[itemKey] = item
	}
	if len(b.items) >= b.sumNum {
		items := make([]manscdp.CatalogItem, 0, len(b.order))
		for _, id := range b.order {
			items = append(items, b.items[id])
		}
		if b.timer != nil {
			b.timer.Stop()
		}
		delete(p.buckets, key)
		return items, true
	}
	if b.timer != nil {
		b.timer.Stop()
	}
	b.timer = time.AfterFunc(30*time.Second, func() {
		p.mu.Lock()
		if current := p.buckets[key]; current == b {
			delete(p.buckets, key)
		}
		p.mu.Unlock()
	})
	return nil, false
}

func (p *CatalogProcessor) Process(ctx context.Context, device *gbmodels.GbDevice, notification Notification) error {
	if p == nil || p.pipeline == nil || device == nil {
		return nil
	}
	notify, err := manscdp.ParseCatalogNotify(notification.Body)
	if err != nil {
		return err
	}
	items, complete := p.aggregate(notify, notification.CallID)
	if !complete {
		return nil
	}
	sender := catalog.Sender{SourceDeviceID: device.DeviceID, OwnerDeptID: device.OwnerDeptID, SourceModel: device.Model}
	full := make([]catalog.CatalogItem, 0, len(items))
	for _, item := range items {
		if item.DeviceID == "" {
			continue
		}
		event := strings.ToUpper(strings.TrimSpace(item.Event))
		if event == "" {
			full = append(full, catalog.FromMANSCDP(item))
			continue
		}
		if p.ignoreOfflineStatusNotify != nil && p.ignoreOfflineStatusNotify() && isNegativeChannelStatusEvent(event) {
			continue
		}
		if err := p.pipeline.IngestDelta(ctx, sender, event, catalog.FromMANSCDP(item)); err != nil {
			return err
		}
	}
	if len(full) == 0 {
		return nil
	}
	unlock := catalogprogress.Default.LockDevice(sender.SourceDeviceID)
	defer unlock()
	err = p.pipeline.IngestNotification(ctx, sender, full)
	// Ingest commits short batches. Even on an error, earlier batches may have
	// persisted newer resources which an outstanding query must not overwrite.
	for _, item := range full {
		catalogprogress.Default.RecordTypedNotification(sender.SourceDeviceID, item.DeviceID, item.CatalogType, true)
	}
	return err
}

func isNegativeChannelStatusEvent(event string) bool {
	return event == "OFF" || event == "VLOST" || event == "DEFECT"
}
