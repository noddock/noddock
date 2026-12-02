package nodes

import (
	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

func init() {
	paramThen := graph.Parameter{
		ID:      "then",
		Kind:    graph.ParamLogic,
		Connect: []graph.ParamConnect{graph.ConnOutput},
		Default: "",
	}

	manager.Register(&graph.NodeSpec{
		ID:          "System--Cancel",
		Name:        "Cancel",
		Description: "Cancels the current workflow run (same as the Cancel button: keeps updated nodes, no rollback). \n then: logic output (activated when this node runs; note the run is cancelled so downstream usually does not continue).",
		Plist: []*graph.Parameter{
			&paramThen,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			// 与 Cancel 按钮一致：rollback=false（保留已更新节点，不回滚）。非运行态 no-op。
			nRT.Interrupt(false)
			ctx.Set(paramThen.ID, "start")
			return nil
		},
	})
}
