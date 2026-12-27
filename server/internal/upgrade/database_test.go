package upgrade

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	gbmigration "uvplatform.com/uvp-gb28181/app/gb28181/migration"
)

func TestAvailableMigrationFilesMatchesRunnerPerDialect(t *testing.T) {
	cases := []struct {
		previewDialect string
		runnerDialect  gbmigration.Dialect
	}{
		{"mysql", gbmigration.DialectMySQL},
		{"postgres", gbmigration.DialectPostgres},
		{"postgresql", gbmigration.DialectPostgres},
		{"sqlserver", gbmigration.DialectSQLServer},
		{"sqlite", gbmigration.DialectSQLite},
		{"dm", gbmigration.DialectDM},
	}
	for _, tc := range cases {
		got, err := AvailableMigrationFiles(tc.previewDialect)
		if err != nil {
			t.Fatalf("AvailableMigrationFiles(%q): %v", tc.previewDialect, err)
		}
		want, err := gbmigration.AvailableUpFiles(tc.runnerDialect)
		if err != nil {
			t.Fatalf("AvailableUpFiles(%q): %v", tc.runnerDialect, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("preview migration set for %q diverges from runner:\n got=%v\nwant=%v", tc.previewDialect, got, want)
		}
	}
}

func TestAvailableMigrationFilesMySQLKeepsSQLiteNamedBaseMigrations(t *testing.T) {
	files, err := AvailableMigrationFiles("mysql")
	if err != nil {
		t.Fatal(err)
	}
	set := make(map[string]bool, len(files))
	for _, name := range files {
		set[name] = true
	}
	for _, name := range []string{
		"2026-11-21-sqlite-index-name-dedupe.sql",
		"2026-11-21-sqlite-seed-catchup.sql",
	} {
		if !set[name] {
			t.Fatalf("MySQL base migration %s must be recognized by preflight (got %d files)", name, len(files))
		}
	}
	for _, name := range []string{
		"2026-11-21-sqlite-index-name-dedupe-sqlite.sql",
		"2026-11-21-sqlite-seed-catchup-sqlite.sql",
	} {
		if set[name] {
			t.Fatalf("SQLite-only migration %s must not be listed for MySQL preflight", name)
		}
	}
}

func TestBuildMigrationPlanBlocksUnknownAndDestructiveChanges(t *testing.T) {
	plan := BuildMigrationPlan("sqlite", []string{"a", "legacy"}, []string{"a", "b"}, []string{"b"})
	if plan.CanApply || plan.BlockReason == "" || len(plan.Unknown) != 1 || len(plan.Destructive) != 1 {
		t.Fatalf("unexpected blocked plan: %#v", plan)
	}
	plan = BuildMigrationPlan("sqlite", []string{"a"}, []string{"a", "b"}, nil)
	if !plan.CanApply || len(plan.Pending) != 1 {
		t.Fatalf("unexpected applicable plan: %#v", plan)
	}
}

func TestSQLiteBackupUsesConsistentSnapshotAndIntegrityCheck(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.db")
	db, err := sql.Open("sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE items (id INTEGER PRIMARY KEY, value TEXT); INSERT INTO items(value) VALUES ('wal-data')"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(dir, "backup.db")
	if err := SQLiteBackup(context.Background(), source, destination); err != nil {
		t.Fatal(err)
	}
	backup, err := sql.Open("sqlite", destination)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = backup.Close() }()
	var value string
	if err := backup.QueryRow("SELECT value FROM items WHERE id = 1").Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != "wal-data" {
		t.Fatalf("backup value = %q", value)
	}
}

func TestSQLiteRestoreReplacesTargetAndRemovesStaleWALFiles(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.db")
	target := filepath.Join(dir, "target.db")

	for _, fixture := range []struct {
		path  string
		value string
	}{
		{path: source, value: "source"},
		{path: target, value: "target"},
	} {
		db, err := sql.Open("sqlite", fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("CREATE TABLE items (id INTEGER PRIMARY KEY, value TEXT); INSERT INTO items(value) VALUES (?)", fixture.value); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}

	snapshot := filepath.Join(dir, "snapshot.db")
	if err := SQLiteBackup(context.Background(), source, snapshot); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target+"-wal", []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target+"-shm", []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target+"-journal", []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := SQLiteRestore(context.Background(), snapshot, target); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(target + suffix); !os.IsNotExist(err) {
			t.Fatalf("stale SQLite sidecar %s remains: %v", suffix, err)
		}
	}
	restored, err := sql.Open("sqlite", target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	var value string
	if err := restored.QueryRow("SELECT value FROM items WHERE id = 1").Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != "source" {
		t.Fatalf("restored value = %q, want source", value)
	}
}

func TestEmptyMigrationPlanUsesEmptyLists(t *testing.T) {
	plan := BuildMigrationPlan("sqlite", nil, nil, nil)
	if !plan.CanApply || plan.Applied == nil || plan.Pending == nil || plan.Destructive == nil || plan.Unknown == nil {
		t.Fatalf("empty result must serialize as arrays: %#v", plan)
	}
}
