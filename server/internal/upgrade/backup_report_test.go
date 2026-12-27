package upgrade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBackupReportRPCProgressAndRestart(t *testing.T) {
	store, task := prepareWorkflowTask(t)
	root := filepath.Join(t.TempDir(), "progress")
	publisher, err := store.EnableProgress(root)
	require.NoError(t, err)
	ctx := store.backupContext(context.Background())
	task.Preflight = &PreflightSnapshot{DatabaseDialect: "sqlite"}
	recordBackupPlan(ctx, task, backupPlan{backupFootprint: backupFootprint{bytes: 111, files: 5}, sqliteBytes: 1234})
	server := &UnixServer{Store: store}
	status := func() *BackupReport {
		res := server.dispatch(ctx, ProtocolRequest{Action: ActionStatus, Protocol: UpdaterProtocolVersion})
		require.True(t, res.OK, res.Error)
		return res.Backups.For(task.TaskID)
	}
	require.Equal(t, "planned", status().Stage)
	require.NoError(t, store.MarkPhase(task.TaskID, PhaseBackingUp))
	before, err := os.ReadFile(filepath.Join(store.root, "tasks.json"))
	require.NoError(t, err)
	meter := startBackupMeter(ctx, task)
	meter.stage("files")
	meter.addFile(60, true)
	meter.stage("database")
	meter.sqliteProgress("pages", 512, 1024)
	require.NoError(t, publisher.Refresh())
	raw, err := os.ReadFile(filepath.Join(root, publisher.filename(task.TaskID)))
	require.NoError(t, err)
	var progress ProgressSnapshot
	require.NoError(t, json.Unmarshal(raw, &progress))
	require.NotNil(t, progress.Task.Backup)
	require.Equal(t, uint64(512), progress.Task.Backup.DatabaseBytes)
	require.Equal(t, uint64(60), progress.Task.Backup.FileBytes)
	require.Equal(t, uint64(1024), progress.Task.Backup.PlannedDatabaseBytes)
	require.Equal(t, "database", status().Stage)
	require.NotContains(t, string(raw), store.root)
	meter.sqliteProgress("pages", 1024, 1024)
	meter.databaseDone("")
	meter.finish(nil)
	require.Equal(t, "complete", status().Stage)
	after, err := os.ReadFile(filepath.Join(store.root, "tasks.json"))
	require.NoError(t, err)
	require.True(t, bytes.Equal(before, after), "user-visible statistics changed rollback state")
	reloaded, err := OpenTaskStore(store.root)
	require.NoError(t, err)
	defer reloaded.Close()
	require.Equal(t, status(), reloaded.backupReport(task.TaskID))
	require.Nil(t, reloaded.backupReport(strings.Repeat("z", 32)))
	_, err = reloaded.Get(task.TaskID)
	require.NoError(t, err)
}

func TestBackupReportDumpIsMeasuredWithoutExposingOutput(t *testing.T) {
	store, task := prepareWorkflowTask(t)
	task.Preflight = &PreflightSnapshot{DatabaseDialect: "mysql"}
	meter := startBackupMeter(store.backupContext(context.Background()), task)
	meter.report.Method = "dump"
	meter.stage("database")
	_, output, _, err := preparedExternalBackupPaths(store.root, task.TaskID)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(output), 0700))
	const secret = "private-host-password"
	require.NoError(t, os.WriteFile(output, []byte(secret), 0600))
	live := store.liveBackup(task.TaskID)
	require.Equal(t, uint64(len(secret)), live.DatabaseBytes)
	require.Zero(t, live.PlannedDatabaseBytes)
	meter.finish(errors.New(secret))
	saved := store.backupReport(task.TaskID)
	require.Equal(t, "failed", saved.Stage)
	require.Equal(t, live.DatabaseBytes, saved.DatabaseBytes)
	data, err := os.ReadFile(filepath.Join(store.root, "backup-reports", task.TaskID+".json"))
	require.NoError(t, err)
	require.NotContains(t, string(data), secret)
	require.NotContains(t, string(data), store.root)
	require.Zero(t, saved.started)
}

func TestBackupReportCorruptionIsDisplayOnly(t *testing.T) {
	store, task := prepareWorkflowTask(t)
	path := filepath.Join(store.root, "backup-reports", task.TaskID+".json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	for _, raw := range []string{
		"{", strings.Repeat("a", 3000),
		"{\"task_id\":\"" + task.TaskID + "\",\"stage\":\"private/path\"}",
		"{\"task_id\":\"" + task.TaskID + "\",\"stage\":\"planned\",\"password\":\"bad\"}",
		"{\"task_id\":\"" + task.TaskID + "\",\"stage\":\"complete\",\"elapsed_ms\":-1}",
		"{\"task_id\":\"" + strings.Repeat("x", 32) + "\",\"stage\":\"complete\"}",
	} {
		require.NoError(t, os.WriteFile(path, []byte(raw), 0600))
		require.Nil(t, store.backupReport(task.TaskID))
	}
	_, err := store.Get(task.TaskID)
	require.NoError(t, err)
	require.Nil(t, BackupReports{task.TaskID: &BackupReport{TaskID: strings.Repeat("b", 32), Stage: "planned"}}.For(task.TaskID))
}

func TestBackupReportConcurrentReaders(t *testing.T) {
	store, task := prepareWorkflowTask(t)
	meter := startBackupMeter(store.backupContext(context.Background()), task)
	meter.stage("database")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 1; i <= 64; i++ {
			meter.sqliteProgress("pages", uint64(i), 64)
			meter.emit(true)
		}
		meter.finish(nil)
	}()
	for {
		select {
		case <-done:
			require.Equal(t, "complete", store.backupReport(task.TaskID).Stage)
			return
		default:
			report := store.liveBackup(task.TaskID)
			require.NotNil(t, report)
			require.LessOrEqual(t, report.DatabaseBytes, uint64(64))
			time.Sleep(10 * time.Microsecond)
		}
	}
}
