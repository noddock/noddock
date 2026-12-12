package nodes

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

// mediaMime 根据文件后缀名返回 MIME 类型 + 是否图像。
func mediaMime(path string) (string, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png", true
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".gif":
		return "image/gif", true
	case ".webp":
		return "image/webp", true
	case ".bmp":
		return "image/bmp", true
	case ".pdf":
		return "application/pdf", false
	case ".txt":
		return "text/plain", false
	case ".csv":
		return "text/csv", false
	default:
		return "application/octet-stream", false
	}
}

// addMediaPart 根据 path 的 MIME 类型向 parts 追加 image_url / file part（存路径，非 base64）。
func addMediaPart(parts []any, path *string) []any {
	_, isImage := mediaMime(*path)
	if isImage {
		return append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": *path},
		})
	}
	return append(parts, map[string]any{
		"type": "file",
		"file": map[string]any{"filename": filepath.Base(*path), "file_data": *path},
	})
}

func init() {
	param_message := graph.Parameter{
		ID:      "message",
		Kind:    graph.ParamJSON,
		Default: `{"role": "user", "content": "what is this file"}`,
		Connect: []graph.ParamConnect{graph.ConnInput, graph.ConnOutput},
	}
	param_path := graph.Parameter{
		ID:      "path",
		Kind:    graph.ParamString,
		Default: "",
		Connect: []graph.ParamConnect{graph.ConnInput},
	}
	// workspace：工作目录（绝对路径，可来自 Conversation 节点的 workspace 输出）。
	// 存在且 path 为相对路径时，将 path 解析为 workspace 下的绝对路径。
	// Conn 由用户在编辑器按需设置（默认仅 edit）。
	param_workspace := graph.Parameter{
		ID:      "workspace",
		Kind:    graph.ParamString,
		Default: "",
	}
	// file_exist：文件是否存在（bool 输出）。
	// true = 文件存在（或 URL，视为有效）→ 已添加 media part；false = 文件不存在/无 path → 未添加 media part。
	// 下游节点据此分支（如选择不同的 tool result）。
	param_fileExist := graph.Parameter{
		ID:      "file_exist",
		Kind:    graph.ParamBool,
		Connect: []graph.ParamConnect{graph.ConnOutput},
		Default: false,
	}

	manager.Register(&graph.NodeSpec{
		ID:          "LLM--AddMedia",
		Name:        "Add Media",
		Description: `Adds a media file path to a message content as a multimodal content part. \n input: message (single OpenAI message) + path (file path, relative to project or absolute) + workspace (optional working dir, absolute). \n If workspace is set and path is relative, path is resolved to an absolute path under workspace. \n The path is stored as-is (NOT base64); the Chat node resolves it and converts to base64 at request time (keeps the conversation small). `,
		Plist: []*graph.Parameter{
			&param_message,
			&param_path,
			&param_workspace,
			&param_fileExist,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			// 1. 读取输入
			rawMsg, _ := ctx.Get(param_message.ID).(json.RawMessage)
			path := strings.TrimSpace(ctx.Get(param_path.ID).(string))
			workspace := strings.TrimSpace(ctx.Get(param_workspace.ID).(string))

			// 2. 解析 message（map 保留所有字段，不只 role/content）
			var msg map[string]any
			if err := json.Unmarshal(rawMsg, &msg); err != nil {
				return fmt.Errorf("LLM AddMedia: message must be a JSON object: %w", err)
			}

			// 3. 构建多模态 content 数组：现有 content（string→text part / array→保留）+ media part
			var parts []any
			switch c := msg["content"].(type) {
			case string:
				if c != "" {
					parts = append(parts, map[string]any{"type": "text", "text": c})
				}
			case []any:
				parts = append(parts, c...)
			}

			// 4. path 非空 → 解析 workspace（存在且 path 相对则转绝对路径）+ 检查文件存在
			//    存路径（非 base64）；Chat 节点发请求时读文件转 base64（对话只存路径，体积缩小）
			//    URL（http/https/data）原样存储，不解析 workspace、不检查文件存在（Chat 节点 resolveMediaURL 处理）
			//    只有文件存在（或 URL）才添加 media part；不存在则不加（也不加文字提示），file_exist=false
			fileExist := false
			if path != "" {
				isUrl := strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "data:")
				if isUrl {
					fileExist = true
					parts = addMediaPart(parts, &path)
				} else {
					// 4a. workspace 存在且 path 相对 → 解析为 workspace 下的绝对路径
					if workspace != "" && !filepath.IsAbs(path) {
						path = filepath.Clean(filepath.Join(workspace, path))
					}
					// 4b. 检查文件存在（相对路径解析到项目目录）
					checkPath := path
					if !filepath.IsAbs(checkPath) {
						checkPath = filepath.Join(nRT.GetProjectDir(), checkPath)
					}
					if _, err := os.Stat(checkPath); err == nil {
						// 文件存在 → 添加 media part
						fileExist = true
						parts = addMediaPart(parts, &path)
					}
					// 文件不存在 → fileExist 保持 false，不加 media part（也不加文字提示）
				}
			}

			// 5. 写回整合后的 message（content 变多模态数组，其他字段保留）+ 输出 file_exist
			msg["content"] = parts
			outJson, err := json.Marshal(msg)
			if err != nil {
				return err
			}
			ctx.Set(param_message.ID, json.RawMessage(outJson))
			ctx.Set(param_fileExist.ID, fileExist)
			return nil
		},
	})
}
