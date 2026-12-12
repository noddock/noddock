//go:build !android && !ios

package nodes

import (
	"fmt"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

func init() {
	paramName := graph.Parameter{
		ID:      "name",
		Kind:    graph.ParamString,
		Connect: []graph.ParamConnect{graph.ConnInput, graph.ConnEdit},
		Default: "server",
	}
	paramLog := graph.Parameter{
		ID:      "log",
		Kind:    graph.ParamString,
		Connect: []graph.ParamConnect{graph.ConnOutput},
		Default: "",
	}
	manager.Register(&graph.NodeSpec{
		ID:                 "Exec--Terminal--Read",
		RequiredPermission: graph.PermissionRisk,
		Name:               "Terminal Read",
		Description:        `Reads the output (stdout+stderr, incremental) of a persistent terminal started by Terminal Create. Input: name (the terminal name).`,
		Plist: []*graph.Parameter{
			&paramName,
			&paramLog,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			name, _ := ctx.Get(paramName.ID).(string)
			if name == "" {
				ctx.Set(paramLog.ID, "name is required")
				return fmt.Errorf("name is required")
			}
			id := "terminal:" + name
			if !nRT.RecourceHas(id) {
				ctx.Set(paramLog.ID, fmt.Sprintf("terminal %q not found (start it with Terminal Create first)", name))
				return fmt.Errorf("terminal %q not found", name)
			}
			rec, _ := nRT.RecourceGet(id)
			t, ok := rec.(*graph.TerminalServer)
			if !ok {
				ctx.Set(paramLog.ID, fmt.Sprintf("terminal %q is not a TerminalServer resource", name))
				return fmt.Errorf("terminal %q is not a TerminalServer resource", name)
			}
			if !t.Alive() {
				ctx.Set(paramLog.ID, fmt.Sprintf("terminal %q is not alive (process exited)", name))
				return fmt.Errorf("terminal %q is not alive", name)
			}
			// 非阻塞增量读（stdout+stderr 合并，取后清空）。
			out := t.ReadStdout()
			if out == "" {
				out = "(no new output)"
			}
			ctx.Set(paramLog.ID, out)
			return nil
		},
	})
}
