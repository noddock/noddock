package nodes

import (
	"strings"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

func init() {
	param_string := graph.Parameter{
		ID:      "string",
		Kind:    graph.ParamString,
		Default: "",
		Connect: []graph.ParamConnect{graph.ConnInput},
	}
	param_start := graph.Parameter{
		ID:      "start",
		Kind:    graph.ParamString,
		Default: "",
		Connect: []graph.ParamConnect{graph.ConnEdit},
	}
	param_true := graph.Parameter{
		ID:      "true",
		Kind:    graph.ParamLogic,
		Default: "inactivate",
		Connect: []graph.ParamConnect{graph.ConnOutput},
	}
	param_false := graph.Parameter{
		ID:      "false",
		Kind:    graph.ParamLogic,
		Default: "inactivate",
		Connect: []graph.ParamConnect{graph.ConnOutput},
	}

	manager.Register(&graph.NodeSpec{
		ID:          "Core--Calculator--StringStart",
		Name:        "String Start",
		Description: "Checks whether a string starts with a given prefix. \n string: the input string (ConnInput). \n start: the prefix to match (ConnEdit, empty matches any). \n true: activates if the string starts with the prefix; false: activates otherwise.",
		Plist: []*graph.Parameter{
			&param_string,
			&param_start,
			&param_true,
			&param_false,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			s, _ := ctx.Get(param_string.ID).(string)
			start, _ := ctx.Get(param_start.ID).(string)
			if strings.HasPrefix(s, start) {
				ctx.Set(param_true.ID, "activate")
			} else {
				ctx.Set(param_false.ID, "activate")
			}
			return nil
		},
	})
}
