package nodes

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

// DeepSeek Web Search 节点：调用 DeepSeek /v1/tools/search 网页搜索 API。
// JSON 输入 + 单一 JSON 输出：成功 {"results":[...],"total":N}，错误 {"error":"..."}。
// API key 走 vault ref，endpoint 默认 DeepSeek 官方。
func init() {
	// 输入：JSON（搜索内容参数，不含配置）。
	paramInput := graph.Parameter{
		ID:      "input",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnInput},
		Default: `{"query":""}`,
	}
	// 配置：api（vault ref，与 chat 节点一致）+ endpoint（API 地址）。
	paramAPI := graph.Parameter{
		ID:      "api",
		Kind:    graph.ParamString,
		Default: "",
	}
	paramEndpoint := graph.Parameter{
		ID:      "endpoint",
		Kind:    graph.ParamString,
		Default: "https://api.deepseek.com/v1/tools/search",
	}
	// 输出：单一 JSON（成功 {"results":[...],"total":N}，错误 {"error":"..."}）。
	paramOutput := graph.Parameter{
		ID:      "output",
		Kind:    graph.ParamJSON,
		Connect: []graph.ParamConnect{graph.ConnOutput},
		Default: `{}`,
	}

	manager.Register(&graph.NodeSpec{
		ID:          "LLM--DeepSeek--WebSearch",
		Name:        "DeepSeek Web Search",
		Description: `input (JSON): {"query","count"?,"need_content"?,"ori_question"?} \n   query: 1-128 chars (site:/-site:/quoted phrases). count: 1-50 (0=API default 10). need_content: fetch page content. ori_question: original question (optional). \n output (JSON): success {"results":[{title,url,snippet,summary,content,site_name,date,authority,rerank_score}...],"total":N}; error {"error":"..."}.`,
		Plist: []*graph.Parameter{
			&paramInput,
			&paramAPI,
			&paramEndpoint,
			&paramOutput,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			// fail: 错误进 output JSON（{"error":"..."}），不中断 run。
			fail := func(msg string) error {
				data, _ := json.Marshal(map[string]string{"error": msg})
				ctx.Set(paramOutput.ID, json.RawMessage(data))
				return nil
			}
			// ok: 成功进 output JSON（{"results":[...],"total":N}）。
			ok := func(results json.RawMessage, total int) error {
				data, _ := json.Marshal(struct {
					Results json.RawMessage `json:"results"`
					Total   int             `json:"total"`
				}{Results: results, Total: total})
				ctx.Set(paramOutput.ID, json.RawMessage(data))
				return nil
			}

			// 1. 解析输入（搜索内容）+ 读取配置（api/endpoint 独立参数）。
			var in struct {
				Query       string `json:"query"`
				Count       int    `json:"count"`
				NeedContent bool   `json:"need_content"`
				OriQuestion string `json:"ori_question"`
			}
			raw := ctx.Get(paramInput.ID).(json.RawMessage)
			if err := json.Unmarshal(raw, &in); err != nil {
				return fail("bad input json: " + err.Error())
			}
			if in.Query == "" {
				return fail("query is required")
			}
			// api：vault ref（独立参数，与 chat 节点一致）。
			apiRef, _ := ctx.Get(paramAPI.ID).(string)
			if apiRef == "" {
				return fail("api (vault ref) is required")
			}
			api, err := nRT.VaultLookup(apiRef)
			if err != nil {
				return fail("failed to resolve api key: " + err.Error())
			}
			// endpoint：独立参数（默认官方）。
			endpoint, _ := ctx.Get(paramEndpoint.ID).(string)
			if endpoint == "" {
				endpoint = "https://api.deepseek.com/v1/tools/search"
			}

			// 2. 构建请求
			reqBody := struct {
				Query       string `json:"query"`
				Count       int    `json:"count,omitempty"`
				OriQuestion string `json:"ori_question,omitempty"`
				NeedContent bool   `json:"need_content,omitempty"`
			}{
				Query:       in.Query,
				Count:       in.Count, // 0 被 omitempty 省略 → API 默认 10
				OriQuestion: in.OriQuestion,
				NeedContent: in.NeedContent, // false 被省略 → API 默认 false
			}
			data, err := json.Marshal(reqBody)
			if err != nil {
				return fail("failed to marshal request: " + err.Error())
			}

			// 3. 发送请求
			req, err := http.NewRequestWithContext(nRT.GetRtCtx(), "POST", endpoint, bytes.NewReader(data))
			if err != nil {
				return fail("failed to build request: " + err.Error())
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+api)

			client := &http.Client{Timeout: 0} // 长请求靠 ctx 取消
			resp, err := client.Do(req)
			if err != nil {
				return fail("request failed: " + err.Error())
			}
			defer resp.Body.Close()

			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				return fail("server returned " + strconv.Itoa(resp.StatusCode) + ": " + string(body))
			}

			// 4. 解析响应（results 原样透传，保留全部字段）
			var result struct {
				Results json.RawMessage `json:"results"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				return fail("failed to parse response: " + err.Error())
			}
			if len(result.Results) == 0 {
				result.Results = json.RawMessage(`[]`)
			}
			var items []json.RawMessage
			if err := json.Unmarshal(result.Results, &items); err != nil {
				return fail("results is not an array: " + err.Error())
			}

			// 5. 输出
			return ok(result.Results, len(items))
		},
	})
}
