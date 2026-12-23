package controllers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appcontrollers "uvplatform.com/uvp-gb28181/app/gb28181/controllers"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/global/app"
	"uvplatform.com/uvp-gb28181/app/global/consts"
	appmodels "uvplatform.com/uvp-gb28181/app/models"
	"uvplatform.com/uvp-gb28181/app/utils/authoritytx"
)

func newRecordingPlanControllerDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&appmodels.User{}, &gbmodels.GbRecordingPlan{}, &gbmodels.GbRecordingPlanPeriod{},
		&gbmodels.GbRecordingPlanBinding{}, &gbmodels.GbRecordingPlanChannelState{},
		&gbmodels.GbDevice{}, &gbmodels.GbChannel{}, &gbmodels.GbDeviceGrant{}, &authoritytx.Gate{},
	))
	require.NoError(t, db.Create(&authoritytx.Gate{ID: 1}).Error)
	return db
}

func TestRecordingPlanControllerCountsTheSameVisibleBindingsInBothViews(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := newRecordingPlanControllerDB(t)
	require.NoError(t, db.Create(&appmodels.User{BaseModel: appmodels.BaseModel{ID: 7}, Username: "owner", Password: "x", DeptID: 10}).Error)
	plan := gbmodels.GbRecordingPlan{Name: "全天", Status: 1, Version: 1, OwnerDeptID: 10}
	require.NoError(t, db.Create(&plan).Error)
	device := gbmodels.GbDevice{DeviceID: "shared-device", OwnerDeptID: 20}
	require.NoError(t, db.Create(&device).Error)
	require.NoError(t, db.Create(&gbmodels.GbDeviceGrant{DeviceID: device.ID, TargetType: gbmodels.GrantTargetTypeUser, TargetID: 7}).Error)
	channels := []gbmodels.GbChannel{
		{DeviceID: "local-device", ChannelID: "local", OwnerDeptID: 10},
		{DeviceID: device.DeviceID, ChannelID: "shared", OwnerDeptID: 20},
		{DeviceID: "hidden-device", ChannelID: "hidden", OwnerDeptID: 30},
		{DeviceID: "local-device", ChannelID: "withdrawn", OwnerDeptID: 10, RecordingMode: gbmodels.RecordingModeScheduled},
	}
	require.NoError(t, db.Create(&channels).Error)
	require.NoError(t, db.Model(&channels[3]).Update("catalog_present", false).Error)
	for _, id := range []uint{channels[0].ID, channels[1].ID, channels[2].ID, channels[3].ID, 999} {
		require.NoError(t, db.Create(&gbmodels.GbRecordingPlanBinding{PlanID: plan.ID, ChannelID: id, OwnerDeptID: 10, AssignedAt: time.Now()}).Error)
	}

	controller := appcontrollers.NewRecordingPlanController(func() *gorm.DB { return db })
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(consts.BindContextKeyName, &app.Claims{ClaimsUser: app.ClaimsUser{UserID: 7}})
	})
	router.GET("/plans", controller.Page)
	router.GET("/plans/:id/channels", controller.PlanChannels)
	page := httptest.NewRecorder()
	router.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/plans", nil))
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	var ledger struct {
		Data struct {
			List []struct{ ChannelCount int }
		}
	}
	require.NoError(t, json.Unmarshal(page.Body.Bytes(), &ledger))
	require.Len(t, ledger.Data.List, 1)
	require.Equal(t, 3, ledger.Data.List[0].ChannelCount)

	for _, test := range []struct {
		query string
		total int
		codes []string
	}{
		{"?view=assigned", 3, []string{"local", "shared", "withdrawn"}},
		{"", 2, []string{"local", "shared"}},
		{"?view=assigned&keyword=shared", 1, []string{"shared"}},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/plans/1/channels"+test.query, nil))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var result struct {
			Data struct {
				Total int
				List  []struct {
					ChannelCode    string
					CatalogPresent bool
				}
			}
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
		require.Equal(t, test.total, result.Data.Total)
		var codes []string
		for _, row := range result.Data.List {
			codes = append(codes, row.ChannelCode)
			require.Equal(t, row.ChannelCode != "withdrawn", row.CatalogPresent)
		}
		require.Equal(t, test.codes, codes)
	}
}

func TestRecordingPlanControllerRejectsMissingIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := newRecordingPlanControllerDB(t)
	controller := appcontrollers.NewRecordingPlanController(func() *gorm.DB { return db })
	router := gin.New()
	router.GET("/plans", controller.Page)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/plans", nil))

	require.Equal(t, http.StatusUnauthorized, response.Code)
	require.Contains(t, response.Body.String(), "未登录")
}

func TestRecordingPlanControllerScopesPlansToCurrentDepartment(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := newRecordingPlanControllerDB(t)
	require.NoError(t, db.Create(&appmodels.User{BaseModel: appmodels.BaseModel{ID: 7}, Username: "owner", Password: "x", Description: "", DeptID: 10}).Error)
	require.NoError(t, db.Create(&gbmodels.GbRecordingPlan{Name: "本部门", Status: 1, Version: 1, OwnerDeptID: 10}).Error)
	require.NoError(t, db.Create(&gbmodels.GbRecordingPlan{Name: "其他部门", Status: 1, Version: 1, OwnerDeptID: 20}).Error)

	controller := appcontrollers.NewRecordingPlanController(func() *gorm.DB { return db })
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(consts.BindContextKeyName, &app.Claims{ClaimsUser: app.ClaimsUser{UserID: 7}})
	})
	router.GET("/plans", controller.Page)
	router.GET("/plans/:id", controller.Detail)

	page := httptest.NewRecorder()
	router.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/plans?page=1&pageSize=500", nil))
	require.Equal(t, http.StatusOK, page.Code)
	require.Contains(t, page.Body.String(), "本部门")
	require.NotContains(t, page.Body.String(), "其他部门")
	require.Contains(t, page.Body.String(), `"pageSize":100`)

	detail := httptest.NewRecorder()
	router.ServeHTTP(detail, httptest.NewRequest(http.MethodGet, "/plans/2", nil))
	require.Equal(t, http.StatusNotFound, detail.Code)
}
