//go:build !android && !ios

package nodes

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

// stderrTail 取 stderr 末尾（错误信息通常在最后），截断到 500 字符。
// 被 build_spec.go 的 Python terminal 节点共用。
func stderrTail(s string) string {
	const max = 500
	if len(s) > max {
		return "..." + s[len(s)-max:]
	}
	if s == "" {
		return "(空)"
	}
	return s
}

// terminalCreateIn 是 Terminal Create 节点的 JSON 输入。
type terminalCreateIn struct {
	Command string `json:"command"`
	Name    string `json:"name"`
}

func init() {
	paramInput := graph.Parameter{
		ID:      "input",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnInput},
		Default: `{"command":"python server.py","name":"server"}`,
	}
	paramLog := graph.Parameter{
		ID:      "log",
		Kind:    graph.ParamString,
		Connect: []graph.ParamConnect{graph.ConnOutput},
		Default: "",
	}
	manager.Register(&graph.NodeSpec{
		ID:                 "Exec--Terminal--Create",
		RequiredPermission: graph.PermissionDangerous,
		Name:               "Terminal Create",
		Description:        `input: {"command":"...","name":"..."}. name is the resource key for read.`,
		Plist: []*graph.Parameter{
			&paramInput,
			&paramLog,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			// 软错误：设 log 并返回 nil（不中断 run，下游可读 log 判断成败）。
			fail := logFail(ctx, paramLog.ID)
			var in terminalCreateIn
			raw := ctx.Get(paramInput.ID).(json.RawMessage)
			if err := json.Unmarshal(raw, &in); err != nil {
				return fail("bad input json: " + err.Error())
			}
			if in.Command == "" {
				return fail("command is required")
			}
			if in.Name == "" {
				return fail("name is required")
			}
			id := "terminal:" + in.Name

			// 同 name 已存在 → 销毁旧进程再启动（重跑复用同一终端）
			if nRT.RecourceHas(id) {
				rec, _ := nRT.RecourceGet(id)
				if old, ok := rec.(*graph.TerminalServer); ok {
					old.Close()
				}
				nRT.RecourceDelete(id)
			}

			t, err := graph.NewTerminalServer(nRT.GetProjectDir(), in.Command, id)
			if err != nil {
				return fail(fmt.Sprintf("failed to start process: %v", err))
			}

			// 启动检查：常驻进程若在宽限期内退出，视为启动失败（路径错/解释器不存在/脚本语法错等）。
			select {
			case <-t.Done():
				t.Close()
				return fail(fmt.Sprintf("process exited immediately after start (stderr: %s)", stderrTail(t.Stderr.String())))
			case <-time.After(500 * time.Millisecond):
			case <-nRT.GetRtCtx().Done():
				t.Close()
				return nRT.GetRtCtx().Err()
			}

			nRT.RecourceSet(t)
			return fail(fmt.Sprintf("started terminal %q (pid %d)", in.Name, t.Cmd.Process.Pid))
		},
	})
}
