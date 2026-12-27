package migration

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"uvplatform.com/uvp-gb28181/internal/testsql"

	"github.com/stretchr/testify/require"
)

const schedulerPermissionParentMigration = "2026-09-17-scheduler-permission-parent"

func TestSchedulerPermissionMovesUnderNodeManagement(t *testing.T) {
	for _, suffix := range []string{".sql", "-postgresql.sql", "-sqlserver.sql"} {
		name := schedulerPermissionParentMigration + suffix
		t.Run(name, func(t *testing.T) {
			body, err := readContractMigration("migrations/" + name)
			require.NoError(t, err)
			normalized := normalizeSchedulerPermissionSQL(body)

			require.Contains(t, normalized, "gb28181:zlm:scheduler:manage")
			require.Contains(t, normalized, "path='/media/nodes'")
			require.Contains(t, normalized, "path='/media/scheduling'")
			require.Contains(t, normalized, "title='调度日志'")
			require.NotContains(t, normalized, "delete from sys_role_menu")
			require.NotContains(t, normalized, "insert into sys_role_menu")
			require.NotContains(t, normalized, "delete from sys_menu_api")
		})
	}
}

func TestSchedulerPermissionParentRollbackRestoresSchedulingMenu(t *testing.T) {
	for _, suffix := range []string{"-down.sql", "-postgresql-down.sql", "-sqlserver-down.sql"} {
		name := schedulerPermissionParentMigration + suffix
		t.Run(name, func(t *testing.T) {
			body, err := readContractMigration("migrations/" + name)
			require.NoError(t, err)
			normalized := normalizeSchedulerPermissionSQL(body)

			require.Contains(t, normalized, "gb28181:zlm:scheduler:manage")
			require.Contains(t, normalized, "path='/media/scheduling'")
			require.Contains(t, normalized, "title='调度管理'")
			require.NotContains(t, normalized, "delete from sys_role_menu")
			require.NotContains(t, normalized, "insert into sys_role_menu")
		})
	}
}

func TestSchedulerPermissionParentFreshBaselinesMatchFinalState(t *testing.T) {
	for _, name := range []string{"uvp-gb28181.sql", "postgresql_converted.sql", "sqlserver_converted.sql"} {
		t.Run(name, func(t *testing.T) {
			body, err := testsql.ReadFile(filepath.Join("../../../resource/database", name))
			require.NoError(t, err)
			content := normalizeSchedulerPermissionSQL(body)
			menu := regexp.MustCompile(`\((\d+), \d+, '/media/nodes',`).FindStringSubmatch(content)
			require.Len(t, menu, 2)
			require.Regexp(t, `\(\d+, `+menu[1]+`, [^;\n]*?'gb28181:zlm:scheduler:manage',`, content)
			require.Regexp(t, `'/media/scheduling', [^;]*?'调度日志',`, content)
		})
	}
}

func normalizeSchedulerPermissionSQL(body []byte) string {
	normalized := strings.NewReplacer("`", "", "[", "", "]", "", "n'", "'").Replace(strings.ToLower(string(body)))
	return strings.Join(strings.Fields(normalized), " ")
}
