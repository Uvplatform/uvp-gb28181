package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	u "uvplatform.com/uvp-gb28181/internal/upgrade"
)

func readyManualTask() u.TaskRecord {
	return u.TaskRecord{TaskID: strings.Repeat("a", 32), Version: "1.2.15", BuildID: "1.2.15-test", TargetDigest: strings.Repeat("f", 64), Phase: u.PhaseAwaitingConfirmation}
}

func TestUpgradeManualImportAndConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name, input                     string
		prepare, loseReply, apply, fail bool
	}{
		{name: "prepare only", prepare: true}, {name: "decline", input: "N\n", fail: true}, {name: "EOF", fail: true},
		{name: "typed version", input: "1.2.15\r\n", apply: true}, {name: "lost import, create and apply replies", input: "1.2.15\n", apply: true, loseReply: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			inbox := filepath.Join(root, "customer-inbox")
			require.NoError(t, os.MkdirAll(inbox, 0700))
			reg := secureRegistrationPath(t)
			require.NoError(t, writeRegistration(reg, u.Registration{Deployment: "standalone", Standalone: u.RegisteredLayout{Root: root}, StagingRoot: inbox}))
			archive := filepath.Join(root, "带 空格.upgrade.tar")
			require.NoError(t, os.WriteFile(archive, []byte("fixture bytes"), 0600))
			ready := readyManualTask()
			job := u.ImportRecord{ImportID: strings.Repeat("c", 32), Phase: u.ImportPhaseQueued}
			var out bytes.Buffer
			var imports, creates, applies int
			var uploaded string
			cli := upgradeClient{in: strings.NewReader(tc.input), out: &out, registration: reg, interval: time.Millisecond}
			cli.call = func(ctx context.Context, req u.ProtocolRequest) (u.ProtocolResponse, error) {
				require.NoError(t, req.Validate())
				r := u.ProtocolResponse{Protocol: u.UpdaterProtocolVersion, OK: true}
				task := ready
				switch req.Action {
				case u.ActionStatus:
					r.Status = &u.ControlStatus{Deployment: "standalone", OfflineImport: true}
				case u.ActionImport:
					imports++
					uploaded = req.InboxToken
					contents, err := os.ReadFile(filepath.Join(inbox, uploaded))
					require.NoError(t, err)
					require.Equal(t, "fixture bytes", string(contents))
					job.InboxToken = uploaded
					if tc.loseReply {
						return u.ProtocolResponse{}, io.ErrUnexpectedEOF
					}
					r.Import = &job
				case u.ActionGetImport:
					if tc.loseReply {
						require.Equal(t, uploaded, req.ImportID)
					} else {
						require.Equal(t, job.ImportID, req.ImportID)
					}
					job.Phase = u.ImportPhaseSucceeded
					job.Staged = &u.StagedArtifact{Version: ready.Version, BuildID: ready.BuildID, SHA256: ready.TargetDigest, OS: "linux", Arch: "amd64"}
					r.Import = &job
				case u.ActionCreateTask:
					creates++
					require.Equal(t, "cli-"+job.ImportID, req.Create.IdempotencyKey)
					require.Equal(t, ready.TargetDigest, req.Create.TargetDigest)
					if tc.loseReply && creates == 1 {
						return u.ProtocolResponse{}, io.ErrUnexpectedEOF
					}
					task.Phase = u.PhaseFetching
					r.Task = &task
				case u.ActionGetTask:
					require.Equal(t, ready.TaskID, req.TaskID)
					if applies > 0 {
						task.Phase = u.PhaseSucceeded
						task.Committed = true
					}
					r.Task = &task
				case u.ActionApply:
					applies++
					require.Equal(t, ready.TaskID, req.TaskID)
					require.Equal(t, ready.TargetDigest, req.TargetDigest)
					require.True(t, req.Confirmation)
					if tc.loseReply {
						return u.ProtocolResponse{}, io.ErrUnexpectedEOF
					}
					task.Phase = u.PhaseStopping
					r.Task = &task
				default:
					t.Fatalf("unexpected request: %s", req.Action)
				}
				return r, nil
			}
			args := []string{archive}
			if tc.prepare {
				args = []string{"prepare", archive}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			err := cli.run(ctx, args)
			if tc.fail {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, 1, imports)
			if tc.loseReply {
				require.Equal(t, 2, creates)
			} else {
				require.Equal(t, 1, creates)
			}
			if tc.apply {
				require.Equal(t, 1, applies)
				require.Contains(t, out.String(), "升级成功")
			} else {
				require.Zero(t, applies)
				require.NotContains(t, out.String(), "升级成功")
			}
			require.Contains(t, out.String(), ready.TaskID)
			require.FileExists(t, archive)
		})
	}
}

