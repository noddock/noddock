package nodes

import (
	"bytes"
	"encoding/json"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

func init() {
	param_json := graph.Parameter{
		ID:      "json",
		Kind:    graph.ParamJSON,
		Default: "{}",
		Connect: []graph.ParamConnect{graph.ConnInput},
	}

	param_list := graph.Parameter{
		ID:      "list",
		Kind:    graph.ParamJSON,
		Default: "[]",
		Connect: []graph.ParamConnect{graph.ConnOutput},
	}

	manager.Register(&graph.NodeSpec{
		ID:          "Core--Format--Json2List",
		Name:        "Json to List",
		Description: "Wraps a JSON value into a list: {} -> [{}]. If the input is already a list it is kept as-is (idempotent). Useful for turning a single chat reply into a messages list.",
		Plist: []*graph.Parameter{
			&param_json,
			&param_list,
		},
		Run: func(ctx *graph.Context, _ graph.NodeRunTool) error {
			input := ctx.Get(param_json.ID).(json.RawMessage)
			trimmed := bytes.TrimSpace(input)
			// 已是数组 → 原样返回（幂等）
			if len(trimmed) > 0 && trimmed[0] == '[' {
				ctx.Set(param_list.ID, input)
				return nil
			}
			// 非数组 → 包一层
			ctx.Set(param_list.ID, json.RawMessage("["+string(trimmed)+"]"))
			return nil
		},
	})
}
