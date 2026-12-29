package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestManualRollbackRejectsPreStopFailureEvenAfterLaterSuccess(t *testing.T) {
	ctx := context.Background()
	store, first := prepareWorkflowTask(t)
	gate, err := OpenGateStore(filepath.Join(t.TempDir(), "gate.json"))
	require.NoError(t, err)
	adapter := &fakeWorkflowAdapter{previous: "original"}
	workflow := &WorkflowExecutor{Store: store, Adapter: adapter, Gate: gate, Prepare: func(context.Context, TaskRecord) error { return errors.New("no space") }}
	require.ErrorContains(t, workflow.Apply(ctx, first), "no space")
	first, err = store.Get(first.TaskID)
	require.NoError(t, err)
	require.Equal(t, PhaseFailed, first.Phase)
	require.Equal(t, PhaseStopping, first.FailurePhase)
	require.Empty(t, adapter.steps)
	srv := UnixServer{Store: store, Gate: gate, Executor: workflow}
	for _, afterSuccess := range []bool{false, true} {
		if afterSuccess {
			second, err := store.Submit(TaskRequest{IdempotencyKey: "later", Actor: "admin", TargetDigest: strings.Repeat("b", 64)})
			require.NoError(t, err)
			for _, phase := range []TaskPhase{PhaseVerifying, PhasePreparing, PhaseAwaitingConfirmation, PhaseStopping} {
				require.NoError(t, store.MarkPhase(second.TaskID, phase))
			}
			second, err = store.Get(second.TaskID)
			require.NoError(t, err)
			workflow.Prepare = nil
			require.NoError(t, workflow.Apply(ctx, second))
			adapter.steps = nil
		}
		require.Error(t, workflow.Rollback(ctx, first))
		require.False(t, srv.dispatch(ctx, rollbackRequest(first)).OK)
		require.Empty(t, adapter.steps)
		state, err := gate.Load()
		require.NoError(t, err)
		require.Equal(t, GateNormal, state.Mode)
	}
}

func TestManualRecoveryRequiresMatchingGateAndAllowsRetry(t *testing.T) {
	ctx := context.Background()
	store, r := prepareWorkflowTask(t)
	gate, err := OpenGateStore(filepath.Join(t.TempDir(), "gate.json"))
	require.NoError(t, err)
	adapter := &fakeWorkflowAdapter{failAt: "stop", rollbackErr: errors.New("startup failed")}
	workflow := &WorkflowExecutor{Store: store, Adapter: adapter, Gate: gate}
	require.Error(t, workflow.Apply(ctx, r))
	r, err = store.Get(r.TaskID)
	require.NoError(t, err)
	require.Equal(t, PhaseRecoveryRequired, r.Phase)
	original, err := gate.Load()
	require.NoError(t, err)
	adapter.steps = nil
	adapter.rollbackErr = nil
	for _, bad := range []GateState{{Mode: GateNormal}, {Mode: GateRecovery, TaskID: strings.Repeat("e", 32), Reason: "other"}} {
		require.NoError(t, gate.Save(bad))
		require.Error(t, workflow.Rollback(ctx, r))
		require.Empty(t, adapter.steps)
		state, err := gate.Load()
		require.NoError(t, err)
		require.Equal(t, bad.Mode, state.Mode)
		require.Equal(t, bad.TaskID, state.TaskID)
	}
	require.NoError(t, gate.Save(original))
	require.NoError(t, workflow.Rollback(ctx, r))
	require.Equal(t, []string{"rollback"}, adapter.steps)
}

type delayedManifestTransport struct{ entered chan struct{} }

func (delay delayedManifestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	select {
	case delay.entered <- struct{}{}:
	default:
	}
	<-r.Context().Done()
	return nil, r.Context().Err()
}
func TestPreparationRequestTimeoutReleasesSlot(t *testing.T) {
	fx := newControlFixture(t)
	fx.service.HTTPClient = &http.Client{Timeout: 20 * time.Millisecond, Transport: delayedManifestTransport{}}
	fx.service.ReleaseSource = "https://updates.example.test/channels/stable/manifest.json"
	req := TaskRequest{Actor: "admin", IdempotencyKey: "one", TargetDigest: strings.Repeat("c", 64)}
	record, err := fx.store.Submit(req)
	require.NoError(t, err)
	fx.service.prepareCreatedTask(context.Background(), record.TaskID)
	record, err = fx.store.Get(record.TaskID)
	require.NoError(t, err)
	require.Equal(t, PhaseFailed, record.Phase)
	require.NotEmpty(t, record.Error)
	req.IdempotencyKey = "two"
	_, err = fx.store.Submit(req)
	require.NoError(t, err)
}

