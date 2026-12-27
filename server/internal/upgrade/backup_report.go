package upgrade

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"
)

// BackupPart tracks a file group, excluding the separate database snapshot.
type BackupPart struct {
	PlannedFiles uint64 `json:"planned_files"`
	PlannedBytes uint64 `json:"planned_bytes"`
	Files        uint64 `json:"files"`
	Bytes        uint64 `json:"bytes"`
	ElapsedMS    int64  `json:"elapsed_ms"`
}

func plannedPart(f backupFootprint) BackupPart {
	return BackupPart{PlannedFiles: f.files, PlannedBytes: f.bytes}
}

// BackupReport is display-only. It contains no paths, SQL, credentials or
// restore decisions. Keep it out of tasks.json and .complete.json: an old
// helper must still be able to decode both after rollback.
type BackupReport struct {
	TaskID               string     `json:"task_id"`
	Stage                string     `json:"stage"`
	Dialect              string     `json:"dialect,omitempty"`
	Method               string     `json:"method,omitempty"`
	PlannedFiles         uint64     `json:"planned_files"`
	PlannedFileBytes     uint64     `json:"planned_file_bytes"`
	PlannedDatabaseBytes uint64     `json:"planned_database_bytes,omitempty"`
	Files                uint64     `json:"files"`
	FileBytes            uint64     `json:"file_bytes"`
	DatabaseBytes        uint64     `json:"database_bytes"`
	ElapsedMS            int64      `json:"elapsed_ms"`
	DatabaseMS           int64      `json:"database_ms"`
	Config               BackupPart `json:"config,omitzero"`
	Data                 BackupPart `json:"data,omitzero"`
	Program              BackupPart `json:"program,omitzero"`
	started              time.Time
	databaseStarted      time.Time
}

type backupStoreKey struct{}

func (s *TaskStore) backupContext(ctx context.Context) context.Context {
	if s == nil {
		return ctx
	}
	return context.WithValue(ctx, backupStoreKey{}, s)
}

func reportStore(ctx context.Context) *TaskStore {
	if ctx == nil {
		return nil
	}
	store, _ := ctx.Value(backupStoreKey{}).(*TaskStore)
	return store
}

func recordBackupPlan(ctx context.Context, task TaskRecord, plan backupPlan) {
	store := reportStore(ctx)
	if store == nil || !validTaskID(task.TaskID) {
		return
	}
	report := BackupReport{TaskID: task.TaskID, Stage: "planned", PlannedFiles: plan.files, PlannedFileBytes: plan.bytes, PlannedDatabaseBytes: plan.sqliteBytes}
	report.Config, report.Data, report.Program = plannedPart(plan.config), plannedPart(plan.data), plannedPart(plan.program)
	if task.Preflight != nil {
		report.Dialect = NormalizeDatabaseDialect(task.Preflight.DatabaseDialect)
	}
	if report.Dialect == "" && plan.sqliteBytes > 0 {
		report.Dialect = "sqlite"
	}
	store.publishBackup(report, true)
}

func (s *TaskStore) publishBackup(r BackupReport, persist bool) {
	if s == nil || !r.valid(r.TaskID) {
		return
	}
	s.backup.Store(&r)
	if !persist {
		return
	}
	// A failed optional report may never abort or authorize a migration.
	if b, err := json.Marshal(r); err == nil {
		_ = writeFileAtomically(filepath.Join(s.root, "backup-reports", r.TaskID+".json"), b, 0600)
	}
}

func (r BackupReport) valid(id string) bool {
	if !validTaskID(id) || r.TaskID != id || r.ElapsedMS < 0 || r.DatabaseMS < 0 {
		return false
	}
	if r.Config.ElapsedMS < 0 || r.Data.ElapsedMS < 0 || r.Program.ElapsedMS < 0 {
		return false
	}
	switch r.Stage {
	case "planned", "files", "database", "program", "complete", "failed":
	default:
		return false
	}
	switch r.Dialect {
	case "", "sqlite", "mysql", "postgresql", "postgres":
	default:
		return false
	}
	switch r.Method {
	case "", "compact", "pages", "dump":
	default:
		return false
	}
	return true
}

func (s *TaskStore) liveBackup(id string) *BackupReport {
	if s == nil {
		return nil
	}
	current := s.backup.Load()
	if current == nil || current.TaskID != id {
		return nil
	}
	r := *current
	if !r.started.IsZero() {
		r.ElapsedMS = time.Since(r.started).Milliseconds()
		if !r.databaseStarted.IsZero() {
			r.DatabaseMS = time.Since(r.databaseStarted).Milliseconds()
			// SQLite VACUUM INTO and external tools cannot report total
			// bytes in advance. Read only their output file's current size.
			var output string
			switch r.Method {
			case "compact":
				output = filepath.Join(s.root, "backups", id, "database.sqlite")
			case "dump":
				_, output, _, _ = preparedExternalBackupPaths(s.root, id)
			}
			if output != "" {
				if st, err := os.Lstat(output); err == nil && st.Mode().IsRegular() {
					r.DatabaseBytes = uint64(st.Size())
				}
			}
		}
	}
	return &r
}

