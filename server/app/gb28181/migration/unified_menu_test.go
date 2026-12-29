package migration

import (
	"os"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const unifiedMenuVersion = "2026-12-29-unified-menu"

func TestUnifiedMenuDialects(t *testing.T) {
	base, err := (&embedSource{dialect: DialectSQLite}).ReadSQL(unifiedMenuVersion + "-sqlite.sql")
	require.NoError(t, err)
	for dialect, suffix := range map[Dialect]string{DialectMySQL: "", DialectSQLite: "-sqlite", DialectPostgres: "-postgresql", DialectSQLServer: "-sqlserver", DialectDM: "-dm"} {
		source := &embedSource{dialect: dialect}
		files, err := source.UpFiles()
		require.NoError(t, err)
		name := unifiedMenuVersion + suffix + ".sql"
		require.Contains(t, files, name)
		mustRun, err := needsBaselineUpgrade(name, schemaProbe{})
		require.NoError(t, err)
		require.True(t, mustRun, name)
		sql, err := source.ReadSQL(name)
		require.NoError(t, err)
		// The data changes must agree across all five dialects.
		sql = strings.ReplaceAll(sql, "title=N'", "title='")
		sql = strings.ReplaceAll(sql, " AS seed FROM DUAL", " AS seed")
		require.Equal(t, base, sql, name)
	}
}

func menuBaselineDB(t *testing.T) *gorm.DB {
	t.Helper()
	baseline, err := os.ReadFile("../../../resource/database/sqlitebaseline/baseline.sql")
	require.NoError(t, err)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	require.NoError(t, db.Exec(string(baseline)).Error)
	return db
}

func menuStrings(t *testing.T, db *gorm.DB, query string) []string {
	t.Helper()
	var values []string
	require.NoError(t, db.Raw(query).Scan(&values).Error)
	return values
}

const menuRootsSQL = "SELECT path FROM sys_menu WHERE parent_id=0 AND type IN (1,2) AND hide=0 AND disable=0 AND deleted_at IS NULL ORDER BY sort,id"

func TestUnifiedMenuFreshInstall(t *testing.T) {
	db := menuBaselineDB(t)
	roots := []string{"/home", "/gb28181/device-mgmt/index", "/gb28181/resources", "/gb28181/multi-screen-playback",
		"/gb28181/alarm-management", "/gb28181/openapi-client", "/recording-center", "/gb-access", "/media", "/storage-center", "/log-center", "/system"}
	for i := 0; i < 3; i++ {
		if i > 0 {
			require.NoError(t, Up(db, DialectSQLite))
		}
		require.Equal(t, roots, menuStrings(t, db, menuRootsSQL))
		for _, query := range []string{
			"SELECT name FROM sys_menu WHERE parent_id<>0 AND parent_id NOT IN (SELECT id FROM sys_menu WHERE deleted_at IS NULL) AND deleted_at IS NULL",
			"SELECT menu_id FROM sys_role_menu WHERE menu_id NOT IN (SELECT id FROM sys_menu WHERE deleted_at IS NULL)",
			"SELECT menu_id FROM sys_role_menu GROUP BY role_id,menu_id HAVING COUNT(*)>1",
			"SELECT c.path FROM sys_role_menu r JOIN sys_menu c ON c.id=r.menu_id WHERE c.type=2 AND c.parent_id<>0 AND NOT EXISTS (SELECT 1 FROM sys_role_menu p WHERE p.role_id=r.role_id AND p.menu_id=c.parent_id)",
		} {
			require.Empty(t, menuStrings(t, db, query), query)
		}
	}
}

func TestUnifiedMenuUpgradePreservesGrantsAndCustomBranches(t *testing.T) {
	db := menuBaselineDB(t)
	require.NoError(t, Up(db, DialectSQLite))
	// Start from a populated ledger and non-seed IDs. A customer has kept
	// a second scheduler page and moved one SIP page to a separate folder.
	require.NoError(t, NewStore(db).DeleteApplied(unifiedMenuVersion+"-sqlite.sql"))
	require.NoError(t, db.Exec(`
INSERT INTO sys_menu (id,parent_id,path,name,title,type,sort) VALUES
 (910001,0,'/sysjobs','Sysjobs','sysjobs',1,190),
 (910002,910001,'/custom/task','CustomTask','自定义任务',2,77),
 (910003,0,'/site','Site','现场管理',1,5);
UPDATE sys_menu SET parent_id=910001 WHERE path='/system/sysjobslist';
UPDATE sys_menu SET parent_id=0 WHERE path IN ('/gb28181/sip/platform','/gb28181/sip/config','/gb28181/cascade','/security-preview','/gb28181/snapshot-library','/media/ingress','/gb28181/firmware-repo/index');
UPDATE sys_menu SET parent_id=910003,sort=17 WHERE path='/gb28181/sip/config';
UPDATE sys_menu SET parent_id=10 WHERE path='/system/service-upgrade/index';
UPDATE sys_menu SET title='日志中心', icon='lucide:FileClock' WHERE path='/log-center';
UPDATE sys_menu SET title='录像中心' WHERE path='/recording-center';
UPDATE sys_menu SET hide=1,disable=1 WHERE path='/gb28181/cascade';
DELETE FROM sys_role_menu WHERE menu_id IN (SELECT id FROM sys_menu WHERE path='/gb-access');
DELETE FROM sys_menu WHERE path='/gb-access';
INSERT INTO sys_role_menu(role_id,menu_id) SELECT 92,id FROM sys_menu WHERE path IN
 ('/security-preview','/gb28181/snapshot-library','/media/ingress','/system/sysjobslist','/custom/task','/sysjobs');
INSERT INTO sys_role_menu(role_id,menu_id) VALUES (93,910003);`).Error)
	const pages = "SELECT r.role_id || ':' || m.id FROM sys_role_menu r JOIN sys_menu m ON m.id=r.menu_id WHERE m.type IN (2,3) ORDER BY r.role_id,m.id"
	before := menuStrings(t, db, pages)
	body, err := (&embedSource{dialect: DialectSQLite}).ReadSQL(unifiedMenuVersion + "-sqlite.sql")
	require.NoError(t, err)
	require.NoError(t, Up(db, DialectSQLite))
	// A retry after a lost version write must also be safe.
	require.NoError(t, (&dbExecutor{db: db}).ExecSQL(body))
	require.Equal(t, before, menuStrings(t, db, pages))
	const folders = "SELECT m.path FROM sys_role_menu r JOIN sys_menu m ON m.id=r.menu_id WHERE m.type=1 AND m.deleted_at IS NULL AND r.role_id="
	require.ElementsMatch(t, []string{"/gb-access", "/log-center", "/recording-center", "/media", "/sysjobs"}, menuStrings(t, db, folders+"92"))
	require.Equal(t, []string{"/site"}, menuStrings(t, db, folders+"93"))
	require.Equal(t, []string{"/custom/task"}, menuStrings(t, db, "SELECT path FROM sys_menu WHERE parent_id=910001 AND sort=77"))
	require.Equal(t, []string{"/gb28181/sip/config"}, menuStrings(t, db, "SELECT path FROM sys_menu WHERE parent_id=910003 AND sort=17"))
	require.Equal(t, []string{"/gb28181/cascade"}, menuStrings(t, db, "SELECT path FROM sys_menu WHERE hide=1 AND disable=1 AND path='/gb28181/cascade'"))
	require.Equal(t, []string{"/gb28181/firmware-repo/index", "/system/service-upgrade/index", "/system/sysjobslist"}, menuStrings(t, db, "SELECT path FROM sys_menu WHERE parent_id=(SELECT id FROM sys_menu WHERE path='/log-center') ORDER BY sort LIMIT 3"))
	require.NoError(t, db.Exec("UPDATE sys_menu SET sort=88 WHERE path='/gb28181/openapi-client'").Error)
	require.NoError(t, Up(db, DialectSQLite))
	require.Equal(t, []string{"/gb28181/openapi-client"}, menuStrings(t, db, "SELECT path FROM sys_menu WHERE sort=88 AND parent_id=0"))
}
