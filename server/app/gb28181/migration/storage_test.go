package migration

import (
	"os"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	migrationsfs "uvplatform.com/uvp-gb28181/resource/database/gb28181"
)

func TestStorageCenterMigrations(t *testing.T) {
	for dialect, suffix := range map[Dialect]string{DialectMySQL: "", DialectSQLite: "-sqlite", DialectPostgres: "-postgresql", DialectSQLServer: "-sqlserver", DialectDM: "-dm"} {
		name := "2026-12-27-storage-center" + suffix + ".sql"
		up, err := (&embedSource{dialect: dialect}).UpFiles()
		require.NoError(t, err)
		require.Contains(t, up, name)
		downName := "2026-12-27-storage-center" + suffix + "-down.sql"
		require.NotContains(t, up, downName)
		down, err := migrationsfs.FS.ReadFile("migrations/" + downName)
		require.NoError(t, err)
		body, err := migrationsfs.FS.ReadFile("migrations/" + name)
		require.NoError(t, err)
		must, err := needsBaselineUpgrade(name, schemaProbe{})
		require.NoError(t, err)
		require.True(t, must)
		if suffix != "-sqlite" {
			continue
		}
		baseline, err := os.ReadFile("../../../resource/database/sqlitebaseline/baseline.sql")
		require.NoError(t, err)
		db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(baseline)).Error)
		for range 2 {
			require.NoError(t, (&dbExecutor{db: db}).ExecSQL(string(body)))
			for query, n := range map[string]int64{
				"SELECT COUNT(*) FROM sys_role_menu r JOIN sys_menu m ON m.id=r.menu_id WHERE r.role_id=1 AND (m.path LIKE '/storage-center%' OR m.permission='gb28181:storage:manage')": 7,
				"SELECT COUNT(*) FROM sys_menu_api m JOIN sys_api a ON a.id=m.api_id WHERE a.path LIKE '/api/gb28181/storage/%'":                                                         7,
				"SELECT COUNT(*) FROM sys_casbin_rule WHERE v0='role_1' AND v1 LIKE '/api/gb28181/storage/%'":                                                                            7,
				"SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name LIKE 'gb_storage_%'":                                                                                     5,
			} {
				var got int64
				require.NoError(t, db.Raw(query).Scan(&got).Error)
				require.Equal(t, n, got, query)
			}
		}
		require.NoError(t, (&dbExecutor{db: db}).ExecSQL(string(down)))
		var count int64
		require.NoError(t, db.Raw("SELECT COUNT(*) FROM sys_menu WHERE path LIKE '/storage-center%' OR permission='gb28181:storage:manage'").Scan(&count).Error)
		require.Zero(t, count)
		require.True(t, db.Migrator().HasTable("gb_storage_job"))
		require.NoError(t, (&dbExecutor{db: db}).ExecSQL(string(body)))
	}
}

func TestStorageCenterSQLiteStartup(t *testing.T) {
	baseline, err := os.ReadFile("../../../resource/database/sqlitebaseline/baseline.sql")
	require.NoError(t, err)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	require.NoError(t, db.Exec(string(baseline)).Error)
	for range 2 {
		require.NoError(t, Up(db, DialectSQLite))
		require.True(t, db.Migrator().HasTable("gb_storage_pool"))
		var count int64
		require.NoError(t, db.Raw("SELECT COUNT(*) FROM sys_menu WHERE path='/storage-center/policies'").Scan(&count).Error)
		require.Equal(t, int64(1), count)
	}
}
