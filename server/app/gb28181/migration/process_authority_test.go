package migration

import (
	"path/filepath"
	"strings"
	"testing"
	"uvplatform.com/uvp-gb28181/internal/testsql"

	"github.com/stretchr/testify/require"
)

func TestProcessAuthorityMigrationAndInitialization(t *testing.T) {
	for _, target := range []struct{ suffix, baseline string }{
		{"", "uvp-gb28181.sql"}, {"-postgresql", "postgresql_converted.sql"}, {"-sqlserver", "sqlserver_converted.sql"},
	} {
		t.Run(target.baseline, func(t *testing.T) {
			name := "migrations/2026-09-08-openapi-process-authority" + target.suffix
			body, err := readContractMigration(name + ".sql")
			require.NoError(t, err)
			up := strings.ToLower(string(body))
			for _, required := range []string{"sys_openapi_process_authority", "sys_openapi_process_generation", "domain_id", "current_generation_id", "generation_id", "started_at", "row_version", "ck_openapi_authority_singleton", "foreign key", "references", "uk_openapi_generation_domain"} {
				require.Contains(t, up, required)
			}
			for _, forbidden := range []string{"drop table", "cascade", "insert into", "update gb_device", "delete from"} {
				require.NotContains(t, up, forbidden)
			}
			down, err := readContractMigration(name + "-down.sql")
			require.NoError(t, err)
			require.Contains(t, strings.ToLower(string(down)), "select 1")
			for _, forbidden := range []string{"drop ", "delete ", "truncate ", "update ", "alter "} {
				require.NotContains(t, strings.ToLower(string(down)), forbidden)
			}
			baseline, err := testsql.ReadFile(filepath.Join("..", "..", "..", "resource", "database", target.baseline))
			require.NoError(t, err)
			require.Contains(t, strings.ToLower(string(baseline)), "sys_openapi_process_authority")
			require.Contains(t, strings.ToLower(string(baseline)), "sys_openapi_process_generation")
			require.Contains(t, strings.ToLower(string(baseline)), "fk_openapi_authority_generation")
		})
	}
}

func TestProcessAuthoritySQLServerMigrationStatements(t *testing.T) {
	body, err := readContractMigration("migrations/2026-09-08-openapi-process-authority-sqlserver.sql")
	require.NoError(t, err)
	statements := splitStatements(string(body))
	require.Len(t, statements, 2, "the actual runner must send two complete conditional CREATE statements")
	for _, statement := range statements {
		require.True(t, strings.HasPrefix(statement, "IF OBJECT_ID("))
		require.Contains(t, statement, "CREATE TABLE dbo.sys_openapi_process_")
		require.NotContains(t, statement, "\nBEGIN\n", "single conditional CREATE needs no split-prone block")
		require.True(t, strings.HasSuffix(statement, ");"))
	}
}
