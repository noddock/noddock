package nodes

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

// readIn 是 Read 节点的 JSON 输入（参考 DSH read 工具）。
type readIn struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"` // 1-based 起始行，默认 1
	Limit  int    `json:"limit"`  // 最多返回行数，默认 2000
}

func init() {
	paramInput := graph.Parameter{
		ID:      "input",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnInput},
		Default: `{"path":"README.md"}`,
	}
	paramWorkspace := graph.Parameter{
		ID:      "workspace",
		Kind:    graph.ParamString,
		Default: "",
	}
	paramLog := graph.Parameter{
		ID:      "log",
		Kind:    graph.ParamString,
		Connect: []graph.ParamConnect{graph.ConnOutput},
		Default: "",
	}

	manager.Register(&graph.NodeSpec{
		ID:                 "Exec--File--Read",
		Name:               "File Read",
		RequiredPermission: graph.PermissionRisk,
		Description:        `input: {"path":"file.txt","offset":1,"limit":2000}`,
		Plist: []*graph.Parameter{
			&paramInput,
			&paramWorkspace,
			&paramLog,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			fail := logFail(ctx, paramLog.ID)
			var in readIn
			raw := ctx.Get(paramInput.ID).(json.RawMessage)
			if err := json.Unmarshal(raw, &in); err != nil {
				return fail("bad input json: " + err.Error())
			}
			if in.Offset <= 0 {
				in.Offset = 1
			}
			if in.Limit <= 0 {
				in.Limit = 2000
			}
			workspace := resolveWorkspaceDir(nRT, ctx.Get(paramWorkspace.ID).(string))
			filePath, err := resolveFilePath(workspace, in.Path)
			if err != nil {
				ctx.Set(paramLog.ID, err.Error())
				return nil
			}

			f, err := os.Open(filePath)
			if err != nil {
				ctx.Set(paramLog.ID, err.Error())
				return nil
			}
			defer f.Close()

			scanner := bufio.NewScanner(f)
			scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
			lines := make([]string, 0, in.Limit)
			lineNo := 0
			for scanner.Scan() {
				lineNo++
				if lineNo < in.Offset {
					continue
				}
				if len(lines) >= in.Limit {
					break
				}
				lines = append(lines, fmt.Sprintf("%d: %s", lineNo, scanner.Text()))
			}
			if err := scanner.Err(); err != nil {
				ctx.Set(paramLog.ID, err.Error())
				return nil
			}
			if len(lines) == 0 {
				ctx.Set(paramLog.ID, "(no lines in range)")
				return nil
			}
			ctx.Set(paramLog.ID, strings.Join(lines, "\n"))
			return nil
		},
	})
}
