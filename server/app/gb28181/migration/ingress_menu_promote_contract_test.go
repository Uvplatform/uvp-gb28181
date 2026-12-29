package migration

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	migrationsfs "uvplatform.com/uvp-gb28181/resource/database/gb28181"
)

const ingressMenuPromoteMigration = "2026-12-16-ingress-menu-promote"

// 「推拉流管理」从「流媒体管理」下独立为顶级菜单，排在「流媒体管理」正上方。
// 只动归属/标题/图标/排序/显示；path、name、component 与按菜单 id 挂的权限都不能动。
func TestIngressMenuPromoteMigrations(t *testing.T) {
	for _, suffix := range []string{".sql", "-postgresql.sql", "-sqlite.sql", "-sqlserver.sql", "-dm.sql"} {
		name := ingressMenuPromoteMigration + suffix
		t.Run(name, func(t *testing.T) {
			body, err := migrationsfs.FS.ReadFile("migrations/" + name)
			require.NoError(t, err)
			normalized := normalizeMediaManagementSQL(body)
			require.Contains(t, normalized, "where path='/media/ingress'")
			require.Contains(t, normalized, "parent_id=0")
			require.Contains(t, normalized, "title='推拉流管理'")
			require.Contains(t, normalized, "icon='lucide:arrowdownup'")
			require.Contains(t, normalized, "sort=155")
			require.Contains(t, normalized, "hide=0")
			require.NotContains(t, normalized, "set path=", "path 是路由身份与权限挂载点，不能改")
			require.NotContains(t, normalized, "name=", "route name 是 keep-alive/权限判据，不能改")
		})
	}
}

func TestIngressMenuPromoteDownMigrations(t *testing.T) {
	for _, suffix := range []string{"-down.sql", "-postgresql-down.sql", "-sqlite-down.sql", "-sqlserver-down.sql", "-dm-down.sql"} {
		name := ingressMenuPromoteMigration + suffix
		t.Run(name, func(t *testing.T) {
			body, err := migrationsfs.FS.ReadFile("migrations/" + name)
			require.NoError(t, err)
			normalized := normalizeMediaManagementSQL(body)
			require.Contains(t, normalized, "where path='/media/ingress'")
			require.Contains(t, normalized, "parent_id=140355", "回滚必须放回流媒体管理下")
			require.Contains(t, normalized, "title='接入管理'")
			require.Contains(t, normalized, "icon='lucide:radiotower'")
			require.Contains(t, normalized, "and title='推拉流管理'", "down 只能改动本迁移写进去的行")
		})
	}
}

func TestUnifiedMenuIngressSeedAndBaselines(t *testing.T) {
	seed, err := os.Open(filepath.Join("..", "..", "..", "resource", "database", "baseline", "seeds", "sys_menu.jsonl"))
	require.NoError(t, err)
	defer func() { _ = seed.Close() }()

	type menuSeedRow struct {
		ID       int    `json:"id"`
		ParentID int    `json:"parent_id"`
		Path     string `json:"path"`
		Title    string `json:"title"`
		Hide     int    `json:"hide"`
		Icon     string `json:"icon"`
		Sort     int    `json:"sort"`
	}
	var ingress, media *menuSeedRow
	scanner := bufio.NewScanner(seed)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		var row menuSeedRow
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &row))
		switch row.Path {
		case "/media/ingress":
			cp := row
			ingress = &cp
		case "/media":
			cp := row
			media = &cp
		}
	}
	require.NoError(t, scanner.Err())
	require.NotNil(t, ingress, "种子必须保留 /media/ingress 菜单行")
	require.NotNil(t, media, "种子必须保留 /media 流媒体管理菜单行")
	require.Equal(t, media.ID, ingress.ParentID, "推拉流管理归入流媒体管理")
	require.Equal(t, "推拉流管理", ingress.Title)
	require.Equal(t, "lucide:ArrowDownUp", ingress.Icon)
	require.Zero(t, ingress.Hide, "移入流媒体管理后必须可见")
	require.Equal(t, 10, ingress.Sort, "推拉流管理是流媒体管理的首项")

	for _, name := range []string{"uvp-gb28181.sql", "postgresql_converted.sql", "sqlserver_converted.sql", "dameng_converted.sql"} {
		t.Run(name, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("..", "..", "..", "resource", "database", name))
			require.NoError(t, err)
			normalized := normalizeMediaManagementSQL(body)
			at := strings.Index(normalized, "'/media/ingress'")
			require.Greater(t, at, 0, "全量脚本必须包含 /media/ingress 菜单行")
			from := at - 60
			if from < 0 {
				from = 0
			}
			to := at + 260
			if to > len(normalized) {
				to = len(normalized)
			}
			tuple := normalized[from:to]
			require.Contains(t, tuple, "'推拉流管理'")
			require.Contains(t, tuple, "'lucide:arrowdownup'")
			require.Contains(t, tuple, "(140428, 140355,", "全量脚本里推拉流管理应属于流媒体管理")
		})
	}
}

func TestIngressMenuPromoteIconRegisteredInFrontendWhitelist(t *testing.T) {
	whitelist, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "web", "src", "utils", "lucide-menu-icons.ts"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, strings.Count(string(whitelist), "\n  ArrowDownUp,\n"), 2,
		"ArrowDownUp 必须在 lucide-menu-icons.ts 的 import 与图标映射表两处注册，否则菜单静默无图标")
}
