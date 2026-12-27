package casbinhelper

import (
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
	"uvplatform.com/uvp-gb28181/app/global/app"
	"uvplatform.com/uvp-gb28181/app/global/consts"
)

func TestResourceStatusReadPermission(t *testing.T) {
	installCasbinObserver(t)
	old := app.ConfigYml
	app.ConfigYml = staticCasbinConfig{}
	t.Cleanup(func() { app.ConfigYml = old })
	helper := setupTestCasbin(t)
	require.NoError(t, helper.AddRolesForUserByID(17, []uint{3}, ""))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		claims := &app.Claims{}
		claims.UserID = 17
		c.Set(consts.BindContextKeyName, claims)
	}, helper.CasbinMiddleware())
	router.GET("/api/system/resources", func(c *gin.Context) { c.Status(204) })
	check := func() int {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/api/system/resources?mount=/", nil))
		return w.Code
	}
	require.Equal(t, 403, check())
	require.NoError(t, helper.AddPolicyForRole(3, "/api/system/upgrade/status", "GET", ""))
	require.Equal(t, 204, check())
}
