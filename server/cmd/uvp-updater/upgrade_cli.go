package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	upgrade "uvplatform.com/uvp-gb28181/internal/upgrade"
)

const manualHelp = `绿色包手动升级
  upgrade <文件.upgrade.tar>          校验并准备，输入目标版本号后才会停服
  upgrade prepare <文件.upgrade.tar>  只准备升级包
  upgrade apply <任务ID>              确认并应用就绪的任务
  upgrade storage                     只读检查 SQLite、日志和升级备份占用
  upgrade status [任务ID]             查看当前版本或指定任务
  upgrade cancel <任务ID>             取消尚未停服的任务
  upgrade rollback <任务ID>           仅恢复未完成的切换，需再次确认
请在已启动的绿色包安装目录通过控制脚本执行，先备份现场数据。
只接受匹配本机平台的签名升级包。请勿将完整安装包解压覆盖安装目录。`

type upgradeClient struct {
	lastBackupStage string
	lastBackupAt    time.Time
	call            func(context.Context, upgrade.ProtocolRequest) (upgrade.ProtocolResponse, error)
	in              io.Reader
	out             io.Writer
	registration    string
	interval        time.Duration
}

func runManualUpgrade(ctx context.Context, args []string, input io.Reader, output io.Writer) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	socket := fs.String("socket", "", "本机升级助手套接字")
	registration := fs.String("registration", "", "本机升级助手注册文件")
	fs.Usage = func() { _, _ = fmt.Fprintln(fs.Output(), manualHelp) }
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 || fs.Arg(0) == "help" {
		_, err := fmt.Fprintln(output, manualHelp)
		return err
	}
	if *socket == "" {
		return errors.New("请通过安装目录中的 uvp-gb28181-ctl 脚本执行 upgrade")
	}
	client := upgradeClient{
		in: input, out: output, registration: *registration, interval: 500 * time.Millisecond,
		call: func(ctx context.Context, req upgrade.ProtocolRequest) (upgrade.ProtocolResponse, error) {
			return upgrade.CallUnix(ctx, *socket, req)
		}}
	return client.run(ctx, fs.Args())
}

func (c *upgradeClient) request(ctx context.Context, req upgrade.ProtocolRequest) (upgrade.ProtocolResponse, error) {
	req.Protocol = upgrade.UpdaterProtocolVersion
	if err := req.Validate(); err != nil {
		return upgrade.ProtocolResponse{}, err
	}
	// A slow fsync can hold the state lock for seconds. The helper can also
	// restart between two polls. Follow the same record, never retry apply,
	// rollback or cancel here, and stop immediately on a definitive rejection.
	read := req.Action == upgrade.ActionGetTask || req.Action == upgrade.ActionGetImport || req.Action == upgrade.ActionStatus
	if read {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
	}
	response, err := c.call(ctx, req)
	for attempt := 1; read && (response.StateLockBusy() || (err != nil && req.Action != upgrade.ActionStatus)); attempt++ {
		if attempt == 4 {
			_, _ = fmt.Fprintln(c.out, "正在重新读取升级状态，未重复提交操作。")
		}
		if waitErr := c.pause(ctx); waitErr != nil {
			return response, fmt.Errorf("等待升级助手响应已中止: %w", waitErr)
		}
		response, err = c.call(ctx, req)
	}
	if err != nil {
		return response, fmt.Errorf("无法读取本机升级助手响应，请检查助手状态: %w", err)
	}
	if !response.OK {
		return response, fmt.Errorf("升级助手拒绝请求: %s", response.Error)
	}
	task := response.Task
	if task == nil && response.Status != nil {
		task = response.Status.ActiveTask
		if task == nil && len(response.Status.Tasks) > 0 {
			task = &response.Status.Tasks[0]
		}
	}
	if task != nil {
		r := response.Backups.For(task.TaskID)
		if r != nil && (r.Stage != "planned" || task.Phase == upgrade.PhaseAwaitingConfirmation || task.Phase == upgrade.PhaseStopping || task.Phase == upgrade.PhaseBackingUp) {
			c.printBackup(r)
		}
	}
	return response, nil
}

