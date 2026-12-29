package migration

import (
	"os"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	migrationsfs "uvplatform.com/uvp-gb28181/resource/database/gb28181"
)

func TestResourceDirectoryMigration(t *testing.T) {
	for dialect, suffix := range map[Dialect]string{DialectMySQL: "", DialectSQLite: "-sqlite", DialectPostgres: "-postgresql", DialectSQLServer: "-sqlserver", DialectDM: "-dm"} {
		name := "2026-12-29-resource-directory" + suffix
		up, err := (&embedSource{dialect: dialect}).UpFiles()
		require.NoError(t, err)
		require.Contains(t, up, name+".sql")
		require.NotContains(t, up, name+"-down.sql")
		must, err := needsBaselineUpgrade(name+".sql", schemaProbe{})
		require.NoError(t, err)
		require.True(t, must)
		body, err := migrationsfs.FS.ReadFile("migrations/" + name + ".sql")
		require.NoError(t, err)
		down, err := migrationsfs.FS.ReadFile("migrations/" + name + "-down.sql")
		require.NoError(t, err)
		for _, table := range []string{"gb_resource_node", "gb_resource_path", "gb_resource_member", "gb_resource_grant", "gb_resource_import"} {
			require.Contains(t, string(body), table)
			require.NotContains(t, string(down), "DROP TABLE "+table)
		}
		if dialect != DialectSQLite {
			continue
		}
		baseline, err := os.ReadFile("../../../resource/database/sqlitebaseline/baseline.sql")
		require.NoError(t, err)
		db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
		require.NoError(t, err)
		raw, err := db.DB()
		require.NoError(t, err)
		raw.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = raw.Close() })
		require.NoError(t, db.Exec(string(baseline)).Error)
		// Recreate the old workbench, including the pre-upgrade role grant below.
		require.NoError(t, (&dbExecutor{db: db}).ExecSQL(string(down)))
		require.NoError(t, db.Exec(`INSERT INTO gb_device(id,device_id,name,owner_dept_id,created_at,updated_at) VALUES(9,'37010200001110000009','门口',10,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
   INSERT INTO gb_custom_group(id,owner_dept_id,parent_id,path,name,created_by,created_at,updated_at) VALUES
    (21,10,0,'/21/','园区',1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),(22,10,21,'/21/22/','门口',1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
   INSERT INTO gb_custom_group_device(id,device_id,group_id,created_by,created_at) VALUES (41,9,22,1,CURRENT_TIMESTAMP),(42,9,21,1,CURRENT_TIMESTAMP);
   INSERT INTO sys_role_menu (role_id,menu_id) SELECT 3,id FROM sys_menu WHERE path='/gb28181/device-assignment'`).Error)
		count := func(query string, n int64) {
			t.Helper()
			var got int64
			require.NoError(t, db.Raw(query).Scan(&got).Error)
			require.Equal(t, n, got, query)
		}
		e := &dbExecutor{db: db}
		for range 2 {
			require.NoError(t, e.ExecSQL(string(body)))
			count("SELECT COUNT(*) FROM gb_resource_node WHERE tree_kind='area' AND owner_dept_id=10", 2)
			count("SELECT COUNT(*) FROM gb_resource_path WHERE node_id=22", 2)
			count("SELECT COUNT(*) FROM gb_resource_member WHERE target_id=9 AND node_id=22", 1)
			count("SELECT COUNT(*) FROM gb_custom_group_device", 2)
			count("SELECT COUNT(*) FROM sys_role_menu rm JOIN sys_menu m ON m.id=rm.menu_id WHERE rm.role_id=3 AND m.path='/gb28181/resources'", 1)
			count("SELECT COUNT(*) FROM sys_casbin_rule WHERE v0='role_1' AND v1 LIKE '/api/gb28181/device-mgmt/resources%'", 5)
			count("SELECT COUNT(*) FROM sys_casbin_rule WHERE v0='role_3' AND v1='/api/gb28181/device-mgmt/resources' AND v2='POST'", 0)
		}
		require.NoError(t, e.ExecSQL(string(down)))
		count("SELECT COUNT(*) FROM sys_menu WHERE path='/gb28181/device-assignment'", 1)
		count("SELECT COUNT(*) FROM gb_resource_member", 1)
		require.NoError(t, e.ExecSQL(string(body)))
		count("SELECT COUNT(*) FROM sys_menu WHERE path='/gb28181/resources'", 1)
		// A different layout after a rollback must survive the next upgrade.
		require.NoError(t, db.Exec(`DELETE FROM gb_resource_member WHERE node_id=22;
            DELETE FROM gb_resource_path WHERE node_id=22;
            DELETE FROM gb_resource_node WHERE id=22`).Error)
		require.NoError(t, e.ExecSQL(string(body)))
		count("SELECT COUNT(*) FROM gb_resource_node WHERE id=22", 0)
		count("SELECT COUNT(*) FROM gb_resource_path WHERE node_id=22", 0)
		count("SELECT COUNT(*) FROM gb_resource_member WHERE target_id=9", 0)
		count("SELECT COUNT(*) FROM gb_custom_group_device", 2)
	}
}
