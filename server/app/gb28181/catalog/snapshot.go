package catalog

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"uvplatform.com/uvp-gb28181/app/gb28181/catalogprogress"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/utils/authoritytx"
)

type CatalogIdentity = catalogprogress.CatalogIdentity

// 上报目录独立于 gb_channel。视频、语音、报警等仍按原有分类入库。
type membership struct{ area, channel, untyped bool }

func (m membership) both() bool { return m.area && m.channel }

// ReconcileChannels withdraws channels missing from a verified full response.
// An empty keep list is authoritative here. Callers must verify the query and
// completeness first, and serialize ingestion and reconciliation for the device.
// Records and mounts remain available for history and later reappearance.
func (p *Pipeline) ReconcileChannels(ctx context.Context, sender Sender, keepCodes []string) (int, error) {
	return p.IngestSnapshot(ctx, sender, nil, keepCodes)
}

// IngestSnapshot 原子保存已核实的完整目录，返回提交后撤销的通道数。
// 调用方须持有设备锁并合并较新的 NOTIFY；keepCodes 包含通知保留项，空集表示全部撤销。
func (p *Pipeline) IngestSnapshot(ctx context.Context, sender Sender, items []CatalogItem, keepCodes []string) (int, error) {
	identities := make([]CatalogIdentity, 0, len(keepCodes))
	for _, code := range keepCodes {
		identities = append(identities, CatalogIdentity{DeviceID: code}) // empty type preserves legacy wildcard behavior
	}
	return p.IngestSnapshotWithIdentities(ctx, sender, items, identities)
}

func (p *Pipeline) IngestSnapshotWithIdentities(ctx context.Context, sender Sender, items []CatalogItem, keepIdentities []CatalogIdentity) (int, error) {
	sender.SourceDeviceID = strings.TrimSpace(sender.SourceDeviceID)
	if sender.SourceDeviceID == "" {
		return 0, fmt.Errorf("%w: sourceDeviceId is empty", ErrOwnerDeptRequired)
	}
	ctx, release, err := p.acquire(ctx)
	if err != nil {
		return 0, err
	}
	defer release()
	if sender.OwnerDeptID == 0 {
		sender.OwnerDeptID = p.resolveOwnerDeptID(ctx, sender)
	}
	if sender.OwnerDeptID == 0 {
		return 0, fmt.Errorf("%w: sourceDeviceId=%s", ErrOwnerDeptRequired, sender.SourceDeviceID)
	}
	// 先合并较新通知，再判断哪些编码同时代表目录与通道。
	keep := make(map[string]membership, len(keepIdentities))
	for _, identity := range keepIdentities {
		code, typ := strings.TrimSpace(identity.DeviceID), strings.TrimSpace(identity.CatalogType)
		if code == "" {
			continue
		}
		m := keep[code]
		switch typ {
		case "":
			m.untyped = true
		case "0":
			m.area = true
		default:
			m.channel = true
		}
		keep[code] = m
	}
	ordered, parents := orderCatalogItems(items, keep)
	var withdrawn int
	err = p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritytx.Acquire(ctx, tx); err != nil {
			return err
		}
		civilNodeCache := make(map[string]*gbmodels.GbCatalogNode)
		for _, it := range ordered {
			it.fullSnapshot = true
			if err := ingestOne(ctx, tx, sender, it, parents[it.DeviceID], civilNodeCache); err != nil {
				return err
			}
		}
		var err error
		withdrawn, err = reconcileChannels(tx, sender, keep)
		return err
	})
	if err != nil {
		return 0, err
	}
	return withdrawn, nil
}

func standardGroupCode(code string) bool {
	return len(code) == 20 && (code[10:13] == "215" || code[10:13] == "216") && isAllDigit(code)
}

