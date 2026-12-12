package nodes

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/noddock/noddock/runtime/graph"
)

// execLogCap 是 exec 节点输出上限（防大输出刷屏/灌爆上下文）。
const execLogCap = 100 * 1024 // 100KB

// execLogHead 是截断时保留的头部大小（尾部保留其余，错误信息通常在末尾）。
const execLogHead = 4 * 1024 // 4KB

// truncateLog 截断超限输出：保留头部 ~4KB + 尾部 ~96KB，中间插 [truncated] 标记。
// 头尾尽量切在行边界（避免半行/半字符）。未超限原样返回。
func truncateLog(s string) string {
	if len(s) <= execLogCap {
		return s
	}
	head := s[:execLogHead]
	if i := strings.LastIndexByte(head, '\n'); i > 0 {
		head = s[:i+1]
	}
	tailStart := len(s) - (execLogCap - execLogHead)
	if i := strings.IndexByte(s[tailStart:], '\n'); i >= 0 {
		tailStart += i + 1
	}
	tail := s[tailStart:]
	return head + fmt.Sprintf("[... truncated %d bytes: 输出过大，用 head/tail 过滤或重定向到文件再看 ...]\n", len(s)-len(head)-len(tail)) + tail
}

// resolveWorkspaceDir 解析 exec 节点的 workspace 参数为工作目录：
//   - 空 → project 工作区（默认行为）；
//   - 相对路径 → 相对 project 工作区解析；
//   - 绝对路径 → 原样使用（clean 后）。
//
// 两节点均为 PermissionDangerous（用户可信），故不限制必须位于 project 内。
func resolveWorkspaceDir(nRT graph.NodeRunTool, workspace string) string {
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		return nRT.GetProjectDir()
	}
	if filepath.IsAbs(workspace) {
		return filepath.Clean(workspace)
	}
	return filepath.Clean(filepath.Join(nRT.GetProjectDir(), workspace))
}

// resolveFilePath 解析文件路径（相对 workspace，或绝对路径原样）。
func resolveFilePath(workspace, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("path is empty")
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	return filepath.Clean(filepath.Join(workspace, path)), nil
}

// logFail 返回一个"软失败"函数：把 msg 写入 log 参数并返回 nil（不中断 run）。
// 用于 exec/文件节点：错误进 log，run 继续（下游可读 log 判断成败）。
func logFail(ctx *graph.Context, logKey string) func(string) error {
	return func(msg string) error {
		ctx.Set(logKey, msg)
		return nil
	}
}
