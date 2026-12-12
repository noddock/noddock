package internet

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/mail"
	"github.com/noddock/noddock/runtime/graph"
	"github.com/noddock/noddock/runtime/manager"
)

func init() {
	param_query := graph.Parameter{
		ID:      "query",
		Kind:    graph.ParamJSON,
		Default: `{"filter": "", "limit": 10}`,
		Connect: []graph.ParamConnect{graph.ConnInput},
	}

	param_email := graph.Parameter{
		ID:      "email",
		Kind:    graph.ParamString,
		Default: "",
	}
	param_password := graph.Parameter{
		ID:      "password",
		Name:    "password app (Vault)",
		Kind:    graph.ParamString,
		Default: "",
	}
	param_imap_host := graph.Parameter{
		ID:      "imap_host",
		Kind:    graph.ParamString,
		Default: "imap.gmail.com",
	}
	param_imap_port := graph.Parameter{
		ID:      "imap_port",
		Kind:    graph.ParamString,
		Default: "993",
	}
	param_folder := graph.Parameter{
		ID:         "folder",
		Kind:       graph.ParamString,
		Default:    "INBOX",
		Selections: []string{"INBOX", "Sent", "Drafts", "Trash", "Spam", "Archive"},
	}

	param_emails := graph.Parameter{
		ID:      "emails",
		Kind:    graph.ParamJSON,
		Default: `[]`,
		Connect: []graph.ParamConnect{graph.ConnOutput},
	}
	param_log := graph.Parameter{
		ID:      "log",
		Kind:    graph.ParamString,
		Default: "",
		Connect: []graph.ParamConnect{graph.ConnOutput},
	}

	manager.Register(&graph.NodeSpec{
		ID:          "Internet--Email--EmailRead",
		Name:        "Email Read",
		Description: `input: {"limit":10, "filter":""}. Password should be saved at Vault`,
		Plist: []*graph.Parameter{
			&param_query,
			&param_email,
			&param_password,
			&param_imap_host,
			&param_imap_port,
			&param_folder,
			&param_emails,
			&param_log,
		},
		Run: func(ctx *graph.Context, nRT graph.NodeRunTool) error {
			email := ctx.Get(param_email.ID).(string)
			password := ctx.Get(param_password.ID).(string)
			imapHost := ctx.Get(param_imap_host.ID).(string)
			imapPort := ctx.Get(param_imap_port.ID).(string)
			folder := ctx.Get(param_folder.ID).(string)

			if email == "" {
				return fmt.Errorf("email address is required")
			}
			if password == "" {
				return fmt.Errorf("password is required")
			}

			// 1. 解析 query JSON（filter + limit，默认 limit=10）
			var query struct {
				Filter string `json:"filter"`
				Limit  int    `json:"limit"`
			}
			queryRaw := ctx.Get(param_query.ID).(json.RawMessage)
			if err := json.Unmarshal(queryRaw, &query); err != nil {
				return fmt.Errorf("invalid query: %w", err)
			}
			if query.Limit <= 0 {
				query.Limit = 10
			}

			// 2. 解析 vault 引用（password 可能是 vault key）
			if resolved, err := nRT.VaultLookup(password); err == nil {
				password = resolved
			}

			// 3. 连接 IMAP 服务器（implicit TLS）
			address := imapHost + ":" + imapPort
			client, err := imapclient.DialTLS(address, nil)
			if err != nil {
				return fmt.Errorf("imap dial %s: %w", address, err)
			}
			defer client.Close()

			// 4. 登录
			if err := client.Login(email, password).Wait(); err != nil {
				return fmt.Errorf("imap login: %w", err)
			}

			// 5. 选择文件夹
			if _, err := client.Select(folder, nil).Wait(); err != nil {
				return fmt.Errorf("imap select %s: %w", folder, err)
			}

			// 6. 搜索（filter 解析为 SearchCriteria；空 filter 用 SINCE 1970 匹配全部，
			criteria := parseFilter(query.Filter)
			data, err := client.UIDSearch(criteria, nil).Wait()
			if err != nil {
				return fmt.Errorf("imap search: %w", err)
			}
			uids := numSetToUIDs(data.All)

			// 7. 取最新 limit 个 UID（UID 升序，取最后 limit 个）
			if len(uids) > query.Limit {
				uids = uids[len(uids)-query.Limit:]
			}
			if len(uids) == 0 {
				ctx.Set(param_emails.ID, json.RawMessage(`[]`))
				ctx.Set(param_log.ID, "no emails found")
				return nil
			}

			// 8. Fetch（envelope + internal date + text body）
			uidSet := uidsToUIDSet(uids)
			fetchCmd := client.Fetch(uidSet, &imap.FetchOptions{
				Envelope:     true,
				InternalDate: true,
				BodySection: []*imap.FetchItemBodySection{
					{Specifier: imap.PartSpecifierText, Peek: true},
				},
			})
			bufs, err := fetchCmd.Collect()
			if err != nil {
				return fmt.Errorf("imap fetch: %w", err)
			}

			// 9. 解析为 JSON（body 用 go-message 解析 MIME，取 text/plain 解码后正文）
			emails := make([]map[string]any, 0, len(bufs))
			for _, buf := range bufs {
				m := map[string]any{}
				if buf.Envelope != nil {
					m["subject"] = buf.Envelope.Subject
					m["date"] = buf.Envelope.Date.Format(time.RFC3339)
					m["from"] = addrList(buf.Envelope.From)
					m["to"] = addrList(buf.Envelope.To)
				}
				if !buf.InternalDate.IsZero() {
					m["internal_date"] = buf.InternalDate.Format(time.RFC3339)
				}
				// body：解析 MIME，取 text/plain 部分（解码后）
				for _, sec := range buf.BodySection {
					if len(sec.Bytes) > 0 {
						if body := extractTextPlain(sec.Bytes); body != "" {
							m["body"] = body
						}
						break
					}
				}
				emails = append(emails, m)
			}

			v, _ := json.Marshal(emails)
			ctx.Set(param_emails.ID, json.RawMessage(v))
			ctx.Set(param_log.ID, fmt.Sprintf("fetched %d emails from %s/%s", len(emails), email, folder))
			return nil
		},
	})
}