// 查询期间新到的通知可能只声明一个通道或子分组。沿最终挂载保留其
// 隐含的 215/216 祖先，只对本来源本次确实撤回的标准组织做软删除。
func staleBusinessGroups(tx *gorm.DB, sender Sender, keep map[string]membership) ([]uint, error) {
	scope := func() *gorm.DB {
		return tx.Model(&gbmodels.GbCatalogNode{}).Where("owner_dept_id = ? AND source_device_id = ? AND source = ?",
			sender.OwnerDeptID, sender.SourceDeviceID, gbmodels.NodeSourceCatalog)
	}
	types := []gbmodels.NodeType{gbmodels.NodeTypeBizGroup, gbmodels.NodeTypeVirtualOrg}
	var groups []gbmodels.GbCatalogNode
	if err := scope().Select("id, code, parent_id").Where("node_type IN ?", types).Find(&groups).Error; err != nil {
		return nil, err
	}
	stale := make(map[uint]*uint)
	for _, group := range groups {
		if m := keep[group.Code]; !m.untyped && !m.channel && standardGroupCode(group.Code) {
			stale[group.ID] = group.ParentID
		}
	}
	if len(stale) == 0 {
		return nil, nil
	}
	parents := scope().Select("id").Where("node_type IN ?", types)
	var children []gbmodels.GbCatalogNode
	if err := scope().Select("code, parent_id").Where("parent_id IN (?)", parents).Find(&children).Error; err != nil {
		return nil, err
	}
	for _, child := range children {
		if m := keep[child.Code]; !m.untyped && !m.channel {
			continue
		}
		for id := child.ParentID; id != nil; {
			next := stale[*id]
			delete(stale, *id)
			id = next
		}
	}
	ids := make([]uint, 0, len(stale))
	for id := range stale {
		ids = append(ids, id)
	}
	return ids, nil
}

func reconcileChannels(tx *gorm.DB, sender Sender, keep map[string]membership) (int, error) {
	var current []gbmodels.GbChannel
	if err := tx.Select("id, channel_id").
		Where("device_id = ? AND owner_dept_id = ?", sender.SourceDeviceID, sender.OwnerDeptID).
		Find(&current).Error; err != nil {
		return 0, err
	}
	stale := make([]uint, 0)
	for _, ch := range current {
		if m := keep[ch.ChannelID]; !m.channel && !m.untyped {
			stale = append(stale, ch.ID)
		}
	}
	withdrawn := len(stale)
	for start := 0; start < len(stale); start += ingestTransactionBatchSize {
		batch := stale[start:min(start+ingestTransactionBatchSize, len(stale))]
		for _, id := range batch {
			if err := revokeChannelShare(tx, id, "catalog_channel_withdrawn"); err != nil {
				return 0, err
			}
		}
		if err := tx.Model(&gbmodels.GbChannel{}).Where("id IN ?", batch).
			Updates(map[string]any{"catalog_present": false, "status": gbmodels.ChannelStatusOffline, "status_event": ""}).Error; err != nil {
			return 0, err
		}
	}
	// keepCodes 包含完整目录和查询期间新到的通知。只撤销该来源的上报目录，
	// 不碰部门共享行政区、人工节点及其他平台的同码目录。
	var areas []gbmodels.GbCatalogNode
	if err := tx.Select("id, code").Where("owner_dept_id = ? AND source_device_id = ? AND source = ? AND node_type = ?",
		sender.OwnerDeptID, sender.SourceDeviceID, gbmodels.NodeSourceCatalog, gbmodels.NodeTypeReportedArea).Find(&areas).Error; err != nil {
		return 0, err
	}
	stale, err := staleBusinessGroups(tx, sender, keep)
	if err != nil {
		return 0, err
	}
	for _, area := range areas {
		if m := keep[area.Code]; !m.area && !m.untyped {
			stale = append(stale, area.ID)
		}
	}
	for start := 0; start < len(stale); start += ingestTransactionBatchSize {
		batch := stale[start:min(start+ingestTransactionBatchSize, len(stale))]
		if err := tx.Where("id IN ?", batch).Delete(&gbmodels.GbCatalogNode{}).Error; err != nil {
			return 0, err
		}
	}
	return withdrawn, nil
}
