package controller

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/catalog"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/repository"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/service"
	gb "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/utils/datascope"
)

// PreviewBusinessGroup is a read operation. The body can include many selected
// channels, so the request is never encoded in a URL or passed to the save route.
func (c *ManagementController) PreviewBusinessGroup(ctx *gin.Context) {
	if !c.ready(ctx) {
		return
	}
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	var req businessGroupRequest
	if err := ctx.ShouldBindJSON(&req); err != nil || req.ResourceChanges == nil || req.DirectoryOptions == nil || req.PublishCivil == nil || req.PublishGroup == nil {
		c.fail(ctx, service.ErrInvalidBusinessGroup)
		return
	}
	if c.db == nil {
		c.fail(ctx, errors.New("missing database"))
		return
	}
	request := ctx.Request.Context()
	db := c.db.WithContext(request)
	opts := repository.BusinessGroupPublicationUpdate{ExpectedConfigRevision: req.ExpectedConfigRevision, PublishGroup: req.PublishGroup, PublishCivil: req.PublishCivil, DirectoryOptions: req.DirectoryOptions}
	project, err := repository.NewGormRepository(db).DirectoryDraft(request, id, req.ExpectedProjectionRevision, req.Nodes, req.Bindings, *req.ResourceChanges, opts, c.businessGroupSourceAuthorizer(ctx))
	if err != nil {
		if errors.Is(err, repository.ErrInvalidProjection) {
			err = fmt.Errorf("%w：%s", service.ErrInvalidBusinessGroup, strings.TrimPrefix(err.Error(), repository.ErrInvalidProjection.Error()+": "))
		}
		c.fail(ctx, err)
		return
	}
	ids := make([]uint64, 0, len(project.Channels))
	for _, ch := range project.Channels {
		ids = append(ids, ch.SourceChannelID)
	}
	visible := make(map[uint64]bool, len(ids))
	for batch := range slices.Chunk(ids, 400) {
		var scoped []uint64
		if err := db.Model(&gb.GbChannel{}).Scopes(datascope.VisibilityScopeWithDB(ctx, db, "owner_dept_id", "device_id")).Where("gb_channel.id IN ?", batch).Pluck("gb_channel.id", &scoped).Error; err != nil {
			c.fail(ctx, err)
			return
		}
		for _, key := range scoped {
			visible[key] = true
		}
	}
	published, err := catalog.PublishProjection(request, db, project, &project.Platform)
	if err != nil {
		if errors.Is(err, catalog.ErrInvalidProjection) {
			err = fmt.Errorf("%w：%s", service.ErrInvalidBusinessGroup, strings.TrimPrefix(err.Error(), catalog.ErrInvalidProjection.Error()+": "))
		}
		c.fail(ctx, err)
		return
	}
	rows, skipped := published.PreviewRows(visible, project.Platform.PublishCivil)
	ctx.JSON(http.StatusOK, gin.H{"list": rows, "skipped": skipped})
}
