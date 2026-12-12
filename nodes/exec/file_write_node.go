package nodes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

// writeIn 是 Write 节点的 JSON 输入（参考 DSH write 工具）。
type writeIn struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func init() {
	paramInput := graph.Parameter{
		ID:      "input",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnInput},
		Default: `{"path":"output.txt","content":"hello"}`,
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
		ID:                 "Exec--File--Write",
		Name:               "File Write",
		RequiredPermission: graph.PermissionDangerous,
		Description:        `input: {"path":"file.txt","content":"..."}`,
		Plist: []*graph.Parameter{
			&paramInput,
			&paramWorkspace,
			&paramLog,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			fail := logFail(ctx, paramLog.ID)
			var in writeIn
			raw := ctx.Get(paramInput.ID).(json.RawMessage)
			if err := json.Unmarshal(raw, &in); err != nil {
				return fail("bad input json: " + err.Error())
			}
			workspace := resolveWorkspaceDir(nRT, ctx.Get(paramWorkspace.ID).(string))
			filePath, err := resolveFilePath(workspace, in.Path)
			if err != nil {
				return fail(err.Error())
			}
			if dir := filepath.Dir(filePath); dir != "" {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return fail(err.Error())
				}
			}
			if err := os.WriteFile(filePath, []byte(in.Content), 0o644); err != nil {
				return fail(err.Error())
			}
			ctx.Set(paramLog.ID, "wrote "+strconv.Itoa(len([]byte(in.Content)))+" bytes to "+in.Path)
			return nil
		},
	})
}