func (c *upgradeClient) printBackup(r *upgrade.BackupReport) {
	if r == nil {
		return
	}
	stage := r.TaskID + "-" + r.Stage + "-" + r.Method
	if c.lastBackupStage == stage && (r.Stage == "planned" || r.Stage == "complete" || r.Stage == "failed" || time.Since(c.lastBackupAt) < 2*time.Second) {
		return
	}
	c.lastBackupStage, c.lastBackupAt = stage, time.Now()
	if r.Stage == "planned" {
		db := "外置数据库按实际导出量统计"
		if r.Dialect == "sqlite" {
			db = "SQLite 将在停写后备份"
			if r.PlannedDatabaseBytes > 0 {
				db = "SQLite 约 " + humanStorage(r.PlannedDatabaseBytes)
			}
		}
		_, _ = fmt.Fprintf(c.out, "备份预估   %s   其他文件 %d 个，共 %s。默认录像与截图原地保留。\n", db, r.PlannedFiles, humanStorage(r.PlannedFileBytes))
		c.printBackupParts(r)
		return
	}
	label := map[string]string{"files": "备份配置与数据", "database": "备份数据库", "program": "备份旧程序", "complete": "备份写入完成", "failed": "备份未完成"}[r.Stage]
	if r.Method == "pages" && r.Stage == "database" && r.PlannedDatabaseBytes > 0 {
		_, _ = fmt.Fprintf(c.out, "%s   %s / %s   已用 %.1f 秒\n", label, humanStorage(r.DatabaseBytes), humanStorage(r.PlannedDatabaseBytes), float64(r.ElapsedMS)/1000)
		return
	}
	_, _ = fmt.Fprintf(c.out, "%s   数据库 %s   其他文件 %d 个，共 %s   已用 %.1f 秒\n", label, humanStorage(r.DatabaseBytes), r.Files, humanStorage(r.FileBytes), float64(r.ElapsedMS)/1000)
	if r.Stage == "complete" || r.Stage == "failed" {
		c.printBackupParts(r)
		if r.DatabaseBytes > 0 {
			method := map[string]string{"pages": "SQLite 分页备份", "compact": "SQLite 紧凑备份", "dump": "外置数据库导出"}[r.Method]
			if method != "" {
				fmt.Fprintf(c.out, "  %s   %s   %.1f 秒\n", method, humanStorage(r.DatabaseBytes), float64(r.DatabaseMS)/1000)
			}
		}
	}
}

func (c *upgradeClient) printBackupParts(r *upgrade.BackupReport) {
	for _, item := range []struct {
		label string
		part  upgrade.BackupPart
	}{
		{"配置", r.Config}, {"数据文件", r.Data}, {"旧版程序", r.Program},
	} {
		if p := item.part; r.Stage == "planned" {
			if p.PlannedFiles > 0 {
				fmt.Fprintf(c.out, "  %s   %d 个文件   %s\n", item.label, p.PlannedFiles, humanStorage(p.PlannedBytes))
			}
		} else if p.Files > 0 || p.Bytes > 0 {
			fmt.Fprintf(c.out, "  %s   %d 个文件   %s   %.1f 秒\n", item.label, p.Files, humanStorage(p.Bytes), float64(p.ElapsedMS)/1000)
		}
	}
}

func humanStorage(n uint64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	scale := float64(n)
	for _, u := range []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"} {
		scale /= 1024
		if scale < 1024 {
			if n >= 1<<30 {
				return strings.TrimSuffix(fmt.Sprintf("%.2f", scale), "0") + " " + u
			}
			return fmt.Sprintf("%.1f %s", scale, u)
		}
	}
	return fmt.Sprintf("%d B", n)
}

func (c *upgradeClient) run(ctx context.Context, args []string) error {
	if len(args) == 0 || len(args) > 2 {
		return errors.New(manualHelp)
	}
	switch args[0] {
	case "storage":
		if len(args) != 1 {
			return errors.New(manualHelp)
		}
		return c.storage(ctx)
	case "status":
		if len(args) == 2 {
			task, err := c.task(ctx, args[1])
			if err != nil {
				return err
			}
			c.printTask(task)
			return nil
		}
		res, err := c.request(ctx, upgrade.ProtocolRequest{Action: upgrade.ActionStatus})
		if err != nil {
			return err
		}
		if res.Status == nil {
			return errors.New("助手未提供升级状态")
		}
		_, _ = fmt.Fprintf(c.out, "部署方式 %s   当前版本 %s   构建 %s\n", res.Status.Deployment, res.Status.CurrentVersion, res.Status.CurrentBuildID)
		if res.Status.RollbackTaskID != "" {
			_, _ = fmt.Fprintln(c.out, "当前任务需要人工恢复，请核实诊断信息后执行 upgrade rollback", res.Status.RollbackTaskID)
		}
		if res.Status.ActiveTask != nil {
			c.printTask(*res.Status.ActiveTask)
		} else if len(res.Status.Tasks) > 0 {
			c.printTask(res.Status.Tasks[0])
		} else {
			_, _ = fmt.Fprintln(c.out, "暂无升级任务")
		}
		return nil
	case "cancel", "apply", "rollback":
		if len(args) != 2 {
			return errors.New(manualHelp)
		}
		if args[0] == "cancel" {
			_, err := c.request(ctx, upgrade.ProtocolRequest{Action: upgrade.ActionCancel, TaskID: args[1]})
			if err == nil {
				_, _ = fmt.Fprintln(c.out, "已取消任务", args[1])
			}
			return err
		}
		task, err := c.task(ctx, args[1])
		if err != nil {
			return err
		}
		c.printTask(task)
		return c.confirm(ctx, task, args[0] == "rollback")
	case "prepare":
		if len(args) != 2 {
			return errors.New(manualHelp)
		}
	default:
		if len(args) != 1 {
			return errors.New(manualHelp)
		}
	}
	task, err := c.prepare(ctx, args[len(args)-1])
	if err != nil {
		return err
	}
	if len(args) == 2 {
		_, _ = fmt.Fprintf(c.out, "准备完成，服务继续运行。应用请执行 upgrade apply %s，取消请执行 upgrade cancel %s\n", task.TaskID, task.TaskID)
		return nil
	}
	return c.confirm(ctx, task, false)
}

