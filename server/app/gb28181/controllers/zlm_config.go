package controllers

import (
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"uvplatform.com/uvp-gb28181/app/controllers"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/service"
)

// ZLMConfigController ZLM 节点配置查询 + 下发(M1)
type ZLMConfigController struct {
	controllers.Common
	svc *service.ConfigService
}

func NewZLMConfigController(svc *service.ConfigService) *ZLMConfigController {
	return &ZLMConfigController{svc: svc}
}

// Get GET /api/gb28181/zlm/nodes/:id/config
func (zc *ZLMConfigController) Get(c *gin.Context) {
	markManagementAudit(c, "config.read", 0, nil, "", "", "requested")
	id, err := zc.parseID(c)
	if err != nil {
		markManagementAudit(c, "config.read", 0, nil, "", "", "failed")
		zc.FailAndAbort(c, "节点 ID 非法", err)
		return
	}
	markManagementAudit(c, "config.read", id, nil, "", "", "requested")
	groups, err := zc.svc.GetGrouped(c.Request.Context(), id)
	if err != nil {
		markManagementAudit(c, "config.read", id, nil, "", "", "failed")
		if errors.Is(err, service.ErrNodeNotFound) {
			zc.FailAndAbort(c, "节点不存在", err)
			return
		}
		zc.FailAndAbort(c, "获取节点配置失败", err)
		return
	}
	markManagementAudit(c, "config.read", id, nil, "", "", "success")
	zc.Success(c, gin.H{"groups": groups})
}

// Update PUT /api/gb28181/zlm/nodes/:id/config
func (zc *ZLMConfigController) Update(c *gin.Context) {
	markManagementAudit(c, "config.update", 0, nil, "", "", "requested")
	id, err := zc.parseID(c)
	if err != nil {
		markManagementAudit(c, "config.update", 0, nil, "", "", "failed")
		zc.FailAndAbort(c, "节点 ID 非法", err)
		return
	}
	markManagementAudit(c, "config.update", id, nil, "", "", "requested")
	var req service.UpdateConfigReq
	if err := c.ShouldBindJSON(&req); err != nil {
		markManagementAudit(c, "config.update", id, nil, "", "", "failed")
		zc.FailAndAbort(c, "请求参数非法", err)
		return
	}
	action := "config.update"
	if req.CheckPath != nil {
		action = "config.check_path"
	}
	resp, err := zc.svc.Update(c.Request.Context(), id, req)
	if err != nil {
		markManagementAudit(c, action, id, nil, "", "", "failed")
		if errors.Is(err, service.ErrNodeNotFound) {
			zc.FailAndAbort(c, "节点不存在", err)
			return
		}
		if errors.Is(err, service.ErrInvalidConfigValue) ||
			errors.Is(err, service.ErrDirCheckUnsupported) ||
			errors.Is(err, service.ErrDirCheckFailed) {
			message := err.Error()
			if cause := errors.Unwrap(err); cause != nil {
				message = strings.TrimPrefix(message, cause.Error()+": ")
			}
			zc.FailAndAbort(c, message, err)
			return
		}
		if req.Changes["protocol.mp4_save_path"] != "" || req.Changes["api.snapRoot"] != "" {
			switch {
			case errors.Is(err, service.ErrConfigReadbackMismatch), errors.Is(err, service.ErrConfigReadbackFailed):
				zc.FailAndAbort(c, "目录检查失败：配置已下发，但尚未确认目录及下载范围，请刷新查看实际配置", err)
				return
			case errors.Is(err, service.ErrConfigSetFailed):
				zc.FailAndAbort(c, "目录检查失败：节点未确认保存，请检查录像与抓图目录是否独立、配置目录写权限及剩余空间", err)
				return
			}
		}
		zc.FailAndAbort(c, "下发配置失败", err)
		return
	}
	markManagementAudit(c, action, id, nil, "", "", "success")
	zc.Success(c, resp)
}

// TestConnection POST /api/gb28181/zlm/nodes/:id/config/test-connection
func (zc *ZLMConfigController) TestConnection(c *gin.Context) {
	markManagementAudit(c, "config.test_connection", 0, nil, "", "", "requested")
	id, err := zc.parseID(c)
	if err != nil {
		markManagementAudit(c, "config.test_connection", 0, nil, "", "", "failed")
		zc.FailAndAbort(c, "节点 ID 非法", err)
		return
	}
	markManagementAudit(c, "config.test_connection", id, nil, "", "", "requested")
	res, err := zc.svc.TestConnection(c.Request.Context(), id)
	if err != nil {
		markManagementAudit(c, "config.test_connection", id, nil, "", "", "failed")
		if errors.Is(err, service.ErrNodeNotFound) {
			zc.FailAndAbort(c, "节点不存在", err)
			return
		}
		zc.FailAndAbort(c, "探测失败", err)
		return
	}
	markManagementAudit(c, "config.test_connection", id, nil, "", "", "success")
	zc.Success(c, res)
}

func (zc *ZLMConfigController) parseID(c *gin.Context) (int64, error) {
	return strconv.ParseInt(c.Param("id"), 10, 64)
}
