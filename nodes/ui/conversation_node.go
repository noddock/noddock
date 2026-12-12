package nodes

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/noddock/noddock/runtime/eventbus"
	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

func init() {

	param_messages := graph.Parameter{
		ID:   "messages",
		Kind: graph.ParamJSON,
		Default: `[
			{"role": "system", "content": "You are a helpful assistant!"}
		]`,
		Connect: []graph.ParamConnect{graph.ConnInput, graph.ConnOutput},
	}
	// append：增量消息（单条），Run 时追加到 messages 末尾。
	// 只有 append 输入有上游连接（nRT.UpstreamCount > 0）时才追加（list 写法）。
	// 上游节点每次产生新消息时设置 append，conversation 节点追加它。
	param_append := graph.Parameter{
		ID:      "append",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnInput},
		Default: `null`,
	}
	param_stream_in := graph.Parameter{
		ID:      "stream_in",
		Kind:    graph.ParamStream,
		Default: graph.NewStream[string](),
		Connect: []graph.ParamConnect{graph.ConnInput},
	}
	param_chat_workflow := graph.Parameter{
		ID:      "chat_workflow",
		Kind:    graph.ParamString,
		Default: "",
	}
	param_compressWorkflow := graph.Parameter{
		ID:      "compress_workflow",
		Kind:    graph.ParamString,
		Default: "",
	}
	// workspace：前端可选的工作目录（绝对路径）。作为输出透传给下游 exec/文件节点的 workspace 输入，
	// 让模型处理指定文件夹内的文件。ConnOutput+ConnEdit（非 ConnInput，避免 gate 节点 run）。
	param_workspace := graph.Parameter{
		ID:      "workspace",
		Kind:    graph.ParamString,
		Default: "",
		Connect: []graph.ParamConnect{graph.ConnOutput, graph.ConnEdit},
	}
	manager.Register(&graph.NodeSpec{
		ID:          "UI--Conversation",
		Name:        "Conversation",
		Description: `A conversation UI node: manages messages, triggers run/compress workflows, streams LLM output.`,
		Plist: []*graph.Parameter{
			&param_messages,
			&param_append,
			&param_stream_in,
			&param_chat_workflow,
			&param_compressWorkflow,
			&param_workspace,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			// 1. history 契约校验（必须是 JSON 数组）
			raw := ctx.Get(param_messages.ID).(json.RawMessage)
			var msgs []any
			if err := json.Unmarshal(raw, &msgs); err != nil {
				return err
			}

			// 2. append：将 append 输入（单条消息）追加到 messages 末尾。
			//    只有 append 输入有上游连接时才追加（nRT.UpstreamCount > 0，list 写法）。
			if nRT.UpstreamCount(param_append.ID) > 0 {
				appendRaw := ctx.Get(param_append.ID).(json.RawMessage)
				var item any
				if err := json.Unmarshal(appendRaw, &item); err != nil {
					return err
				}
				msgs = append(msgs, item)
			}

			// 3. 规范化写回（触发前端 update 同步）
			v, _ := json.Marshal(msgs)
			ctx.Set(param_messages.ID, json.RawMessage(v))

			// 4. workspace 透传：前端/属性设置的 workspace 作为输出传递给下游 exec/文件节点。
			// 放在 early return 之前，确保无论 stream 是否打开都激活输出线。
			ctx.Set(param_workspace.ID, ctx.Get(param_workspace.ID))

			// 5. LLM 流式预览：上游流打开时泵增量到 sandbox，流关闭即结束。
			in := ctx.Get(param_stream_in.ID).(*graph.Stream[string])
			if !in.IsOpen() {
				return nil
			}

			// 6. 通知前端 sandbox 建立 LLM 流式预览连接（经 Wails Stream）
			nodeKey := fmt.Sprintf("chat_stream_%s", uuid.New())
			nRT.NotifySiblingsNewStream(nodeKey, param_stream_in.ID)

			inCh := in.Subscribe()
			in.Ready()

			for {
				select {
				case delta, ok := <-inCh:
					if !ok {
						eventbus.Emit(nodeKey, eventbus.Event{Type: eventbus.EventSSEClose, Payload: map[string]any{}})
						return nil
					}
					eventbus.Emit(nodeKey, eventbus.Event{Type: eventbus.EventLLMChunk, Delta: delta})
				case <-nRT.GetRtCtx().Done():
					return nRT.GetRtCtx().Err()
				}
			}

		},
		ExecProperty: &graph.ExecProperty{
			CustomRenderPath: "/assets/templates/conversation.html",
		},
	})
}