// parseFilter 把 filter 字符串解析为 SearchCriteria。
// 空 filter → SINCE 1970-01-01（匹配全部；go-imap 空 criteria 不写条件 → 无效 SEARCH）。
// "from:xxx"、"subject:xxx" → header filter；其他=全文搜索。
func parseFilter(filter string) *imap.SearchCriteria {
	filter = strings.TrimSpace(filter)
	if filter == "" {
		// 匹配全部邮件（SINCE 1970-01-01）
		return &imap.SearchCriteria{
			Since: time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC),
		}
	}
	if strings.HasPrefix(filter, "from:") {
		return &imap.SearchCriteria{
			Header: []imap.SearchCriteriaHeaderField{{Key: "From", Value: strings.TrimPrefix(filter, "from:")}},
		}
	}
	if strings.HasPrefix(filter, "subject:") {
		return &imap.SearchCriteria{
			Header: []imap.SearchCriteriaHeaderField{{Key: "Subject", Value: strings.TrimPrefix(filter, "subject:")}},
		}
	}
	// 默认：全文搜索
	return &imap.SearchCriteria{Text: []string{filter}}
}

// numSetToUIDs 把 NumSet 接口转为 UID 切片（升序）。
func numSetToUIDs(ns imap.NumSet) []imap.UID {
	if ns == nil {
		return nil
	}
	if uidSet, ok := ns.(imap.UIDSet); ok {
		var uids []imap.UID
		for _, r := range uidSet {
			for i := r.Start; i <= r.Stop; i++ {
				uids = append(uids, i)
			}
		}
		return uids
	}
	return nil
}

// uidsToUIDSet 把 UID 切片转为 UIDSet。
func uidsToUIDSet(uids []imap.UID) imap.UIDSet {
	if len(uids) == 0 {
		return nil
	}
	set := make(imap.UIDSet, 0, len(uids))
	for _, uid := range uids {
		set = append(set, imap.UIDRange{Start: uid, Stop: uid})
	}
	return set
}

// addrList 把 []imap.Address 转为 "Name <addr>" 字符串切片。
func addrList(addrs []imap.Address) []string {
	if len(addrs) == 0 {
		return nil
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		addr := a.Addr()
		if a.Name != "" {
			out = append(out, fmt.Sprintf("%s <%s>", a.Name, addr))
		} else {
			out = append(out, addr)
		}
	}
	return out
}

// extractTextPlain 解析 MIME 邮件，返回 text/plain 部分的解码后正文（去掉 boundary/HTML/attachment 噪音）。
func extractTextPlain(raw []byte) string {
	reader, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	for {
		part, err := reader.NextPart()
		if err != nil {
			break // io.EOF 或其他错误
		}
		ct := part.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "text/plain") {
			body, err := io.ReadAll(part.Body)
			if err != nil {
				return ""
			}
			return string(body)
		}
	}
	return ""
}
