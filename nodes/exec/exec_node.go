//go:build !android && !ios

package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

// execIn 是 Exec 节点的 JSON 输入（和 file 节点一致：单个 input JSON）。
// 这样模型 tool call（{command, timeoutMs}）可直接作为 input，无需 GetInt 等节点提取字段
// （模型没发 timeoutMs 时不会因缺 key 中断，节点内用默认值）。
type execIn struct {
	Command   string `json:"command"`   // 完整 shell 命令（必填）
	TimeoutMs *int   `json:"timeoutMs"` // 超时毫秒（可选）；nil=未提供→默认 30000；0=不超时
}

const execDefaultTimeoutMs = 30000 // 默认 30s

func init() {
	paramInput := graph.Parameter{
		ID:      "input",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnInput},
		Default: `{"command":"ls"}`,
	}

	paramWorkspace := graph.Parameter{
		ID:      "workspace",
		Kind:    graph.ParamString,
		Default: "",
	}

	paramLog := graph.Parameter{
		ID:      "log",
		Kind:    graph.ParamString,
		Connect: []graph.ParamConnect{graph.ConnOutput},
		Default: "",
	}

	manager.Register(&graph.NodeSpec{
		ID:                 "Exec--Exec",
		RequiredPermission: graph.PermissionDangerous,
		Name:               "Exec",
		Description:        `Executes a full shell command locally (no whitelist/permission check) \n input: {"command":"...","timeoutMs":30000} — command (required, full shell command) + timeoutMs (optional, milliseconds; omitted = default 30000 = 30s; 0 = no timeout). Output over 100KB is truncated to head+tail.`,
		Plist: []*graph.Parameter{
			&paramInput,
			&paramWorkspace,
			&paramLog,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			// 1. 解析 input JSON（command 必填；timeoutMs 可选，未提供用默认 30000，显式 0 = 不超时）。
			var in execIn
			raw := ctx.Get(paramInput.ID).(json.RawMessage)
			if err := json.Unmarshal(raw, &in); err != nil {
				return fmt.Errorf("Exec: bad input json: %w", err)
			}
			command := in.Command
			if command == "" {
				return fmt.Errorf("Exec: command is empty")
			}
			timeoutMs := execDefaultTimeoutMs
			if in.TimeoutMs != nil {
				timeoutMs = *in.TimeoutMs
			}
			workspace := ctx.Get(paramWorkspace.ID).(string)
			workDir := resolveWorkspaceDir(nRT, workspace)

			// 2. 超时 context：timeoutMs > 0 时从 run context 派生带超时的 context。
			rtCtx := nRT.GetRtCtx()
			var runCtx context.Context
			if timeoutMs > 0 {
				var cancel context.CancelFunc
				runCtx, cancel = context.WithTimeout(rtCtx, time.Duration(timeoutMs)*time.Millisecond)
				defer cancel()
			} else {
				runCtx = rtCtx
			}

			// 3. execute (跨平台 shell + 平台进程属性，见 core/graph/shell.go)。
			//    cmd.Cancel：context 完成（超时/中断）时 kill 整个进程组（含 shell spawn 的子进程）。
			cmd := graph.NewShellCmd(runCtx, command, workDir)
			cmd.Cancel = func() error {
				if cmd.Process == nil {
					return nil
				}
				return graph.KillProcessGroup(cmd.Process.Pid)
			}
			var logBuf lockedBuffer
			cmd.Stdout = &logBuf
			cmd.Stderr = &logBuf // 同一 buffer → stdout/stderr 按到达顺序交错
			err := cmd.Run()
			exitCode := 0
			timedOut := false
			if err != nil {
				if runCtx.Err() == context.DeadlineExceeded {
					// 超时 → 软报错（kill 进程组后 run 继续，让模型处理）
					timedOut = true
				} else if exitErr, ok := err.(*exec.ExitError); ok {
					exitCode = exitErr.ExitCode()
				} else {
					return err
				}
			}
			logText := truncateLog(string(graph.FixEncoding([]byte(logBuf.String()))))
			if timedOut {
				logText += fmt.Sprintf("\n[timeout after %dms]", timeoutMs)
				ctx.Set(paramLog.ID, logText)
				return nil // 软报错，run 继续
			}
			if exitCode != 0 {
				logText += fmt.Sprintf("\n[exit code: %d]", exitCode)
			}
			ctx.Set(paramLog.ID, logText)
			return nil
		},
	})
}
