package nodes

import (
	"encoding/json"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
	"github.com/noddock/noddock/runtime/tool"
)

func init() {
	param_messages := graph.Parameter{
		ID:      "messages",
		Kind:    graph.ParamJSON,
		Default: "[]",
		Connect: []graph.ParamConnect{graph.ConnInput, graph.ConnEdit, graph.ConnOutput},
	}
	param_append := graph.Parameter{
		ID:      "append",
		Kind:    graph.ParamJSON,
		Default: "{}",
		Connect: []graph.ParamConnect{graph.ConnInput},
	}
	param_popout := graph.Parameter{
		ID:      "popout",
		Kind:    graph.ParamJSON,
		Default: "{}",
		Connect: []graph.ParamConnect{graph.ConnOutput},
	}

	manager.Register(&graph.NodeSpec{
		ID:          "Core--Container--Messages",
		Name:        "Messages",
		Description: `A list of messages (OpenAI format, including multimodal content with images/files). Same logic as the List node`,
		Plist: []*graph.Parameter{
			&param_messages,
			&param_append,
			&param_popout,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			messagesRaw := ctx.Get(param_messages.ID).(json.RawMessage)
			var messages []any
			if err := json.Unmarshal(messagesRaw, &messages); err != nil {
				return err
			}

			if nRT.UpstreamCount(param_append.ID) > 0 {
				appendRaw := ctx.Get(param_append.ID).(json.RawMessage)
				var item any
				if err := json.Unmarshal(appendRaw, &item); err != nil {
					return err
				}
				messages = append(messages, item)
			}
			if nRT.DownstreamCount(param_popout.ID) > 0 && len(messages) > 0 {
				out := messages[len(messages)-1]
				messages = messages[:len(messages)-1]
				ctx.Set(param_popout.ID, tool.Any2JsonRaw(out))
			}

			messagesData, err := json.Marshal(messages)
			if err != nil {
				return err
			}
			ctx.Set(param_messages.ID, json.RawMessage(messagesData))
			return nil
		},
		ExecProperty: &graph.ExecProperty{
			CustomRenderPath: "/assets/templates/messages.html",
		},
	})
}
