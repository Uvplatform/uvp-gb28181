package controllers

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	"uvplatform.com/uvp-gb28181/internal/resources"
	"uvplatform.com/uvp-gb28181/internal/upgrade"
)

var resourceMonitor resources.Monitor

func RunResourceMonitor(ctx context.Context) {
	c := &ServiceUpgradeController{}
	src := resources.Source{}
	if c.deployment() == "compose" {
		src.Container = true
		socket := c.updaterSocket()
		src.Host = func(ctx context.Context) *resources.Sample {
			resp, err := upgrade.CallUnix(ctx, socket, upgrade.ProtocolRequest{Protocol: upgrade.UpdaterProtocolVersion, Action: upgrade.ActionResources})
			if err != nil || !resp.OK || resp.Resources == nil || resp.Resources.Scope != "docker-host" || time.Since(time.UnixMilli(resp.Resources.At)) > 3*resources.Interval {
				return nil
			}
			return resp.Resources
		}
	}
	resourceMonitor.Run(ctx, src)
}

func (c *ServiceUpgradeController) Resources(ctx *gin.Context) {
	ctx.Header("Cache-Control", "no-store")
	view := resourceMonitor.View(ctx.Query("network"), ctx.Query("mount"))
	if view.Current != nil && time.Since(time.UnixMilli(view.Current.At)) > 4*resources.Interval {
		view = resources.View{}
	}
	c.Success(ctx, view)
}
