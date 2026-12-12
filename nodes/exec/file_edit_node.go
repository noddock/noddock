package nodes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

// editIn 是 Edit 节点的 JSON 输入（参考 DSH edit 工具）。
type editIn struct {
	Path       string `json:"path"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all"` // 默认 false（old_string 必须唯一出现）
}

func init() {
	paramInput := graph.Parameter{
		ID:      "input",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnInput},
		Default: `{"path":"file.txt","old_string":"foo","new_string":"bar"}`,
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
		ID:                 "Exec--File--Edit",
		Name:               "File Edit",
		RequiredPermission: graph.PermissionDangerous,
		Description:        `{"path":"file.txt","old_string":"foo","new_string":"bar","replace_all":false} `,
		Plist: []*graph.Parameter{
			&paramInput,
			&paramWorkspace,
			&paramLog,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			var in editIn
			fail := logFail(ctx, paramLog.ID)
			raw := ctx.Get(paramInput.ID).(json.RawMessage)
			if err := json.Unmarshal(raw, &in); err != nil {
				return fail("bad input json: " + err.Error())
			}
			if in.OldString == "" {
				return fail("old_string is empty")
			}
			workspace := resolveWorkspaceDir(nRT, ctx.Get(paramWorkspace.ID).(string))
			filePath, err := resolveFilePath(workspace, in.Path)
			if err != nil {
				return fail(err.Error())
			}

			content, err := os.ReadFile(filePath)
			if err != nil {
				return fail(err.Error())
			}
			text := string(content)
			count := strings.Count(text, in.OldString)
			if count == 0 {
				return fail("old_string not found in " + in.Path)
			}
			if !in.ReplaceAll && count > 1 {
				return fail("old_string appears " + strconv.Itoa(count) + " times; set replace_all=true or make it unique")
			}

			var newContent string
			if in.ReplaceAll {
				newContent = strings.ReplaceAll(text, in.OldString, in.NewString)
			} else {
				newContent = strings.Replace(text, in.OldString, in.NewString, 1)
			}
			if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
				return fail(err.Error())
			}
			if err := os.WriteFile(filePath, []byte(newContent), 0o644); err != nil {
				return fail(err.Error())
			}
			n := count
			if !in.ReplaceAll {
				n = 1
			}
			ctx.Set(paramLog.ID, "edited "+in.Path+" ("+strconv.Itoa(n)+" replacement(s))")
			return nil
		},
	})
}
