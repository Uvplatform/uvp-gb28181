package controllers

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"uvplatform.com/uvp-gb28181/app/models"
)

func TestRoleMenuIntegrity(t *testing.T) {
	f := newShareRevocationAcceptance(t, false, 1)
	require.NoError(t, f.db.Create(&models.SysRoleMenu{RoleID: 3, MenuID: 140419}).Error)
	r := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(r)
	c.Request = httptest.NewRequest("GET", "/sysRole/getUserPermission/3", nil)
	c.Params = gin.Params{{Key: "roleId", Value: "3"}}
	f.role.GetUserPermission(c)
	var res struct{ Data struct{ List []uint } }
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &res))
	require.Equal(t, []uint{20}, res.Data.List)
	f.call(t, f.role.AddRoleMenu, gin.H{"roleId": 3, "menuId": res.Data.List})
	f.call(t, f.role.AddRoleMenu, gin.H{"roleId": 3, "menuId": []uint{21}})
	f.call(t, f.menu.BatchDelete, gin.H{"menuIds": []uint{20}})
	var count int64
	require.NoError(t, f.db.Model(&models.SysMenuApi{}).Where("menu_id=20").Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, f.db.Model(&models.SysApi{}).Where("id IN (50,51)").Count(&count).Error)
	require.EqualValues(t, 2, count)
}
