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
	param_end := graph.Parameter{
		ID:      "end",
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
		ID:          "Core--Calculator--StringEnd",
		Name:        "String End",
		Description: "Checks whether a string ends with a given suffix. \n string: the input string (ConnInput). \n end: the suffix to match (ConnEdit, empty matches any). \n true: activates if the string ends with the suffix; false: activates otherwise.",
		Plist: []*graph.Parameter{
			&param_string,
			&param_end,
			&param_true,
			&param_false,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			s, _ := ctx.Get(param_string.ID).(string)
			end, _ := ctx.Get(param_end.ID).(string)
			if strings.HasSuffix(s, end) {
				ctx.Set(param_true.ID, "activate")
			} else {
				ctx.Set(param_false.ID, "activate")
			}
			return nil
		},
	})
}
