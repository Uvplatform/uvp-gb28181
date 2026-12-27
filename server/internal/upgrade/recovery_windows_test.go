//go:build windows

package upgrade

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type recoveryCommandRecorder struct{ actions []string }

func (c *recoveryCommandRecorder) Run(_ context.Context, _ string, args ...string) error {
	c.actions = append(c.actions, args[len(args)-1])
	return nil
}

func TestWindowsRecoveryBeforeBackupRequiresNoProgramSnapshot(t *testing.T) {
	r := recoveryIdentityFixture()
	expect, err := expectedRollbackIdentity(r)
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(expect) }))
	defer srv.Close()
	root := t.TempDir()
	ctl := filepath.Join(root, "custom-control.cmd")
	require.NoError(t, os.WriteFile(ctl, []byte("rem test"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "version.json"), []byte(`{"version":"1.2.14","build_id":"prior"}`), 0600))
	cmd := &recoveryCommandRecorder{}
	a := WindowsStandaloneAdapter{Layout: RegisteredLayout{Root: root, Control: ctl, ReadinessURL: srv.URL + RuntimeIdentityPath}, Runner: cmd, Probe: RuntimeIdentityProbe{Attempts: 1, Timeout: time.Second}}
	for _, phase := range []TaskPhase{PhaseStopping, PhaseBackingUp} {
		r.FailurePhase = phase
		cmd.actions = nil
		require.NoError(t, a.CheckRollbackTarget(r))
		require.NoError(t, a.Rollback(context.Background(), r))
		require.Equal(t, []string{"stop", "start"}, cmd.actions)
	}
	r.FailurePhase = PhaseValidating
	cmd.actions = nil
	require.Error(t, a.CheckRollbackTarget(r))
	require.Error(t, a.Rollback(context.Background(), r))
	require.Empty(t, cmd.actions)
	r.FailurePhase = PhaseStopping
	require.NoError(t, os.WriteFile(filepath.Join(root, "version.json"), []byte(`{"version":"1.2.18","build_id":"newer"}`), 0600))
	require.Error(t, a.CheckRollbackTarget(r))
}

func TestWindowsActivationRetainsOperatorDataUntilCommit(t *testing.T) {
	for _, prefix := range []string{"", "distribution/"} {
		t.Run("archive-"+prefix, func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			ctl := filepath.Join(root, "custom-control.cmd")
			writeTestFile(t, ctl, "rem test", 0600)
			writeTestFile(t, filepath.Join(root, legacyZLMConfigPath), legacyINI, 0600)
			writeTestFile(t, filepath.Join(root, HelperEntryDir, HelperWindowsImage), "old", 0755)
			sidecar := filepath.Join(root, HelperEntryDir, HelperWindowsImage+HelperStagedSuffix)
			writeTestFile(t, sidecar, "committed-before", 0755)
			f := filepath.Join(t.TempDir(), "fixture.tar")
			require.NoError(t, os.WriteFile(f, buildTar(t, map[string][]byte{
				prefix + "vendor/zlm/config.ini":   []byte(shippedINI),
				prefix + "updater/uvp-updater.exe": []byte("upgraded"),
				prefix + "version.json":            []byte("{}"),
			}), 0600))
			r := TaskRecord{TaskID: "aabbccddeeff11223344556677889900", StagingPath: f, Phase: PhaseActivating}
			a := WindowsStandaloneAdapter{Layout: RegisteredLayout{Root: root, Control: ctl}, Runner: &recoveryCommandRecorder{}}
			require.NoError(t, a.Activate(ctx, r))
			require.Equal(t, legacyINI, readTestFile(t, filepath.Join(root, persistentZLMConfigPath)))
			require.Equal(t, "committed-before", readTestFile(t, sidecar))
			_, err := a.SyncHelper(ctx, r)
			require.Error(t, err)
			require.Equal(t, "committed-before", readTestFile(t, sidecar))
			r.Phase, r.Committed = PhaseSucceeded, true
			sync, err := a.SyncHelper(ctx, r)
			require.NoError(t, err)
			require.True(t, sync.Staged)
			require.Equal(t, "upgraded", readTestFile(t, sidecar))
			require.Equal(t, "old", readTestFile(t, filepath.Join(root, HelperEntryDir, HelperWindowsImage)))
		})
	}
}
