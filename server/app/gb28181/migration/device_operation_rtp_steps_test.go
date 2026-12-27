package migration

import (
	"path/filepath"
	"strings"
	"testing"
	"uvplatform.com/uvp-gb28181/internal/testsql"

	"github.com/stretchr/testify/require"
)

func TestDeviceOperationRTPStepsMigrationPreservesUnknownHistory(t *testing.T) {
	for _, target := range []struct{ suffix, baseline string }{
		{"", "uvp-gb28181.sql"}, {"-postgresql", "postgresql_converted.sql"}, {"-sqlserver", "sqlserver_converted.sql"},
	} {
		t.Run(target.baseline, func(t *testing.T) {
			stem := "migrations/2026-09-07-device-operation-rtp-steps" + target.suffix
			body, err := readContractMigration(stem + ".sql")
			require.NoError(t, err)
			up := strings.ToLower(string(body))
			if target.suffix == "-postgresql" {
				statements := splitStatements(string(body))
				require.Len(t, statements, 2, "the existing line-delimited runner must not split a DO block")
				require.True(t, strings.HasPrefix(statements[1], "DO $$"))
				require.True(t, strings.HasSuffix(statements[1], "END $$;"))
			}
			for _, word := range []string{"gb_device_operation_intent", "rtp_steps_json", "null", "ck_device_intent_rtp_size", "32768"} {
				require.Contains(t, up, word)
			}
			for _, forbidden := range []string{"drop ", "delete ", "truncate ", "update ", "insert into", "default "} {
				require.NotContains(t, up, forbidden)
			}
			down, err := readContractMigration(stem + "-down.sql")
			require.NoError(t, err)
			require.Contains(t, string(down), "SELECT 1")
			for _, forbidden := range []string{"drop ", "delete ", "truncate ", "update ", "alter "} {
				require.NotContains(t, strings.ToLower(string(down)), forbidden)
			}
			baseline, err := testsql.ReadFile(filepath.Join("..", "..", "..", "resource", "database", target.baseline))
			require.NoError(t, err)
			require.Contains(t, strings.ToLower(string(baseline)), "rtp_steps_json")
			require.Contains(t, strings.ToLower(string(baseline)), "ck_device_intent_rtp_size")
		})
	}
}