func TestUpgradeManualRejectsInvalidInputsBeforeContactingHelper(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "empty.upgrade.tar")
	require.NoError(t, os.WriteFile(empty, nil, 0600))
	dir := filepath.Join(root, "dir.upgrade.tar")
	require.NoError(t, os.MkdirAll(dir, 0700))
	c := upgradeClient{call: func(context.Context, u.ProtocolRequest) (u.ProtocolResponse, error) {
		t.Fatal("contacted helper")
		return u.ProtocolResponse{}, nil
	}}
	for _, args := range [][]string{nil, {"pkg.zip"}, {"pkg.tar.gz"}, {dir}, {empty}, {"apply"}, {"apply", "missing"}, {"cancel", "bad"}, {"prepare"}, {"prepare", "incomplete"}, {"rollback", "bad"}, {"--yes", "1.2.15"}} {
		require.Error(t, c.run(context.Background(), args), args)
	}
}

func TestUpgradeManualRejectsConfirmationDrift(t *testing.T) {
	for _, change := range []string{"build", "phase", "version", "digest", "id", "commit", "rejected", "wrong response", "uncommitted", "rolled back"} {
		t.Run(change, func(t *testing.T) {
			task := readyManualTask()
			var calls int
			cli := upgradeClient{in: strings.NewReader(task.Version + "\n"), out: io.Discard, interval: time.Millisecond}
			cli.call = func(_ context.Context, req u.ProtocolRequest) (u.ProtocolResponse, error) {
				r := u.ProtocolResponse{Protocol: 1, OK: true}
				v := task
				switch req.Action {
				case u.ActionGetTask:
					switch change {
					case "build":
						v.BuildID += "x"
					case "version":
						v.Version += "x"
					case "phase":
						v.Phase = u.PhaseFailed
					case "digest":
						v.TargetDigest = strings.Repeat("3", 64)
					case "id":
						v.TaskID = strings.Repeat("4", 32)
					case "commit":
						v.Committed = true
					}
				case u.ActionApply:
					calls++
					switch change {
					case "rejected":
						return u.ProtocolResponse{Protocol: 1, Error: "busy"}, nil
					case "wrong response":
						v.Phase = u.PhaseSucceeded
						v.Committed = true
						v.BuildID = "wrong"
					case "uncommitted":
						v.Phase = u.PhaseSucceeded
					case "rolled back":
						v.Phase = u.PhaseRolledBack
					default:
						t.Fatal("applied a changed task")
					}
				default:
					t.Fatal(req.Action)
				}
				r.Task = &v
				return r, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			require.Error(t, cli.confirm(ctx, task, false))
			require.LessOrEqual(t, calls, 1)
		})
	}
}

func TestUpgradeManualRecoveryAndCancel(t *testing.T) {
	task := readyManualTask()
	cli := upgradeClient{in: strings.NewReader("ROLLBACK\n"), out: io.Discard, interval: time.Millisecond}
	var actions []u.Action
	cli.call = func(_ context.Context, req u.ProtocolRequest) (u.ProtocolResponse, error) {
		actions = append(actions, req.Action)
		v := task
		switch req.Action {
		case u.ActionStatus:
			return u.ProtocolResponse{Protocol: 1, OK: true, Status: &u.ControlStatus{RollbackTaskID: task.TaskID, ActiveTask: &v}}, nil
		case u.ActionGetTask:
		case u.ActionRollback:
			v.Phase = u.PhaseRolledBack
		case u.ActionCancel:
			v.Phase = u.PhaseFailed
		default:
			return u.ProtocolResponse{}, errors.New("unexpected action")
		}
		return u.ProtocolResponse{Protocol: 1, OK: true, Task: &v}, nil
	}
	ctx := context.Background()
	require.NoError(t, cli.run(ctx, []string{"cancel", task.TaskID}))
	require.Equal(t, []u.Action{u.ActionCancel}, actions)
	task.Phase = u.PhaseFailed
	task.FailurePhase = u.PhaseStopping
	require.Error(t, cli.run(ctx, []string{"rollback", task.TaskID}))
	require.NotContains(t, actions, u.ActionRollback)
	task.Phase = u.PhaseRecoveryRequired
	require.NoError(t, cli.run(ctx, []string{"rollback", task.TaskID}))
	require.Contains(t, actions, u.ActionRollback)
}

func TestUpgradeManualFollowsOriginalTaskDuringSlowWrites(t *testing.T) {
	task := readyManualTask()
	var out bytes.Buffer
	client := upgradeClient{in: strings.NewReader(task.Version + "\n"), out: &out, interval: time.Millisecond}
	applied, reads := 0, 0
	client.call = func(_ context.Context, req u.ProtocolRequest) (u.ProtocolResponse, error) {
		require.Equal(t, task.TaskID, req.TaskID)
		res := u.ProtocolResponse{OK: true, Protocol: 1}
		next := task
		switch req.Action {
		case u.ActionApply:
			applied++
			next.Phase = u.PhaseStopping
		case u.ActionGetTask:
			if applied != 0 {
				reads++
				switch {
				case reads <= 12:
					return u.ProtocolResponse{Protocol: 1, Error: "upgrade state lock is busy"}, nil
				case reads == 13:
					return u.ProtocolResponse{}, io.ErrUnexpectedEOF
				default:
					next.Committed, next.Phase = true, u.PhaseSucceeded
				}
			}
		default:
			t.Fatal(req.Action)
		}
		res.Task = &next
		return res, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, client.run(ctx, []string{"apply", task.TaskID}))
	require.Equal(t, 1, applied)
	require.Equal(t, 14, reads)
	require.Contains(t, out.String(), "升级成功")
}

func TestUpgradeManualDoesNotRetryRejectionOrMutation(t *testing.T) {
	task := readyManualTask()
	for _, tc := range []struct {
		args    []string
		message string
	}{
		{[]string{"status", task.TaskID}, "task not found"},
		{[]string{"cancel", task.TaskID}, "upgrade state lock is busy"},
	} {
		var calls int
		client := upgradeClient{out: io.Discard, interval: time.Millisecond}
		client.call = func(context.Context, u.ProtocolRequest) (u.ProtocolResponse, error) {
			calls++
			return u.ProtocolResponse{Protocol: 1, Error: tc.message}, nil
		}
		require.Error(t, client.run(context.Background(), tc.args))
		require.Equal(t, 1, calls)
	}
}

func TestManualResultsDistinguishPreparationFailureAndCommit(t *testing.T) {
	var out bytes.Buffer
	client := upgradeClient{out: &out}
	task := readyManualTask()
	task.Phase, task.FailurePhase, task.Error = u.PhaseFailed, u.PhasePreparing, "insufficient disk space"
	_, err := client.waitTask(context.Background(), task, u.PhaseAwaitingConfirmation)
	require.ErrorContains(t, err, "未提交停服")
	require.NotContains(t, err.Error(), "awaiting_confirmation")
	require.Contains(t, out.String(), task.Error)

	out.Reset()
	task.FailurePhase = u.PhaseStopping
	_, err = client.waitTask(context.Background(), task, u.PhaseAwaitingConfirmation)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "未提交停服")

	out.Reset()
	task = readyManualTask()
	task.Phase = u.PhaseSucceeded
	client.printTask(task)
	require.Contains(t, out.String(), "尚未确认提交")
	require.NotContains(t, out.String(), "升级已提交")
	out.Reset()
	task.Committed = true
	client.printTask(task)
	require.Contains(t, out.String(), "升级已提交")
}
