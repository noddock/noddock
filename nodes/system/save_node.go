package nodes

import (
	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

func init() {
	paramThen := graph.Parameter{
		ID:      "then",
		Kind:    graph.ParamLogic,
		Connect: []graph.ParamConnect{graph.ConnInput, graph.ConnOutput},
		Default: "",
	}

	manager.Register(&graph.NodeSpec{
		ID:          "System--Save",
		Name:        "Save",
		Description: "Saves the current project to disk (persists all node params / graph changes). \n then: logic output (activated when the save succeeds, for downstream sequencing). \n A save failure is a run error.",
		Plist: []*graph.Parameter{
			&paramThen,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			if err := nRT.Save(); err != nil {
				return err
			}
			ctx.Set(paramThen.ID, "start")
			return nil
		},
	})
}
