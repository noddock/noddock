package nodes

import (
	"strings"

	"github.com/noddock/noddock/runtime/eventbus"
	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

func init() {
	paramIds := graph.Parameter{
		ID:      "ids",
		Kind:    graph.ParamString,
		Default: "",
	}
	paramThen := graph.Parameter{
		ID:      "then",
		Kind:    graph.ParamLogic,
		Connect: []graph.ParamConnect{graph.ConnInput, graph.ConnOutput},
		Default: "",
	}

	manager.Register(&graph.NodeSpec{
		ID:          "System--UpdateNode",
		Name:        "Update Node",
		Description: "Emits a sandbox-update signal for the given node ids (their sandboxes fetch latest params and refresh). \n ids: comma-separated node ids. \n then: logic output (activated when this node runs, for downstream sequencing).",
		Plist: []*graph.Parameter{
			&paramIds,
			&paramThen,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			ids, _ := ctx.Get(paramIds.ID).(string)
			ids = strings.TrimSpace(ids)
			if ids != "" {
				eventbus.Emit(nRT.GetPID(), eventbus.Event{
					Type:    eventbus.EventNodeSandboxUpdated,
					Payload: map[string]any{"nids": ids},
				})
			}
			ctx.Set(paramThen.ID, "start")
			return nil
		},
	})
}