func TestCancelInterruptsInFlightPreparation(t *testing.T) {
	fx := newControlFixture(t)
	entered := make(chan struct{}, 1)
	fx.service.HTTPClient = &http.Client{Timeout: 5 * time.Second, Transport: delayedManifestTransport{entered}}
	fx.service.ReleaseSource = "https://updates.example.test/channels/stable/manifest.json"
	record, err := fx.store.Submit(TaskRequest{Actor: "admin", IdempotencyKey: "one", TargetDigest: strings.Repeat("c", 64)})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); fx.service.prepareCreatedTask(ctx, record.TaskID) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("fetch did not begin")
	}
	srv := UnixServer{Store: fx.store, Control: fx.service, Executor: &WorkflowExecutor{}}
	result := srv.dispatch(ctx, ProtocolRequest{Protocol: UpdaterProtocolVersion, Action: ActionCancel, TaskID: record.TaskID})
	require.True(t, result.OK, result.Error)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancel left download running")
	}
}

func TestStatusDoesNotRunInstallationPreflight(t *testing.T) {
	fx := newControlFixture(t)
	fx.service.Preflight = func(context.Context) (PreflightSnapshot, error) {
		t.Error("a status request started the database preflight")
		return PreflightSnapshot{}, nil
	}
	_, err := fx.service.Status(context.Background())
	require.NoError(t, err)
}

func recoveryIdentityFixture() TaskRecord {
	return TaskRecord{TaskID: strings.Repeat("a", 32), Phase: PhaseRecoveryRequired, FailurePhase: PhaseValidating, PreviousTargetCaptured: true, Version: "1.2.15", BuildID: "new", Preflight: &PreflightSnapshot{CurrentVersion: "1.2.14", CurrentBuildID: "prior", DatabaseDialect: "sqlite", MigrationDigest: strings.Repeat("5", 64)}}
}

func TestRecoveryRejectsIndependentlyReplacedInstallation(t *testing.T) {
	r := recoveryIdentityFixture()
	root := t.TempDir()
	a := &StandaloneAdapter{Layout: RegisteredLayout{Root: root}}
	write := func(version, build string) {
		data, err := json.Marshal(ReleaseIdentity{Version: version, BuildID: build})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(root, "version.json"), data, 0600))
	}
	write(r.Preflight.CurrentVersion, r.Preflight.CurrentBuildID)
	require.NoError(t, a.CheckRollbackTarget(r))
	write(r.Preflight.CurrentVersion, "another-build")
	require.Error(t, a.CheckRollbackTarget(r))
	write("1.2.20", r.Preflight.CurrentBuildID)
	require.Error(t, a.CheckRollbackTarget(r))
	r.PreviousTargetCaptured = false
	require.Error(t, a.CheckRollbackTarget(r))
}

func TestStatusReadsInstalledReleaseWithoutDatabase(t *testing.T) {
	root := t.TempDir()
	get := RegisteredRelease(Registration{Deployment: "standalone", Standalone: RegisteredLayout{Root: root}})
	_, err := get()
	require.Error(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "version.json"), []byte(`{"name":"uvp","version":"1.2.14","build_id":"existing"}`), 0600))
	got, err := get()
	require.NoError(t, err)
	require.Equal(t, ReleaseIdentity{Version: "1.2.14", BuildID: "existing"}, got)
}

func TestCreateTaskFindsAcceptedRequestBeforeRepeatingPreflight(t *testing.T) {
	fx := newControlFixture(t)
	req := ControlCreateTaskRequest{Actor: "admin", IdempotencyKey: "lost-reply", TargetDigest: strings.Repeat("b", 64)}
	old, err := fx.store.Submit(TaskRequest(req))
	require.NoError(t, err)
	fx.service.Preflight = func(context.Context) (PreflightSnapshot, error) {
		t.Fatal("replayed preflight")
		return PreflightSnapshot{}, nil
	}
	same, err := fx.service.CreateTask(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, old.TaskID, same.TaskID)
	req.Actor = "other"
	_, err = fx.service.CreateTask(context.Background(), req)
	require.ErrorIs(t, err, ErrIdempotencyConflict)
	req.Actor = "admin"
	req.TargetDigest = strings.Repeat("d", 64)
	_, err = fx.service.CreateTask(context.Background(), req)
	require.ErrorIs(t, err, ErrIdempotencyConflict)
}

