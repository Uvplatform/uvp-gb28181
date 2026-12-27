package main

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	u "uvplatform.com/uvp-gb28181/internal/upgrade"
)

func TestUpgradeStorageReadsOnlyTheRegisteredInstallation(t *testing.T) {
	root := t.TempDir()
	reg := secureRegistrationPath(t)
	path := filepath.Join(root, "private-db-name.db")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec("PRAGMA auto_vacuum=INCREMENTAL; CREATE TABLE customer(name); INSERT INTO customer VALUES ('private-device')")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	require.NoError(t, os.Mkdir(filepath.Join(root, "logs"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "logs", "zlm.log"), []byte("private-user"), 0600))
	require.NoError(t, writeRegistration(reg, u.Registration{Deployment: "standalone", Standalone: u.RegisteredLayout{Root: root, SQLiteDatabase: path}}))
	var out bytes.Buffer
	args := []string{"--socket", filepath.Join(root, "no-helper"), "--registration", reg, "storage"}
	require.NoError(t, runManualUpgrade(context.Background(), args, strings.NewReader(""), &out))
	for _, want := range []string{"只读", "SQLite 主文件", "WAL", "可复用空闲页", "增量回收", "紧凑备份", "ZLMediaKit 控制台", "12 B", "升级备份所在卷可用"} {
		require.Contains(t, out.String(), want)
	}
	require.NotContains(t, out.String(), "private-")
	require.NotContains(t, out.String(), root)
	require.NoDirExists(t, filepath.Join(root, "updater-state"))
	require.Error(t, runManualUpgrade(context.Background(), append(args, "bad"), strings.NewReader(""), &out))
}

func TestUpgradeStorageNoImplicitDefaultDatabase(t *testing.T) {
	root := t.TempDir()
	reg := secureRegistrationPath(t)
	require.NoError(t, writeRegistration(reg, u.Registration{Deployment: "systemd", Standalone: u.RegisteredLayout{Root: root}}))
	var out bytes.Buffer
	cli := upgradeClient{out: &out, registration: reg}
	require.NoError(t, cli.run(context.Background(), []string{"storage"}))
	require.Contains(t, out.String(), "未查询外置数据库")
	require.NoDirExists(t, filepath.Join(root, "data"))
}

func TestUpgradeBackupCLIRendersMatchedStatusOnce(t *testing.T) {
	var out bytes.Buffer
	task := readyManualTask()
	report := u.BackupReport{TaskID: task.TaskID, Stage: "planned", Dialect: "sqlite", PlannedFileBytes: 1 << 20, PlannedFiles: 2, PlannedDatabaseBytes: 2 << 30}
	report.Config = u.BackupPart{PlannedFiles: 2, PlannedBytes: 1 << 20, Files: 2, Bytes: 1 << 20, ElapsedMS: 1600}
	cli := upgradeClient{out: &out, call: func(ctx context.Context, req u.ProtocolRequest) (u.ProtocolResponse, error) {
		return u.ProtocolResponse{OK: true, Status: &u.ControlStatus{ActiveTask: &task}, Backups: u.BackupReports{task.TaskID: &report}}, nil
	}}
	status := func() { require.NoError(t, cli.run(context.Background(), []string{"status"})) }
	status()
	status()
	require.Equal(t, 1, strings.Count(out.String(), "备份预估"))
	require.Contains(t, out.String(), "SQLite 约 2.0 GiB")
	require.Equal(t, "1.01 GiB", humanStorage(1086603264))
	require.Contains(t, out.String(), "2 个，共 1.0 MiB")
	report.Method, report.Stage, report.DatabaseBytes = "pages", "database", 512<<20
	task.Phase = u.PhaseBackingUp
	status()
	require.Contains(t, out.String(), "512.0 MiB / 2.0 GiB")
	report.Stage, report.ElapsedMS = "complete", 2400
	status()
	require.Contains(t, out.String(), "备份写入完成")
	require.Contains(t, out.String(), "2.4 秒")
	require.Contains(t, out.String(), "配置   2 个文件   1.0 MiB   1.6 秒")
	require.Contains(t, out.String(), "SQLite 分页备份")
}
