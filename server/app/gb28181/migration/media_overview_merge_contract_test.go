package migration

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMediaOverviewMergeMigrationsKeepOneVisibleOverview(t *testing.T) {
	files := []string{
		"2026-08-30-zlm-overview-merge.sql",
		"2026-08-30-zlm-overview-merge-postgresql.sql",
		"2026-08-30-zlm-overview-merge-sqlserver.sql",
	}
	for _, name := range files {
		t.Run(name, func(t *testing.T) {
			body, err := readContractMigration("migrations/" + name)
			require.NoError(t, err)
			normalized := strings.NewReplacer("`", "", "[", "", "]", "").Replace(strings.ToLower(string(body)))
			normalized = strings.Join(strings.Fields(normalized), " ")
			require.Contains(t, normalized, "path='/gb28181/zlm/overview'")
			require.Contains(t, normalized, "总览")
			require.Contains(t, normalized, "path='/gb28181/zlm/runtime'")
			require.Regexp(t, `hide=(1|true)`, normalized)
			require.Contains(t, normalized, "/api/gb28181/zlm/nodes/:id/runtime")
			require.Contains(t, normalized, "sys_menu_api")
			require.Contains(t, normalized, "sys_role_menu")
			require.Contains(t, normalized, "sys_casbin_rule")
			require.Contains(t, normalized, "not exists")
		})
	}
}
