package migration

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const (
	optionsMigration     = "2026-12-29-cascade-directory-options"
	previewMigration     = "2026-12-29-cascade-directory-preview"
	directoryPreviewPath = "/api/gb28181/cascade/platforms/:id/business-group/preview"
)

func TestCascadeDirectoryMigrationsEmbedded(t *testing.T) {
	for dialect, suffix := range map[Dialect]string{DialectMySQL: "", DialectPostgres: "-postgresql", DialectSQLServer: "-sqlserver", DialectSQLite: "-sqlite", DialectDM: "-dm"} {
		source := &embedSource{dialect: dialect}
		files, err := source.UpFiles()
		require.NoError(t, err)
		column, preview := optionsMigration+suffix+".sql", previewMigration+suffix+".sql"
		require.Contains(t, files, column)
		require.Contains(t, files, preview)
		require.Equal(t, baselineColumnRequirement{table: "gb_cascade_platform", column: "directory_options"}, baselineColumnMigrations[column])
		require.Equal(t, baselinePermissionRequirement{path: directoryPreviewPath, method: "POST", permission: "gb28181:cascade:view"}, baselinePermissionMigrations[preview])
		for name, needle := range map[string]string{column: "directory_options", preview: directoryPreviewPath} {
			for _, file := range []string{name, DownFileName(name)} {
				body, err := source.ReadSQL(file)
				require.NoError(t, err)
				require.Contains(t, body, needle)
			}
		}
	}
}

func TestCascadeDirectoryUpgradeAndRollbackSQLite(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, raw.Close()) })
	executor := &dbExecutor{db: db}
	require.NoError(t, executor.ExecSQL(`
CREATE TABLE gb_cascade_platform (id INTEGER PRIMARY KEY, publish_civil INTEGER, publish_group INTEGER);
INSERT INTO gb_cascade_platform VALUES(1,1,1);
CREATE TABLE sys_menu (id INTEGER PRIMARY KEY, permission TEXT, deleted_at TEXT);
CREATE TABLE sys_api (id INTEGER PRIMARY KEY, title TEXT, path TEXT, method TEXT, api_group TEXT, created_at TEXT, updated_at TEXT, deleted_at TEXT, created_by INTEGER);
CREATE TABLE sys_menu_api (menu_id INTEGER, api_id INTEGER);
CREATE TABLE sys_role_menu (role_id INTEGER, menu_id INTEGER);
CREATE TABLE sys_casbin_rule (id INTEGER PRIMARY KEY, ptype TEXT, v0 TEXT, v1 TEXT, v2 TEXT, v3 TEXT, v4 TEXT, v5 TEXT);
INSERT INTO sys_menu VALUES(10,'gb28181:cascade:view',NULL),(11,'other:view',NULL),(12,'gb28181:cascade:view','deleted');
INSERT INTO sys_role_menu VALUES(7,10),(8,11),(9,12);
`))
	store, lock, source, _ := newFakes()
	embedded := &embedSource{dialect: DialectSQLite}
	column, preview := optionsMigration+"-sqlite.sql", previewMigration+"-sqlite.sql"
	source.files[column], err = embedded.ReadSQL(column)
	require.NoError(t, err)
	permission, err := embedded.ReadSQL(preview)
	require.NoError(t, err)
	probe := schemaProbe{hasTable: func(string) (bool, error) { return true, nil }, hasColumn: func(table, col string) (bool, error) { return db.Migrator().HasColumn(table, col), nil }}
	for range 2 {
		store.applied = make(map[string]bool)
		require.NoError(t, run(store, lock, source, executor, probe))
		require.NoError(t, executor.ExecSQL(permission))
	}
	var count int64
	require.NoError(t, db.Table("gb_cascade_platform").Where("publish_civil=1 AND publish_group=1 AND directory_options IS NULL").Count(&count).Error)
	require.EqualValues(t, 1, count)
	var policies []string
	require.NoError(t, db.Table("sys_casbin_rule").Where("v1=? AND v2='POST'", directoryPreviewPath).Order("v0").Pluck("v0", &policies).Error)
	require.Equal(t, []string{"role_1", "role_7"}, policies)
	for _, table := range []string{"sys_api", "sys_menu_api"} {
		require.NoError(t, db.Table(table).Count(&count).Error)
		require.EqualValues(t, 1, count)
	}
	for _, name := range []string{preview, column} {
		down, err := embedded.ReadSQL(DownFileName(name))
		require.NoError(t, err)
		require.NoError(t, executor.ExecSQL(down))
	}
	require.False(t, db.Migrator().HasColumn("gb_cascade_platform", "directory_options"))
	for _, table := range []string{"sys_api", "sys_menu_api", "sys_casbin_rule"} {
		require.NoError(t, db.Table(table).Count(&count).Error)
		require.Zero(t, count)
	}
}
