package models

import (
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"uvplatform.com/uvp-gb28181/internal/testsql"
)

var cloudRecordingDownloadAPIs = []string{
	"/api/gb28181/cloud-recordings/files/:id/downloads",
	"/api/gb28181/cloud-recordings/downloads/:taskid",
}

const cloudRecordingDownloadAPIGroup = "gb28181 云端录像下载"

func TestCloudRecordingDownloadPermissionMigrations(t *testing.T) {
	serverRoot := cloudRecordingDownloadServerRoot(t)
	for _, filename := range []string{
		"2026-08-12-cloud-recording-downloads.sql",
		"2026-08-12-cloud-recording-downloads-postgresql.sql",
		"2026-08-12-cloud-recording-downloads-sqlserver.sql",
	} {
		t.Run(filename, func(t *testing.T) {
			body, err := testsql.ReadFile(filepath.Join(serverRoot, "resource", "database", "gb28181", "migrations", filename))
			require.NoError(t, err)
			sql := strings.ToLower(string(body))
			for _, path := range cloudRecordingDownloadAPIs {
				require.Contains(t, sql, path)
			}
			for _, token := range []string{"'post'", "'get'", "'delete'", "sys_api", "sys_menu_api", "sys_casbin_rule", "not exists"} {
				require.Contains(t, sql, token)
			}
			require.Contains(t, sql, cloudRecordingDownloadAPIGroup)
			require.Contains(t, sql, "deleted_at")
			require.NotContains(t, sql, "/downloads/:taskid/content")
			require.NotContains(t, sql, "create table")
		})
	}
}

func TestCloudRecordingDownloadPermissionDownMigrationsAreNonDestructive(t *testing.T) {
	serverRoot := cloudRecordingDownloadServerRoot(t)
	for _, filename := range []string{
		"2026-08-12-cloud-recording-downloads-down.sql",
		"2026-08-12-cloud-recording-downloads-postgresql-down.sql",
		"2026-08-12-cloud-recording-downloads-sqlserver-down.sql",
	} {
		t.Run(filename, func(t *testing.T) {
			body, err := testsql.ReadFile(filepath.Join(serverRoot, "resource", "database", "gb28181", "migrations", filename))
			require.NoError(t, err)
			sql := strings.ToLower(string(body))
			require.Contains(t, sql, "forward-only")
			require.Contains(t, sql, "source")
			require.Contains(t, sql, "select 1")
			for _, forbidden := range []string{"delete", "update", "insert", "alter", "drop", "truncate"} {
				require.NotContains(t, sql, forbidden)
			}
		})
	}
}

func TestCloudRecordingDownloadFreshInstallSeeds(t *testing.T) {
	serverRoot := cloudRecordingDownloadServerRoot(t)
	for _, filename := range []string{"uvp-gb28181.sql", "postgresql_converted.sql", "sqlserver_converted.sql"} {
		t.Run(filename, func(t *testing.T) {
			body, err := testsql.ReadFile(filepath.Join(serverRoot, "resource", "database", filename))
			require.NoError(t, err)
			sql := strings.ToLower(string(body))
			for _, route := range []struct{ path, method string }{
				{cloudRecordingDownloadAPIs[0], "post"},
				{cloudRecordingDownloadAPIs[1], "get"},
				{cloudRecordingDownloadAPIs[1], "delete"},
			} {
				routePattern := "n?'" + regexp.QuoteMeta(route.path) + "', n?'" + route.method + "'"
				require.Regexp(t, routePattern+", n?'云端录像'", sql)
				require.Regexp(t, "n?'role_1', "+routePattern, sql,
					"fresh installs must grant the download control APIs to admin")
			}
			require.NotContains(t, sql, "/downloads/:taskid/content")
		})
	}
}

func TestCloudRecordingDownloadFreshInstallIdentityWatermarks(t *testing.T) {
	serverRoot := cloudRecordingDownloadServerRoot(t)
	mysqlBody, err := testsql.ReadFile(filepath.Join(serverRoot, "resource", "database", "uvp-gb28181.sql"))
	require.NoError(t, err)
	mysql := strings.ToLower(string(mysqlBody))
	postgresBody, err := testsql.ReadFile(filepath.Join(serverRoot, "resource", "database", "postgresql_converted.sql"))
	require.NoError(t, err)
	postgres := strings.ToLower(string(postgresBody))
	sqlServerBody, err := testsql.ReadFile(filepath.Join(serverRoot, "resource", "database", "sqlserver_converted.sql"))
	require.NoError(t, err)
	sqlServer := strings.ToLower(string(sqlServerBody))

	for _, table := range []string{"sys_api", "sys_casbin_rule"} {
		// MySQL bumps AUTO_INCREMENT on explicit inserts; PostgreSQL requires
		// setval with a value at or above the highest ID across all seed batches.
		backtick := "`"
		mysqlDDL := "create table " + backtick + table + backtick + " [(]\\s*" + backtick + "id" + backtick
		require.Regexp(t, mysqlDDL+"[^,]*auto_increment", mysql, table)

		seedBatch := regexp.MustCompile("(?ms)^insert into \"" + table + "\" [(][^\n]* values\n(.*?);")
		rowID := regexp.MustCompile("(?m)^[(]([0-9]+),")
		maxID := 0
		for _, batch := range seedBatch.FindAllStringSubmatch(postgres, -1) {
			for _, row := range rowID.FindAllStringSubmatch(batch[1], -1) {
				id, err := strconv.Atoi(row[1])
				require.NoError(t, err)
				maxID = max(maxID, id)
			}
		}
		require.Positive(t, maxID, "%s has no seed IDs", table)
		setval := regexp.MustCompile("setval[(]pg_get_serial_sequence[(]'" + table + "', 'id'[)], ([0-9]+), true[)]")
		match := setval.FindStringSubmatch(postgres)
		require.Len(t, match, 2, table)
		sequence, err := strconv.Atoi(match[1])
		require.NoError(t, err)
		require.GreaterOrEqual(t, sequence, maxID, table)

		require.Contains(t, sqlServer, "set identity_insert ["+table+"] on")
		require.Contains(t, sqlServer, "set identity_insert ["+table+"] off")
	}
}

func cloudRecordingDownloadServerRoot(t *testing.T) string {
	t.Helper()
	_, currentFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Clean(filepath.Join(filepath.Dir(currentFile), "..", ".."))
}
