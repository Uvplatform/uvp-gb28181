package controllers

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/catalog"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/repository"
	gb "uvplatform.com/uvp-gb28181/app/gb28181/models"
)

// CascadePreview simulates the existing platform switches on a private copy.
// The caller needs cascade:view and can only inspect channels in owner scope.
func (dc *DirectoryController) CascadePreview(c *gin.Context) {
	db := dc.db()
	if db == nil {
		dc.Fail(c, "DB 未就绪", nil, http.StatusServiceUnavailable)
		return
	}
	ctx := c.Request.Context()
	db = db.WithContext(ctx)
	store := repository.NewGormRepository(db)
	// The runtime management endpoint depends on live SIP services. A preview
	// only needs identifiers and the two saved switches, even before SIP setup.
	if _, ok := c.GetQuery("platformId"); !ok {
		platforms, err := store.ListPlatforms(ctx)
		if err != nil {
			dc.Fail(c, "无法读取上级平台", err, http.StatusInternalServerError)
			return
		}
		options := make([]gin.H, 0, len(platforms))
		for _, v := range platforms {
			options = append(options, gin.H{"id": v.ID, "name": v.Name, "publishCivil": v.PublishCivil, "publishGroup": v.PublishGroup})
		}
		dc.Success(c, gin.H{"list": options})
		return
	}
	id, err := strconv.ParseUint(c.Query("platformId"), 10, 64)
	if err != nil || id == 0 {
		dc.Fail(c, "上级平台参数错误", nil, http.StatusBadRequest)
		return
	}
	platform, err := store.FindPlatform(ctx, id)
	if err != nil || platform == nil {
		dc.Fail(c, "未找到上级平台", err, http.StatusNotFound)
		return
	}
	for key, flag := range map[string]*bool{"civil": &platform.PublishCivil, "group": &platform.PublishGroup} {
		if v, ok := c.GetQuery(key); ok {
			*flag, err = strconv.ParseBool(v)
			if err != nil {
				dc.Fail(c, "发布选项错误", nil, http.StatusBadRequest)
				return
			}
		}
	}
	scope, err := applyChannelDirectoryFilter(c, db, db.Model(&gb.GbChannel{}).Scopes(ownerDeptScope(c)))
	if err != nil {
		dc.Fail(c, "目录筛选参数错误", err, http.StatusBadRequest)
		return
	}
	snapshot, err := catalog.PublishedSnapshot(ctx, db, store, platform)
	if err != nil {
		dc.Fail(c, "无法生成上级目录，请检查平台共享配置", err, http.StatusBadRequest)
		return
	}
	byID := map[string]catalog.CatalogItem{}
	ids := slices.Clone(snapshot.SkippedChannelIDs)
	for _, item := range snapshot.Items {
		if t, ok := snapshot.LookupPublishedChannel(item.ID); ok {
			ids = append(ids, t.SourceChannelID)
		} else {
			byID[item.ID] = item
		}
	}
	visible := map[uint64]bool{}
	for batch := range slices.Chunk(ids, 400) {
		var keys []uint64
		if err = scope.WithContext(ctx).Where("gb_channel.id IN ?", batch).Pluck("gb_channel.id", &keys).Error; err != nil {
			dc.Fail(c, "无法加载通道", err, http.StatusInternalServerError)
			return
		}
		for _, key := range keys {
			visible[key] = true
		}
	}
	list := make([]gin.H, 0, len(visible))
	for _, item := range snapshot.Items {
		t, ok := snapshot.LookupPublishedChannel(item.ID)
		if !ok || !visible[t.SourceChannelID] {
			continue
		}
		var civil []string
		if platform.PublishCivil {
			for i := 2; i <= len(item.CivilCode); i += 2 {
				if n := byID[item.CivilCode[:i]]; n.Kind == catalog.CatalogItemCivil {
					civil = append(civil, n.Name)
				}
			}
		}
		var group []string
		parent := item.ParentID
		if _, org, grouped := strings.Cut(parent, "/"); grouped {
			parent = org
		}
		for len(group) < 18 && parent != "" {
			n, ok := byID[parent]
			if !ok || n.Kind == catalog.CatalogItemPlatform && len(group) > 0 {
				break
			}
			name := n.Name
			if name == "" {
				name = n.ID
			}
			group = append(group, name)
			parent = n.ParentID
			if parent == "" && n.Kind == catalog.CatalogItemVirtualOrganization {
				parent = n.BusinessGroupID
			}
		}
		slices.Reverse(group)
		list = append(list, gin.H{"channelId": t.SourceChannelID, "name": item.Name, "publishedId": item.ID, "civil": strings.Join(civil, " / "), "group": strings.Join(group, " / ")})
	}
	skipped := 0
	for _, id := range snapshot.SkippedChannelIDs {
		if visible[id] {
			skipped++
		}
	}
	dc.Success(c, gin.H{"list": list, "skipped": skipped})
}