func TestCancellationAndPreparationFailureRemainDistinct(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		fx := newControlFixture(t)
		task, err := fx.store.Submit(TaskRequest{Actor: "admin", IdempotencyKey: "test", TargetDigest: strings.Repeat("b", 64)})
		require.NoError(t, err)
		if cancel {
			require.NoError(t, fx.store.Cancel(task.TaskID))
		}
		fx.service.failPendingTask(task.TaskID, errors.New("download timed out"))
		r, err := fx.store.Get(task.TaskID)
		require.NoError(t, err)
		require.Equal(t, PhaseFailed, r.Phase)
		require.False(t, CanRequestRollback(r))
		if cancel {
			require.Equal(t, TaskPhase("cancelled"), r.ReportedPhase())
			require.Empty(t, r.FailurePhase)
		} else {
			require.Equal(t, PhaseFailed, r.ReportedPhase())
			require.Equal(t, PhaseFetching, r.FailurePhase)
			require.Contains(t, r.Error, "download timed out")
		}
		_, err = fx.store.Submit(TaskRequest{Actor: "admin", IdempotencyKey: "next", TargetDigest: strings.Repeat("c", 64)})
		require.NoError(t, err)
	}
}

func TestSlowTaskWriteDoesNotLoseTerminalTransition(t *testing.T) {
	fx := newControlFixture(t)
	record, err := fx.store.Submit(TaskRequest{IdempotencyKey: "slow", Actor: "admin", TargetDigest: strings.Repeat("a", 64)})
	require.NoError(t, err)
	lock, err := acquireUpgradeLock(filepath.Join(fx.store.root, "upgrade.lock"))
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- fx.store.FailPreparation(record.TaskID, errors.New("out of space")) }()
	time.Sleep(450 * time.Millisecond)
	require.NoError(t, lock.Close())
	require.NoError(t, <-done)
	result, err := fx.store.Get(record.TaskID)
	require.NoError(t, err)
	require.Equal(t, PhaseFailed, result.Phase)
}

func TestCapacityFailureBeforeConfirmationReleasesSlot(t *testing.T) {
	ctx := context.Background()
	fx := newControlFixture(t)
	_, archive, digest := controlSignedArchive(t, fx.private, fx.target, "1.2.0")
	token := strings.Repeat("b", 32)
	require.NoError(t, os.WriteFile(filepath.Join(fx.inbox, token), archive, 0600))
	staged, err := fx.service.Import(ctx, token)
	require.NoError(t, err)
	req := TaskRequest{IdempotencyKey: "full", Actor: "admin", TargetDigest: digest}
	task, err := fx.store.Submit(req)
	require.NoError(t, err)
	var seen TaskRecord
	fx.service.CheckPrerequisites = func(_ context.Context, r TaskRecord) error {
		seen = r
		return errors.New("insufficient disk space")
	}
	fx.service.prepareCreatedTask(ctx, task.TaskID)
	require.Equal(t, PhasePreparing, seen.Phase)
	require.Equal(t, staged.Path, seen.StagingPath)
	require.Equal(t, digest, seen.TargetDigest)
	failed, err := fx.store.Get(task.TaskID)
	require.NoError(t, err)
	require.Equal(t, PhaseFailed, failed.Phase)
	require.Contains(t, failed.Error, "insufficient disk space")
	require.False(t, CanRequestRollback(failed))
	require.Equal(t, PhasePreparing, failed.FailurePhase)
	req.IdempotencyKey = "more-space"
	retry, err := fx.store.Submit(req)
	require.NoError(t, err)
	fx.service.CheckPrerequisites = func(context.Context, TaskRecord) error { return nil }
	fx.service.prepareCreatedTask(ctx, retry.TaskID)
	ready, err := fx.store.Get(retry.TaskID)
	require.NoError(t, err)
	require.Equal(t, PhaseAwaitingConfirmation, ready.Phase)
}