func (s *TaskStore) backupReport(id string) *BackupReport {
	if s == nil || !validTaskID(id) {
		return nil
	}
	if current := s.liveBackup(id); current != nil {
		return current
	}
	file := filepath.Join(s.root, "backup-reports", id+".json")
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2048 {
		return nil
	}
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 2049))
	var r BackupReport
	if err != nil || len(raw) > 2048 || decodeStrictJSON(raw, &r) != nil || !r.valid(id) {
		return nil
	}
	return &r
}

type backupMeter struct {
	store                *TaskStore
	report               BackupReport
	last                 time.Time
	part                 *BackupPart
	partStarted          time.Time
	partFiles, partBytes uint64
}

func startBackupMeter(ctx context.Context, task TaskRecord) *backupMeter {
	m := &backupMeter{store: reportStore(ctx)}
	if p := m.store.backupReport(task.TaskID); p != nil {
		m.report.Config = BackupPart{PlannedFiles: p.Config.PlannedFiles, PlannedBytes: p.Config.PlannedBytes}
		m.report.Data = BackupPart{PlannedFiles: p.Data.PlannedFiles, PlannedBytes: p.Data.PlannedBytes}
		m.report.Program = BackupPart{PlannedFiles: p.Program.PlannedFiles, PlannedBytes: p.Program.PlannedBytes}
		m.report.PlannedFileBytes, m.report.PlannedFiles, m.report.PlannedDatabaseBytes = p.PlannedFileBytes, p.PlannedFiles, p.PlannedDatabaseBytes
	}
	m.report.TaskID = task.TaskID
	if task.Preflight != nil {
		m.report.Dialect = NormalizeDatabaseDialect(task.Preflight.DatabaseDialect)
	}
	m.report.started = time.Now()
	return m
}

func (m *backupMeter) emit(force bool) {
	if m.store == nil || !force && time.Since(m.last) < 200*time.Millisecond {
		return
	}
	m.last = time.Now()
	m.sampleFiles()
	m.store.publishBackup(m.report, false)
}

func (m *backupMeter) stage(stage string) {
	m.report.Stage = stage
	if stage == "database" {
		m.report.databaseStarted = time.Now()
	}
	m.emit(true)
}

func (m *backupMeter) beginFiles(group string) {
	switch group {
	case "config":
		m.part = &m.report.Config
	case "data":
		m.part = &m.report.Data
	case "program":
		m.part = &m.report.Program
	}
	m.partFiles, m.partBytes = m.report.Files, m.report.FileBytes
	m.partStarted = time.Now()
}

func (m *backupMeter) sampleFiles() {
	if m.part == nil {
		return
	}
	m.part.Files = m.report.Files - m.partFiles
	m.part.Bytes = m.report.FileBytes - m.partBytes
	m.part.ElapsedMS = time.Since(m.partStarted).Milliseconds()
}

func (m *backupMeter) endFiles() {
	m.sampleFiles()
	m.part = nil
}

func (m *backupMeter) addFile(n int, done bool) {
	m.report.FileBytes += uint64(n)
	if done {
		m.report.Files++
	}
	m.emit(false)
}

func (m *backupMeter) sqliteProgress(method string, n, total uint64) {
	changed := method != m.report.Method
	m.report.Method = method
	m.report.DatabaseBytes = n
	m.report.PlannedDatabaseBytes = total
	m.emit(changed)
}

func (m *backupMeter) databaseDone(path string) {
	if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() {
		m.report.DatabaseBytes = uint64(st.Size())
	}
	if !m.report.databaseStarted.IsZero() {
		m.report.DatabaseMS = time.Since(m.report.databaseStarted).Milliseconds()
	}
	m.report.databaseStarted = time.Time{}
}

func (m *backupMeter) finish(err error) {
	if m.store == nil {
		return
	}
	m.endFiles()
	if !m.report.databaseStarted.IsZero() {
		if live := m.store.liveBackup(m.report.TaskID); live != nil {
			m.report.DatabaseBytes = live.DatabaseBytes
		}
		m.databaseDone("")
	}
	m.report.ElapsedMS = time.Since(m.report.started).Milliseconds()
	m.report.started = time.Time{}
	m.report.Stage = "complete"
	if err != nil {
		m.report.Stage = "failed"
	}
	m.store.publishBackup(m.report, true)
}

type BackupReports map[string]*BackupReport

// For validates the task binding again across the helper RPC boundary.
func (reports BackupReports) For(id string) *BackupReport {
	if r := reports[id]; r != nil && r.valid(id) {
		return r
	}
	return nil
}
