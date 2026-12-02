package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
	"github.com/noddock/noddock/runtime/tool"
	"github.com/noddock/noddock/runtime/tool/fo"
)

const contextTable = "context_message"

func init() {
	paramDbAddr := graph.Parameter{
		ID:      "db_addr",
		Name:    "db addr",
		Kind:    graph.ParamString,
		Default: "context",
	}
	paramWrite := graph.Parameter{
		ID:      "write",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnInput},
		Default: "[]",
	}
	paramRead := graph.Parameter{
		ID:      "read",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnOutput},
		Default: "[]",
	}

	manager.Register(&graph.NodeSpec{
		ID:          "DB--Context",
		Name:        "DB Context",
		Description: `LLM context storage (one row per message, append-only). Write if "write" input is connected (OpenAI []message); read (OpenAI messages, id-ordered) if "read" output is connected. Columns role/content/tool_calls/tool_call_id allow direct SQL querying.`,
		Plist: []*graph.Parameter{
			&paramDbAddr,
			&paramWrite,
			&paramRead,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			dbAddr := ctx.Get(paramDbAddr.ID).(string)
			if !strings.HasSuffix(dbAddr, ".sqlite") {
				dbAddr += ".sqlite"
			}
			abs, err := fo.GetPath(dbAddr, nRT.GetPID(), false, true)
			if err != nil {
				return fmt.Errorf("DB--Context: %w", err)
			}

			id := "db:" + dbAddr
			var conn *dbConn
			if nRT.RecourceHas(id) {
				if v, err := nRT.RecourceGet(id); err == nil {
					conn, _ = v.(*dbConn)
				}
			}
			if conn == nil {
				var err error
				conn, err = openDB("sqlite", abs)
				if err != nil {
					return fmt.Errorf("DB--Context: failed to open database: %w", err)
				}
				conn.id = id
				nRT.RecourceSet(conn)
			}

			if err := ensureContextTable(nRT.GetRtCtx(), conn); err != nil {
				return fmt.Errorf("DB--Context: failed to create table: %w", err)
			}

			now := time.Now().UTC().Format(time.RFC3339)

			// write 有上游连接 → 写入；read 有下游连接 → 读取（非互斥，先 write 后 read）。
			if nRT.UpstreamCount(paramWrite.ID) > 0 {
				input := ctx.Get(paramWrite.ID).(json.RawMessage)
				if err := writeMessages(nRT, conn, input, now); err != nil {
					return err
				}
			}
			if nRT.DownstreamCount(paramRead.ID) > 0 {
				if err := readMessages(ctx, nRT, conn); err != nil {
					return err
				}
			}
			return nil
		},
	})
}

// writeMessages 把 OpenAI []message 逐条存一行（一行 = 一条完整消息）。
func writeMessages(nRT graph.NodeRunTool, conn *dbConn, input json.RawMessage, now string) error {
	var messages []struct {
		Role       string           `json:"role"`
		Content    json.RawMessage  `json:"content"`
		ToolCalls  []graph.ToolCall `json:"tool_calls"`
		ToolCallID string           `json:"tool_call_id"`
	}
	if err := json.Unmarshal(input, &messages); err != nil {
		return fmt.Errorf("DB--Context: write input must be an OpenAI []message array: %w", err)
	}

	for _, msg := range messages {
		toolCallsStr := ""
		if len(msg.ToolCalls) > 0 {
			b, err := json.Marshal(msg.ToolCalls)
			if err != nil {
				return err
			}
			toolCallsStr = string(b)
		}
		if _, err := conn.exec(nRT.GetRtCtx(),
			fmt.Sprintf("INSERT INTO %s (role, content, tool_calls, tool_call_id, created) VALUES (?, ?, ?, ?, ?)", contextTable),
			[]any{msg.Role, contentToString(msg.Content), toolCallsStr, msg.ToolCallID, now}); err != nil {
			return err
		}
	}
	return nil
}

// readMessages 按 id 顺序读出全量，拼回 OpenAI []message 输出到 read 参数。
func readMessages(ctx *graph.Context, nRT graph.NodeRunTool, conn *dbConn) error {
	out, err := conn.query(nRT.GetRtCtx(),
		fmt.Sprintf("SELECT role, content, tool_calls, tool_call_id FROM %s ORDER BY id", contextTable),
		nil)
	if err != nil {
		return err
	}

	messages := make([]map[string]any, 0)
	for _, row := range out["rows"].([]map[string]any) {
		role := ctxToStr(row["role"])
		m := map[string]any{"role": role, "content": ctxToStr(row["content"])}
		if tc := ctxToStr(row["tool_calls"]); tc != "" {
			var tcs []graph.ToolCall
			if err := json.Unmarshal([]byte(tc), &tcs); err == nil {
				m["tool_calls"] = tcs
			}
		}
		if id := ctxToStr(row["tool_call_id"]); id != "" {
			m["tool_call_id"] = id
		}
		messages = append(messages, m)
	}
	ctx.Set("read", tool.Any2JsonRaw(messages))
	return nil
}

// contentToString 把 JSON content 转纯字符串（string→字符串，null/空→""，其他→原 JSON）。
func contentToString(content json.RawMessage) string {
	if len(content) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(content, &s); err == nil {
		return s
	}
	return string(content)
}

// ctxToStr 把 any 转成 string（nil→""）。
func ctxToStr(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

// ensureContextTable 建表（如果不存在）。一行 = 一条消息。
func ensureContextTable(ctx context.Context, conn *dbConn) error {
	_, err := conn.exec(ctx, `
CREATE TABLE IF NOT EXISTS `+contextTable+` (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	role         TEXT NOT NULL,
	content      TEXT NOT NULL DEFAULT '',
	tool_calls   TEXT NOT NULL DEFAULT '',
	tool_call_id TEXT NOT NULL DEFAULT '',
	created      TEXT NOT NULL
);`, nil)
	return err
}