func TestBackupPrerequisitesBlockConfirmationAndAreRecheckedAtApply(t *testing.T) {
	for _, tc := range []struct {
		dialect, tool string
		port          int
	}{{"mysql", "mysqldump", 3306}, {"postgresql", "pg_dump", 5432}} {
		t.Run(tc.dialect, func(t *testing.T) {
			ctx := context.Background()
			fx := newControlFixture(t)
			snapshot, err := fx.service.Preflight(ctx)
			require.NoError(t, err)
			snapshot.DatabaseDialect = tc.dialect
			fx.service.Preflight = func(context.Context) (PreflightSnapshot, error) { return snapshot, nil }
			_, archive, digest := controlSignedArchive(t, fx.private, fx.target, "1.2.0")
			token := strings.Repeat("a", 32)
			require.NoError(t, os.WriteFile(filepath.Join(fx.inbox, token), archive, 0600))
			_, err = fx.service.Import(ctx, token)
			require.NoError(t, err)
			root := t.TempDir()
			backup := &ExternalBackupRegistration{Dialect: tc.dialect, Host: "db", Port: tc.port, Database: "uvp", User: "backup", PasswordEnv: "UVP_TEST_DB_PASSWORD", MaxBackupBytes: 1 << 20}
			writeBackupConfig(t, root, backup, "")
			adapter := &StandaloneAdapter{
				Layout:         RegisteredLayout{Root: root, State: filepath.Join(root, "state"), Control: filepath.Join(root, "ctl")},
				ExternalBackup: backup,
			}
			gate, err := OpenGateStore(filepath.Join(root, "gate.json"))
			require.NoError(t, err)
			workflow := &WorkflowExecutor{Store: fx.store, Adapter: adapter, Gate: gate}
			fx.service.CheckPrerequisites = workflow.CheckPrerequisites
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			t.Setenv(backup.PasswordEnv, "")
			prepare := func(key string) TaskRecord {
				t.Helper()
				task, err := fx.store.Submit(TaskRequest{IdempotencyKey: key, Actor: "admin", TargetDigest: digest})
				require.NoError(t, err)
				fx.service.prepareCreatedTask(ctx, task.TaskID)
				task, err = fx.store.Get(task.TaskID)
				require.NoError(t, err)
				return task
			}
			missing := prepare("no-password")
			require.Equal(t, PhaseFailed, missing.Phase)
			require.Equal(t, PhasePreparing, missing.FailurePhase)
			require.Contains(t, missing.Error, backup.PasswordEnv)
			require.Contains(t, missing.Error, "未停服")
			t.Setenv(backup.PasswordEnv, "test-only-not-in-diagnostics")
			unavailable := prepare("no-tool")
			require.Equal(t, PhaseFailed, unavailable.Phase)
			require.Equal(t, PhasePreparing, unavailable.FailurePhase)
			require.Contains(t, unavailable.Error, tc.tool)
			require.NotContains(t, unavailable.Error, os.Getenv(backup.PasswordEnv))
			// Finding a file on PATH does not prove it can run or authenticate.
			tool := filepath.Join(bin, tc.tool)
			if runtime.GOOS == "windows" {
				tool += ".exe"
			}
			require.NoError(t, os.WriteFile(tool, nil, 0700))
			broken := prepare("broken-tool")
			require.Equal(t, PhaseFailed, broken.Phase)
			require.Contains(t, broken.Error, tc.tool)
			require.NotContains(t, broken.Error, os.Getenv(backup.PasswordEnv))
			t.Setenv(backup.PasswordEnv, "")
			writeBackupConfig(t, root, backup, "config-only-password")
			runner := &fakeExternalBackupRunner{}
			adapter.BackupRunner = runner
			ready := prepare("ready")
			require.Equal(t, PhaseAwaitingConfirmation, ready.Phase, ready.Error)
			require.NoDirExists(t, filepath.Join(root, "state", "prepared-backups"))
			require.Equal(t, 1, runner.probes)
			runner.probeErr = errors.New("client diagnostic config-only-password")
			require.NoError(t, fx.store.MarkPhase(ready.TaskID, PhaseStopping))
			ready, err = fx.store.Get(ready.TaskID)
			require.NoError(t, err)
			require.ErrorContains(t, workflow.Apply(ctx, ready), tc.tool)
			require.Equal(t, 2, runner.probes)
			require.Zero(t, runner.calls)
			failed, err := fx.store.Get(ready.TaskID)
			require.NoError(t, err)
			require.NotContains(t, failed.Error, "config-only-password")
			state, err := gate.Load()
			require.NoError(t, err)
			require.Equal(t, GateNormal, state.Mode)
			require.NoDirExists(t, filepath.Join(root, "state", "prepared-backups"))
		})
	}
}

