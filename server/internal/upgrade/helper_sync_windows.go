//go:build windows

package upgrade

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// SyncHelper reports the staged helper on Windows instead of restarting it.
//
// Windows locks a running image, so the swap has to happen while the helper is
// down. The control script already does exactly that at the top of its
// Start-Updater (Install-UpdaterImage), which runs on every service start — the
// next restart therefore publishes the new helper with no extra risk here.
func (a *WindowsStandaloneAdapter) SyncHelper(ctx context.Context, record TaskRecord) (HelperSyncResult, error) {
	if err := a.Layout.validate(); err != nil {
		return HelperSyncResult{}, err
	}
	if strings.TrimSpace(a.Layout.Control) == "" {
		return HelperSyncResult{}, errors.New("standalone control path is not registered")
	}
	if !record.Committed || record.Phase != PhaseSucceeded || !validTaskID(record.TaskID) {
		return HelperSyncResult{}, errors.New("cannot publish helper for an uncommitted release")
	}
	// Activate moves program entries out of the candidate, leaving updater
	// in place. A flat archive may now have only the updater directory left.
	candidate := filepath.Join(a.Layout.State, "candidate", record.TaskID)
	if _, err := os.Lstat(filepath.Join(candidate, HelperEntryDir)); errors.Is(err, os.ErrNotExist) {
		candidate, err = extractedPackageRoot(candidate)
		if err != nil {
			return HelperSyncResult{}, err
		}
	} else if err != nil {
		return HelperSyncResult{}, err
	}
	changed, err := stageHelperImage(candidate, a.Layout.Root, HelperWindowsImage)
	if err != nil || !changed {
		return HelperSyncResult{}, err
	}
	return HelperSyncResult{Staged: true, Reason: "control script swaps the helper on the next start"}, nil
}
