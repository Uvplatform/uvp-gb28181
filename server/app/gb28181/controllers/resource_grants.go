package controllers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"uvplatform.com/uvp-gb28181/app/gb28181/grant"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
	"uvplatform.com/uvp-gb28181/app/middleware"
	"uvplatform.com/uvp-gb28181/app/utils/datascope"
)

func (dc *DirectoryController) ResourceGrants(c *gin.Context) {
	db := dc.db()
	if db == nil {
		dc.Fail(c, "DB 未就绪", nil, http.StatusServiceUnavailable)
		return
	}
	db = db.WithContext(c.Request.Context())
	a, err := resourceAccess(c, db)
	if err != nil {
		dc.Fail(c, "没有读取授权的权限", err, http.StatusForbidden)
		return
	}
	rows, err := resource.ListGrants(db, a)
	if err != nil {
		dc.Fail(c, "读取资源授权失败", err, http.StatusBadRequest)
		return
	}
	dc.Success(c, gin.H{"list": rows})
}

func (dc *DirectoryController) ApplyResourceGrants(c *gin.Context) {
	var in resource.GrantChange
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Targets) > 100 {
		dc.Fail(c, "授权参数不正确", err, http.StatusBadRequest)
		return
	}
	dc.mutation(c, func(tx *gorm.DB, a resource.Access) (any, error) {
		if len(in.Revoke) == 0 {
			values := make([]grant.ApplyTarget, len(in.Targets))
			for i, t := range in.Targets {
				values[i] = grant.ApplyTarget{Type: t.Type, ID: t.ID}
			}
			targets, err := grant.ValidateTargets(tx, values, datascope.OwnerDeptAccess{FullAccess: a.All, DeptIDs: a.Departments})
			if err != nil {
				return nil, err
			}
			in.Targets = nil
			for _, t := range targets {
				in.Targets = append(in.Targets, resource.Target{Type: t.Type, ID: t.ID})
			}
		}
		changed, err := resource.ApplyGrants(tx, a, in)
		if err == nil {
			middleware.MarkSensitiveOperation(c, map[string]any{"module": "资源授权", "sourceKind": in.SourceKind, "sources": in.Sources, "targets": in.Targets, "rights": in.Rights, "revoke": in.Revoke, "changed": changed})
		}
		return gin.H{"changed": changed}, err
	})
}