func TestReplayingCancelledOutcomePreservesLatestTask(t *testing.T) {
	fx := newControlFixture(t)
	first, err := fx.store.Submit(TaskRequest{IdempotencyKey: "first", Actor: "admin", TargetDigest: strings.Repeat("a", 64)})
	require.NoError(t, err)
	require.NoError(t, fx.store.Cancel(first.TaskID))
	first, err = fx.store.Get(first.TaskID)
	require.NoError(t, err)
	next, err := fx.store.Submit(TaskRequest{IdempotencyKey: "next", Actor: "admin", TargetDigest: strings.Repeat("b", 64)})
	require.NoError(t, err)
	require.NoError(t, fx.store.FailPreparation(next.TaskID, errors.New("insufficient disk space")))
	events := &schedulerEvents{}
	w := WorkflowExecutor{Store: fx.store, Adapter: &fakeWorkflowAdapter{}, Events: events}
	require.NoError(t, w.emitOutcome(context.Background(), first))
	require.Len(t, events.events, 1)
	require.Equal(t, "cancelled", events.events[0].Event)
	after, err := fx.store.Get(first.TaskID)
	require.NoError(t, err)
	require.Equal(t, first.UpdatedAt, after.UpdatedAt)
	require.Equal(t, PhaseFailed, after.OutcomeReported)
	s, err := fx.service.Status(context.Background())
	require.NoError(t, err)
	require.Equal(t, next.TaskID, s.Tasks[0].TaskID)
	require.Equal(t, "insufficient disk space", s.Tasks[0].Error)
}

func TestTaskHistoryOrdersFractionalSecondsByTime(t *testing.T) {
	r := []TaskRecord{{TaskID: "whole", UpdatedAt: "2026-12-27T03:00:00Z"}, {TaskID: "early", UpdatedAt: "2026-12-27T03:00:00.1Z"}, {TaskID: "later", UpdatedAt: "2026-12-27T03:00:00.123Z"}}
	got := RecentTaskSummaries(r, 2)
	require.Equal(t, "later", got[0].TaskID)
	require.Equal(t, "early", got[1].TaskID)
}

func TestHistoryOutOfRangePageReturnsEmptySlice(t *testing.T) {
	records := []TaskRecord{{TaskID: "a"}, {TaskID: "b"}, {TaskID: "c"}}
	for _, page := range []int{3, int(^uint(0) >> 1)} {
		rows, total := PageTasks(records, page, 2)
		require.Equal(t, len(records), total)
		require.NotNil(t, rows)
		require.Empty(t, rows)
	}
	rows, total := PageTasks(records, 2, 2)
	require.Equal(t, 3, total)
	require.Equal(t, records[2:], rows)
}

func TestLiveProgressReportsOperatorCancellation(t *testing.T) {
	fx := newControlFixture(t)
	root := filepath.Join(t.TempDir(), "progress")
	p, err := fx.store.EnableProgress(root)
	require.NoError(t, err)
	record, err := fx.store.Submit(TaskRequest{IdempotencyKey: "cancel-progress", Actor: "admin", TargetDigest: strings.Repeat("c", 64)})
	require.NoError(t, err)
	watch, err := p.Watch(record.TaskID)
	require.NoError(t, err)
	require.NoError(t, fx.store.Cancel(record.TaskID))
	b, err := os.ReadFile(filepath.Join(root, filepath.Base(watch.URL)))
	require.NoError(t, err)
	var snap ProgressSnapshot
	require.NoError(t, json.Unmarshal(b, &snap))
	require.Equal(t, TaskPhase("cancelled"), snap.Task.Phase)
	require.False(t, snap.Task.Committed)
}
