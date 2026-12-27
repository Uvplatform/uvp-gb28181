package controllers

import (
	"net/http"
	"strconv"
	"sync/atomic"

	"github.com/gin-gonic/gin"
	"uvplatform.com/uvp-gb28181/app/gb28181/recording"
	"uvplatform.com/uvp-gb28181/app/middleware"
	"uvplatform.com/uvp-gb28181/app/utils/datascope"
)

var storageRuntime atomic.Pointer[recording.Storage]

func SetStorage(s *recording.Storage) { storageRuntime.Store(s) }

// The resource inventory, storage credentials and migration queue span departments.
// Require both route authorization and unrestricted data scope, even for reads.
func (c *RecordingPlanController) Storage(op string) gin.HandlerFunc {
	return func(g *gin.Context) {
		if op == "test" || op == "pools" {
			middleware.MarkSensitiveOperation(g, map[string]any{"operation": "storage." + op})
		}
		s := storageRuntime.Load()
		if s == nil {
			c.failure(g, http.StatusServiceUnavailable, "存储管理尚未启动")
			return
		}
		dept, user, ok := c.identity(g)
		if !ok {
			return
		}
		ctx := g.Request.Context()
		access, e := datascope.ResolveOwnerDeptAccessByUserID(ctx, c.dbFunc(), user)
		if e != nil || !access.FullAccess {
			c.failure(g, 403, "存储管理需要全部数据范围")
			return
		}
		g.Request.Body = http.MaxBytesReader(g.Writer, g.Request.Body, 128<<10)
		invalid := func() { c.failure(g, 400, "参数无效") }
		var data any
		switch op {
		case "overview":
			data, e = s.Overview(ctx, dept)
		case "jobs":
			page, _ := strconv.Atoi(g.Query("page"))
			size, _ := strconv.Atoi(g.Query("pageSize"))
			offset, _ := strconv.Atoi(g.Query("offset"))
			pool, _ := strconv.ParseUint(g.Query("pool"), 10, 64)
			rows, total, err := s.Jobs(ctx, recording.StorageJobQuery{
				Page: page, PageSize: size, Offset: offset, Pool: pool,
				State: g.Query("state"), Keyword: g.Query("keyword"), Ack: g.Query("ack"),
			})
			data = gin.H{"rows": rows, "total": total}
			e = err
		case "pools", "test":
			var in recording.PoolInput
			if g.ShouldBindJSON(&in) != nil {
				invalid()
				return
			}
			data, e = s.SavePool(ctx, in, op == "test")
		case "policies":
			var in recording.Policy
			if g.ShouldBindJSON(&in) != nil {
				invalid()
				return
			}
			data, e = s.SavePolicy(ctx, in)
		case "bindings":
			var in []recording.PlanStorage
			if g.ShouldBindJSON(&in) != nil {
				invalid()
				return
			}
			e = s.Bind(ctx, dept, in)
		case "actions":
			var in struct {
				ID     string `json:"id"`
				Action string `json:"action"`
			}
			if g.ShouldBindJSON(&in) != nil {
				invalid()
				return
			}
			id, err := strconv.ParseUint(in.ID, 10, 64)
			if err != nil || id == 0 {
				invalid()
				return
			}
			e = s.Action(ctx, id, in.Action)
		default:
			invalid()
			return
		}
		if e != nil {
			if op == "overview" || op == "jobs" || op == "bindings" {
				c.failure(g, 500, "存储数据读写失败，请检查权限、计划或数据库")
				return
			}
			c.failure(g, 400, e.Error())
			return
		}
		c.success(g, data)
	}
}
