package nodes

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

// grepIn 是 Grep 节点的 JSON 输入
type grepIn struct {
	Pattern string `json:"pattern"` // 正则（ripgrep 语法子集，Go RE2）
	Path    string `json:"path"`    // 文件或目录（相对 workspace，或绝对）；空=workspace 根
	Include string `json:"include"` // glob 过滤（如 "*.go"）；空=全部
}

func init() {
	paramInput := graph.Parameter{
		ID:      "input",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnInput},
		Default: `{"pattern":"func "}`,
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
		ID:                 "Exec--File--Grep",
		Name:               "File Grep",
		RequiredPermission: graph.PermissionDangerous,
		Description:        `input: {"pattern":"regex","path":"dir/","include":"*.go"} \n Pattern is Go RE2: no backreferences/lookaround/lookahead — for such patterns use the Exec node (grep -P / node). Skips .git/node_modules; caps at 250 matches.`,
		Plist: []*graph.Parameter{
			&paramInput,
			&paramWorkspace,
			&paramLog,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			fail := logFail(ctx, paramLog.ID)
			var in grepIn
			raw := ctx.Get(paramInput.ID).(json.RawMessage)
			if err := json.Unmarshal(raw, &in); err != nil {
				return fail("bad input json: " + err.Error())
			}
			if in.Pattern == "" {
				return fail("pattern is empty")
			}
			re, err := regexp.Compile(in.Pattern)
			if err != nil {
				return fail("bad pattern: " + err.Error())
			}
			workspace := resolveWorkspaceDir(nRT, ctx.Get(paramWorkspace.ID).(string))

			// 解析搜索目标（文件/目录）。空 path = workspace 根。
			target := strings.TrimSpace(in.Path)
			if target == "" {
				target = workspace
			} else if !filepath.IsAbs(target) {
				target = filepath.Clean(filepath.Join(workspace, target))
			}

			info, err := os.Stat(target)
			if err != nil {
				ctx.Set(paramLog.ID, err.Error())
				return nil
			}

			// 收集要搜索的文件。
			var files []string
			if info.IsDir() {
				err = filepath.WalkDir(target, func(p string, d os.DirEntry, err error) error {
					if err != nil {
						return nil // 跳过不可读条目
					}
					if d.IsDir() {
						name := d.Name()
						if name == ".git" || name == "node_modules" || name == ".DS_Store" {
							return filepath.SkipDir
						}
						return nil
					}
					if in.Include != "" {
						matched, _ := filepath.Match(in.Include, d.Name())
						if !matched {
							return nil
						}
					}
					files = append(files, p)
					return nil
				})
				if err != nil {
					ctx.Set(paramLog.ID, err.Error())
					return nil
				}
			} else {
				files = []string{target}
			}
			sort.Strings(files)

			// 搜索并汇总匹配。
			var out []string
			total := 0
			for _, f := range files {
				matches := grepFile(f, re)
				for _, m := range matches {
					rel, rerr := filepath.Rel(workspace, f)
					if rerr != nil || rel == "." {
						rel = f
					}
					out = append(out, rel+":"+m)
					total++
					if total >= 250 { // 上限，避免超大输出
						break
					}
				}
				if total >= 250 {
					out = append(out, "... (truncated at 250 matches)")
					break
				}
			}
			if len(out) == 0 {
				ctx.Set(paramLog.ID, "(no matches)")
				return nil
			}
			ctx.Set(paramLog.ID, strings.Join(out, "\n"))
			return nil
		},
	})
}

// grepFile 返回单个文件的匹配行（"lineNo: line"）。
func grepFile(path string, re *regexp.Regexp) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		if re.MatchString(line) {
			out = append(out, fmt.Sprintf("%d: %s", lineNo, line))
		}
	}
	return out
}