func (c *upgradeClient) prepare(ctx context.Context, path string) (upgrade.TaskRecord, error) {
	var empty upgrade.TaskRecord
	if !strings.HasSuffix(strings.ToLower(path), ".upgrade.tar") {
		return empty, errors.New("请选择签名的 .upgrade.tar 离线升级包，完整安装包不能用于此命令")
	}
	info, err := os.Stat(path)
	if err != nil {
		return empty, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > upgrade.MaxUploadSize {
		return empty, errors.New("升级包必须为非空普通文件，且不超过 8 GiB")
	}
	registration, err := upgrade.ReadRegistration(c.registration)
	if err != nil {
		return empty, fmt.Errorf("无法读取升级助手注册信息，请先正常启动平台: %w", err)
	}
	if registration.Deployment != "standalone" && registration.Deployment != "systemd" {
		return empty, errors.New("此命令仅支持绿色包")
	}
	layout, err := registration.Layout()
	if err != nil {
		return empty, err
	}
	if err = layout.Validate(); err != nil {
		return empty, err
	}
	inbox, err := registration.StagingInbox(layout.State)
	if err != nil {
		return empty, err
	}
	st, err := c.request(ctx, upgrade.ProtocolRequest{Action: upgrade.ActionStatus})
	if err != nil {
		return empty, err
	}
	if st.Status == nil || !st.Status.OfflineImport || st.Status.Deployment != registration.Deployment {
		return empty, errors.New("当前实例未就绪或未启用离线导入")
	}
	if active := st.Status.ActiveTask; active != nil {
		c.printTask(*active)
		return empty, errors.New("请先处理已有任务，未创建新任务")
	}
	f, err := os.Open(path)
	if err != nil {
		return empty, err
	}
	_, _ = fmt.Fprintln(c.out, "正在导入并校验签名、平台和文件摘要，业务继续运行。")
	uploaded, err := upgrade.WriteInboxUpload(ctx, inbox, f)
	_ = f.Close()
	if err != nil {
		return empty, err
	}
	token := filepath.Base(uploaded)
	// A lost reply is ambiguous. Resolve the same token; never submit the file twice.
	res, err := c.request(ctx, upgrade.ProtocolRequest{Action: upgrade.ActionImport, InboxToken: token})
	if err != nil {
		if res.Protocol != 0 && !res.OK {
			_ = os.Remove(uploaded)
			return empty, err
		}
		found, probeErr := c.request(ctx, upgrade.ProtocolRequest{Action: upgrade.ActionGetImport, ImportID: token})
		if probeErr != nil {
			return empty, err
		}
		res = found
	}
	if res.Import == nil || res.Import.InboxToken != token || res.Import.ImportID == "" {
		return empty, errors.New("助手未返回匹配的导入记录")
	}
	job := res.Import
	for job.Phase == upgrade.ImportPhaseQueued || job.Phase == upgrade.ImportPhaseVerifying {
		if err := c.pause(ctx); err != nil {
			return empty, err
		}
		next, err := c.request(ctx, upgrade.ProtocolRequest{Action: upgrade.ActionGetImport, ImportID: job.ImportID})
		if err != nil {
			return empty, err
		}
		if next.Import == nil || next.Import.ImportID != job.ImportID || next.Import.InboxToken != token {
			return empty, errors.New("导入任务不匹配")
		}
		job = next.Import
	}
	if job.Phase != upgrade.ImportPhaseSucceeded || job.Staged == nil {
		return empty, fmt.Errorf("升级包校验失败: %s", job.Error)
	}
	artifact := job.Staged
	_, _ = fmt.Fprintf(c.out, "已校验 %s   构建 %s   %s/%s\nSHA-256 %s\n", artifact.Version, artifact.BuildID, artifact.OS, artifact.Arch, artifact.SHA256)
	req := upgrade.ProtocolRequest{Action: upgrade.ActionCreateTask, Create: &upgrade.CreateTaskRequest{Actor: "local-cli", IdempotencyKey: "cli-" + job.ImportID, TargetDigest: artifact.SHA256}}
	created, err := c.request(ctx, req)
	if err != nil && created.Protocol == 0 && ctx.Err() == nil {
		created, err = c.request(ctx, req)
	}
	if err != nil {
		return empty, err
	}
	if created.Task == nil || created.Task.TaskID == "" || created.Task.TargetDigest != artifact.SHA256 {
		return empty, errors.New("助手未返回匹配的升级任务，请用 upgrade status 核对")
	}
	prepared, err := c.waitTask(ctx, *created.Task, upgrade.PhaseAwaitingConfirmation)
	if err != nil {
		return empty, err
	}
	if prepared.BuildID != artifact.BuildID || prepared.Version != artifact.Version || prepared.TargetDigest != artifact.SHA256 {
		return empty, errors.New("准备结果与导入的升级包不一致，拒绝应用")
	}
	return prepared, nil
}

func (c *upgradeClient) task(ctx context.Context, id string) (upgrade.TaskRecord, error) {
	res, err := c.request(ctx, upgrade.ProtocolRequest{Action: upgrade.ActionGetTask, TaskID: id})
	if err != nil {
		return upgrade.TaskRecord{}, err
	}
	if res.Task == nil || res.Task.TaskID != id {
		return upgrade.TaskRecord{}, errors.New("助手返回的任务 ID 不匹配")
	}
	return *res.Task, nil
}

func (c *upgradeClient) confirm(ctx context.Context, task upgrade.TaskRecord, rollback bool) error {
	want := upgrade.PhaseSucceeded
	action := upgrade.ActionApply
	confirmation := task.Version
	if rollback {
		if !upgrade.CanRequestRollback(task) {
			return errors.New("该任务不允许回退")
		}
		st, err := c.request(ctx, upgrade.ProtocolRequest{Action: upgrade.ActionStatus})
		if err != nil {
			return err
		}
		if st.Status == nil || st.Status.RollbackTaskID != task.TaskID {
			return errors.New("助手未授权恢复该任务，请检查当前版本和维护状态")
		}
		action = upgrade.ActionRollback
		want = upgrade.PhaseRolledBack
		confirmation = "ROLLBACK"
	} else if task.Phase != upgrade.PhaseAwaitingConfirmation || task.Version == "" || task.BuildID == "" || task.TargetDigest == "" {
		return errors.New("任务尚未就绪或已执行，未提交应用")
	}
	if rollback {
		_, _ = fmt.Fprintln(c.out, "将尝试恢复本次切换前的版本，可能恢复升级前的数据库快照。")
	}
	_, _ = fmt.Fprintf(c.out, "操作会中断视频和录像。请确认已备份，在 5 分钟内输入 %s 并回车确认，其他输入不执行：", confirmation)
	promptCtx, stop := context.WithTimeout(ctx, 5*time.Minute)
	defer stop()
	input := make(chan string, 1)
	go func() {
		reader := bufio.NewScanner(c.in)
		if reader.Scan() {
			input <- strings.TrimSpace(reader.Text())
		} else {
			input <- ""
		}
	}()
	select {
	case <-promptCtx.Done():
		return fmt.Errorf("确认已超时或中止，未执行。请用 upgrade status %s 核对任务", task.TaskID)
	case typed := <-input:
		if promptCtx.Err() != nil {
			return errors.New("确认已超时或中止，未执行")
		}
		if typed != confirmation {
			return fmt.Errorf("未提交操作。请用 upgrade status %s 查看，准备中的任务可用 upgrade cancel %s 取消", task.TaskID, task.TaskID)
		}
	}
	current, err := c.task(ctx, task.TaskID)
	if err != nil {
		return err
	}
	if !sameUpgradeTarget(task, current) || current.Phase != task.Phase || current.Committed != task.Committed || current.FailurePhase != task.FailurePhase {
		return errors.New("任务发生变化，拒绝执行，请重新确认")
	}
	req := upgrade.ProtocolRequest{Action: action, TaskID: task.TaskID}
	if !rollback {
		req.Confirmation = true
		req.TargetDigest = task.TargetDigest
	}
	result, err := c.request(ctx, req)
	if err != nil && result.Protocol != 0 {
		return err
	}
	// Do not repeat an apply after a disconnected socket, even if no reply arrived.
	if err != nil {
		_, _ = fmt.Fprintln(c.out, "未收到提交响应，正在核对原任务。")
	}
	if result.Task != nil {
		if !sameUpgradeTarget(task, *result.Task) {
			return errors.New("助手返回的升级目标与确认的目标不一致，请核对原任务")
		}
		current = *result.Task
	}
	_, err = c.waitTask(ctx, current, want)
	return err
}

// Fetching records may not yet carry a version or a build ID. Once supplied,
// neither field may change during confirmation, apply, or recovery.
func sameUpgradeTarget(prev, next upgrade.TaskRecord) bool {
	return prev.TaskID == next.TaskID && prev.TargetDigest == next.TargetDigest &&
		(prev.Version == "" || prev.Version == next.Version) &&
		(prev.BuildID == "" || prev.BuildID == next.BuildID)
}

func (c *upgradeClient) pause(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(c.interval):
		return nil
	}
}

