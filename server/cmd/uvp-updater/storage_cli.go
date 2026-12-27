package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	upgrade "uvplatform.com/uvp-gb28181/internal/upgrade"
)

func (c *upgradeClient) storage(ctx context.Context) error {
	r, err := upgrade.ReadRegistration(c.registration)
	if err != nil {
		return fmt.Errorf("无法读取本机注册信息，请先正常启动一次绿色包: %w", err)
	}
	if r.Deployment != "standalone" && r.Deployment != "systemd" {
		return errors.New("容量检查仅支持绿色包")
	}
	layout, err := r.Layout()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	report, err := upgrade.InspectStorage(ctx, layout)
	if err != nil {
		return fmt.Errorf("容量检查未完成: %w", err)
	}
	out := c.out
	fmt.Fprintln(out, "绿色包容量检查   只读，不停服，不清理数据")
	if db := report.SQLite; db != nil {
		mode := []string{"未启用", "全量自动回收", "增量回收"}[db.AutoVacuum]
		method := "紧凑备份"
		if db.PageBackup {
			method = "分页备份"
		}
		fmt.Fprintf(out, "SQLite 主文件 %s   WAL %s   数据库所在卷可用 %s\n", humanStorage(db.Main), humanStorage(db.WAL), humanStorage(db.FreeOnDisk))
		fmt.Fprintf(out, "逻辑容量 %s   已分配的非空闲页 %s   可复用空闲页 %s\n", humanStorage(db.Logical), humanStorage(db.Logical-db.Reusable), humanStorage(db.Reusable))
		fmt.Fprintf(out, "自动回收模式 %s   按当前页数预计采用%s，实际以停服后为准。\n", mode, method)
		fmt.Fprintln(out, "逻辑容量包含索引和空闲页。WAL 可能含同一页的多个版本，不能直接与主库相加估算有效数据。")
	} else {
		fmt.Fprintln(out, "未注册本机 SQLite 库，未查询外置数据库。")
	}
	fmt.Fprintln(out, "升级备份所在卷可用", humanStorage(report.BackupFree))
	fmt.Fprintln(out, "默认目录文件大小，不含录像、截图和自定义目录")
	for _, item := range [][2]string{
		{"app", "后端业务日志"}, {"backend", "后端控制台"}, {"zlm-native", "ZLMediaKit 原生日志"},
		{"zlm-console", "ZLMediaKit 控制台"}, {"nginx", "Nginx"}, {"redis", "Redis"},
		{"updater", "升级助手日志和事件"}, {"other", "其他日志"}, {"backups", "升级备份"},
	} {
		area := report.Areas[item[0]]
		if area.Files == 0 && !area.Partial {
			continue
		}
		note := ""
		if area.Partial {
			note = "   统计不完整"
		}
		fmt.Fprintf(out, "  %s   %s   %d 个文件%s\n", item[1], humanStorage(area.Bytes), area.Files, note)
	}
	if report.Areas["logs"].Partial {
		fmt.Fprintln(out, "日志目录统计不完整，请检查目录权限、符号链接或文件数量。")
	}
	return nil
}
