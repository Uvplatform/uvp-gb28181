//go:build windows

package upgrade

import (
	"context"
	"path/filepath"

	"uvplatform.com/uvp-gb28181/internal/upgrade/resourcebundle"
)

// newStandaloneAdapter selects the standalone deployment strategy for the host.
// Windows cannot use the release-directory + current link model, so the
// registration's own layout drives an in-place swap instead.
func newStandaloneAdapter(registration Registration) DeploymentAdapter {
	return &WindowsStandaloneAdapter{Layout: registration.Standalone, Runner: registeredBusinessRunner(registration), ExternalBackup: registration.DatabaseBackup}
}

func programBackupSize(ctx context.Context, layout RegisteredLayout) (backupFootprint, error) {
	var result backupFootprint
	a := WindowsStandaloneAdapter{Layout: layout}
	paths, err := a.snapshotEntries()
	if err != nil {
		return result, err
	}
	resources, err := resourcebundle.Entries(layout.Root)
	if err != nil {
		return result, err
	}
	for _, name := range append(paths, resources...) {
		n, err := visitBackupTree(ctx, filepath.Join(layout.Root, name), "", false, nil)
		if err != nil {
			return result, err
		}
		if err = result.add(n); err != nil {
			return result, err
		}
	}
	return result, nil
}
