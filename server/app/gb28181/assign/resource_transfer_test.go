package assign

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	gb "uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
)

func TestTransferPurgesResourceMembershipsAndFixedGrantsAtomically(t *testing.T) {
	db := newAssignTestDB(t)
	device := seedAssignedDeviceWithCode(t, db, "37010200001110000001")
	var ch gb.GbChannel
	require.NoError(t, db.Where("device_id=?", device.DeviceID).First(&ch).Error)
	require.NoError(t, db.AutoMigrate(&resource.Member{}, &resource.Grant{}))
	for i, source := range []struct {
		kind string
		id   uint
	}{{resource.Device, device.ID}, {resource.Channel, ch.ID}, {resource.Folder, 11}, {resource.Device, 111}} {
		if source.kind != resource.Folder {
			require.NoError(t, db.Create(&resource.Member{NodeID: 11, OwnerDeptID: 1, Dimension: "area", TargetKind: source.kind, TargetID: source.id, CreatedBy: 1}).Error)
		}
		require.NoError(t, db.Create(&resource.Grant{ID: uint(i + 1), OwnerDeptID: 1, SourceKind: source.kind, SourceID: source.id, TargetType: "user", TargetID: 9, Rights: resource.Rights{Live: true}}).Error)
	}
	service := newTestAssignService(db, validatorVisibleDept1)
	move := func() error { return service.AssignOne(context.Background(), device.ID, 2, []uint{1}, true) }
	check := func(members, grants int64) {
		t.Helper()
		var count int64
		require.NoError(t, db.Model(&resource.Member{}).Count(&count).Error)
		require.Equal(t, members, count)
		require.NoError(t, db.Model(&resource.Grant{}).Count(&count).Error)
		require.Equal(t, grants, count)
	}
	// Fail after the purge to prove old membership and rights are rolled back.
	require.NoError(t, db.Exec("CREATE TRIGGER prevent_transfer BEFORE UPDATE OF owner_dept_id ON gb_channel BEGIN SELECT RAISE(ABORT,'blocked'); END").Error)
	require.Error(t, move())
	check(3, 4)
	require.NoError(t, db.Exec("DROP TRIGGER prevent_transfer").Error)
	require.NoError(t, move())
	check(1, 2)
	var remaining []uint
	require.NoError(t, db.Model(&resource.Grant{}).Order("id").Pluck("id", &remaining).Error)
	require.Equal(t, []uint{3, 4}, remaining)
}