func (c *upgradeClient) printTask(task upgrade.TaskRecord) {
	_, _ = fmt.Fprintf(c.out, "任务 %s", task.TaskID)
	if task.Version != "" {
		_, _ = fmt.Fprintf(c.out, "   目标 %s", task.Version)
	}
	if task.BuildID != "" {
		_, _ = fmt.Fprintf(c.out, "   构建 %s", task.BuildID)
	}
	_, _ = fmt.Fprintln(c.out, "   阶段", task.ReportedPhase())
	if task.Phase == upgrade.PhaseSucceeded {
		if task.Committed {
			_, _ = fmt.Fprintln(c.out, "升级已提交")
		} else {
			_, _ = fmt.Fprintln(c.out, "助手尚未确认提交，请继续核对任务")
		}
	}
	if task.Error != "" {
		_, _ = fmt.Fprintln(c.out, "诊断", task.Error)
	}
}

func (c *upgradeClient) waitTask(ctx context.Context, task upgrade.TaskRecord, want upgrade.TaskPhase) (upgrade.TaskRecord, error) {
	var previous upgrade.TaskPhase
	started := time.Now()
	for {
		if previous != task.Phase {
			c.printTask(task)
			previous = task.Phase
		}
		switch task.Phase {
		case want:
			switch want {
			case upgrade.PhaseSucceeded:
				if !task.Committed {
					return task, errors.New("助手未确认提交，不能判定升级成功")
				}
				_, _ = fmt.Fprintln(c.out, "升级成功，版本", task.Version)
			case upgrade.PhaseRolledBack:
				_, _ = fmt.Fprintln(c.out, "回退完成")
			}
			return task, nil
		case upgrade.PhaseRolledBack:
			return task, errors.New("升级未成功，已恢复旧版本，请查看任务诊断")
		case upgrade.PhaseFailed:
			if task.ReportedPhase() == "cancelled" {
				return task, errors.New("升级已取消，未提交停服")
			}
			if want == upgrade.PhaseAwaitingConfirmation {
				switch task.FailurePhase {
				case upgrade.PhaseFetching, upgrade.PhaseVerifying, upgrade.PhasePreparing:
					return task, errors.New("升级包准备失败，未提交停服，请检查任务诊断")
				}
			}
			return task, fmt.Errorf("任务失败，请用 upgrade status %s 查看诊断", task.TaskID)
		case upgrade.PhaseSucceeded:
			return task, fmt.Errorf("任务已由其他操作完成，请用 upgrade status %s 核对结果", task.TaskID)
		case upgrade.PhaseRecoveryRequired:
			if want != upgrade.PhaseRolledBack || time.Since(started) > 30*time.Second {
				return task, fmt.Errorf("需要人工恢复，请用 upgrade status %s 核对结果", task.TaskID)
			}
		case upgrade.PhaseAwaitingConfirmation:
			if time.Since(started) > 10*time.Second {
				return task, fmt.Errorf("应用尚未确认，请查看 upgrade status %s", task.TaskID)
			}
		}
		if err := c.pause(ctx); err != nil {
			return task, fmt.Errorf("已停止等待，后台任务不会自动取消，请用 upgrade status %s 确认: %w", task.TaskID, err)
		}
		next, err := c.task(ctx, task.TaskID)
		if err != nil {
			return task, fmt.Errorf("暂时无法确认结果，请用 upgrade status %s 核对: %w", task.TaskID, err)
		}
		if !sameUpgradeTarget(task, next) {
			return task, errors.New("升级任务的目标发生变化，请核对原任务")
		}
		task = next
	}
}
