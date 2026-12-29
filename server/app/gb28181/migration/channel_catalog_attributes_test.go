package migration

import (
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var catalogColumns = []string{"address", "download_speed", "register_way", "secrecy", "stream_num"}

func catalogMigrationName(column, suffix string) string {
	return "2026-12-28-channel-catalog-" + strings.ReplaceAll(column, "_", "-") + suffix + ".sql"
}

func TestChannelCatalogAttributesEmbedded(t *testing.T) {
	for dialect, suffix := range map[Dialect]string{DialectMySQL: "", DialectPostgres: "-postgresql", DialectSQLServer: "-sqlserver", DialectSQLite: "-sqlite", DialectDM: "-dm"} {
		source := &embedSource{dialect: dialect}
		files, err := source.UpFiles()
		require.NoError(t, err)
		for _, col := range catalogColumns {
			name := catalogMigrationName(col, suffix)
			require.Contains(t, files, name)
			require.Equal(t, baselineColumnRequirement{table: "gb_channel", column: col}, baselineColumnMigrations[name])
			for _, file := range []string{name, DownFileName(name)} {
				body, err := source.ReadSQL(file)
				require.NoError(t, err)
				require.Contains(t, body, col)
			}
		}
	}
}

func TestChannelCatalogAttributesResumeSQLite(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, raw.Close()) })
	// 上次升级只完成了一列，且已经有数据。
	require.NoError(t, db.Exec("CREATE TABLE gb_channel (id INTEGER PRIMARY KEY, address TEXT)").Error)
	require.NoError(t, db.Exec("INSERT INTO gb_channel VALUES(1, '入口')").Error)
	store, lock, source, _ := newFakes()
	embedded := &embedSource{dialect: DialectSQLite}
	for _, col := range catalogColumns {
		name := catalogMigrationName(col, "-sqlite")
		source.files[name], err = embedded.ReadSQL(name)
		require.NoError(t, err)
	}
	probe := schemaProbe{hasTable: func(string) (bool, error) { return true, nil }, hasColumn: func(table, col string) (bool, error) { return db.Migrator().HasColumn(table, col), nil }}
	executor := &dbExecutor{db: db}
	for range 2 {
		store.applied = make(map[string]bool)
		require.NoError(t, run(store, lock, source, executor, probe))
	}
	var count int64
	require.NoError(t, db.Table("gb_channel").Where("address='入口' AND download_speed IS NULL AND register_way IS NULL AND secrecy IS NULL AND stream_num IS NULL").Count(&count).Error)
	require.EqualValues(t, 1, count)
	for _, col := range catalogColumns {
		down, err := embedded.ReadSQL(DownFileName(catalogMigrationName(col, "-sqlite")))
		require.NoError(t, err)
		require.NoError(t, executor.ExecSQL(down))
		require.False(t, db.Migrator().HasColumn("gb_channel", col))
	}
	require.NoError(t, db.Table("gb_channel").Count(&count).Error)
	require.EqualValues(t, 1, count)
}
