package migration

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidRoleMenusUpgrade(t *testing.T) {
	db := menuBaselineDB(t)
	require.NoError(t, db.Exec(`
 INSERT INTO sys_menu(id,parent_id,path,name,title,type,sort,deleted_at) VALUES
 (910801,0,'/retired','Retired','Retired',2,1,CURRENT_TIMESTAMP),
 (910802,0,'/custom','Custom','Custom',2,2,NULL);
 INSERT INTO sys_role_menu(role_id,menu_id) VALUES (1,140419),(1,140420),(1,140421),(1,910801),(3,910802);`).Error)
	require.NoError(t, Up(db, DialectSQLite))
	require.Empty(t, menuStrings(t, db, "SELECT menu_id FROM sys_role_menu WHERE menu_id NOT IN (SELECT id FROM sys_menu WHERE deleted_at IS NULL)"))
	require.Equal(t, []string{"910802"}, menuStrings(t, db, "SELECT menu_id FROM sys_role_menu WHERE role_id=3 AND menu_id=910802"))
	for dialect, suffix := range map[Dialect]string{DialectMySQL: "", DialectPostgres: "-postgresql", DialectDM: "-dm", DialectSQLServer: "-sqlserver", DialectSQLite: "-sqlite"} {
		src := &embedSource{dialect: dialect}
		name := "2026-12-29-valid-role-menus" + suffix + ".sql"
		files, err := src.UpFiles()
		require.NoError(t, err)
		require.Contains(t, files, name)
		body, err := src.ReadSQL(name)
		require.NoError(t, err)
		require.NoError(t, db.Exec(body).Error)
	}
}
