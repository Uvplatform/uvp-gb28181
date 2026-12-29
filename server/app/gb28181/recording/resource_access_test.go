package recording

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/node"
	sys "uvplatform.com/uvp-gb28181/app/models"
)

func TestCatalogResourcePlaybackRechecksChannelRights(t *testing.T) {
	db := newCatalogServiceDB(t)
	require.NoError(t, db.AutoMigrate(&models.GbDevice{}, &sys.User{}, &sys.SysDepartment{}, &resource.Node{}, &resource.Grant{}, &resource.Path{}, &resource.Member{}))
	require.NoError(t, db.Create(&sys.User{BaseModel: sys.BaseModel{ID: 7}, Username: "guest", DeptID: 20, Status: 1}).Error)
	f := catalogFile(201, 10, 1, time.Now(), "camera.mp4")
	require.NoError(t, db.Create(&models.GbDevice{DeviceID: f.DeviceID, OwnerDeptID: 10}).Error)
	ch := models.GbChannel{DeviceID: f.DeviceID, ChannelID: f.ChannelCode, OwnerDeptID: 10}
	require.NoError(t, db.Create(&ch).Error)
	f.ChannelID = ch.ID
	require.NoError(t, db.Create(&f).Error)
	old := catalogFile(202, 11, 1, time.Now(), "previous-owner.mp4")
	old.ChannelID = ch.ID
	require.NoError(t, db.Create(&old).Error)
	signer, err := NewCapabilitySigner([]byte(strings.Repeat("r", 32)), "recording-v1")
	require.NoError(t, err)
	service := NewCatalogService(CatalogServiceConfig{
		Repo: NewGormRepo(db), Nodes: catalogTestNodes{nodes: map[int64]*node.Node{1: {ID: 1, Host: "127.0.0.1", APIPort: 18080, APISecret: "configured", State: node.StateActive}}},
		Signer:          signer,
		ResolveAccess:   func(context.Context, uint) (CatalogAccess, error) { return CatalogAccess{DeptIDs: []uint{20}}, nil },
		CheckPermission: func(context.Context, uint, string, string) (bool, error) { return true, nil },
		NewDownloader:   func(*node.Node) ContentDownloader { t.Fatal("revoked file reached the media server"); return nil },
	})
	ctx := context.Background()
	g := resource.Grant{ID: 1, OwnerDeptID: 10, SourceKind: "channel", SourceID: ch.ID, TargetType: "user", TargetID: 7, Rights: resource.Rights{Live: true}}
	require.NoError(t, db.Create(&g).Error)
	_, err = service.IssueAccess(ctx, 7, 201, CapabilityModePlay)
	require.ErrorIs(t, err, ErrRecordingFileNotFound)
	require.NoError(t, db.Model(&g).Update("allow_record", true).Error)
	page, err := service.ListFiles(ctx, 7, FileQuery{Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	grant, err := service.IssueAccess(ctx, 7, 201, CapabilityModePlay)
	require.NoError(t, err)
	_, err = service.FileDetail(ctx, 7, 202)
	require.ErrorIs(t, err, ErrRecordingFileNotFound)
	_, err = service.DeleteFile(ctx, 7, 201)
	require.ErrorIs(t, err, ErrRecordingFileNotFound)
	_, err = service.downloadableFile(ctx, 7, 201)
	require.ErrorIs(t, err, ErrCatalogAccessRevoked)
	require.NoError(t, db.Delete(&g).Error)
	require.ErrorIs(t, service.StreamContent(ctx, httptest.NewRecorder(), "201", grant.Capability, ""), ErrCatalogAccessRevoked)
}
