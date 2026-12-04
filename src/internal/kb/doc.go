package kb

import (
	"errors"
	"os"
	"strings"
)

// doc_manage 管理 docs/ 下的方案与计划文档（add/update/delete/list）。
// 这些文档和主题一样进 RULE.md 索引，供模型在团队开发时发现并读取。

type DocReq struct {
	Action   string   `json:"action"`
	Path     string   `json:"path"`
	Title    string   `json:"title"`
	Content  string   `json:"content"`
	Scene    string   `json:"scene"`
	Examples []string `json:"examples"`
	Session  string   `json:"session"`
	UserName string   `json:"userName"`
	// HeaderUser 来自 X-Memory-User 请求头，只在服务端内部使用。
	HeaderUser string `json:"-"`
}

type DocResp struct {
	OK           bool      `json:"ok"`
	Action       string    `json:"action"`
	Path         string    `json:"path,omitempty"`
	Hash         string    `json:"hash,omitempty"`
	Lines        int       `json:"lines,omitempty"`
	IndexUpdated bool      `json:"index_updated,omitempty"`
	Docs         []string  `json:"docs,omitempty"`
	Warnings     []Warning `json:"warnings,omitempty"`
	Hint         string    `json:"hint,omitempty"`
	Next         string    `json:"next,omitempty"`
}

const docsPrefix = "docs/"

func isDocPath(rel string) bool {
	return strings.HasPrefix(rel, docsPrefix) && strings.HasSuffix(rel, ".md")
}

func (s *Service) DocManage(slug string, req DocReq) (*DocResp, *Error) {
	switch req.Action {
	case "add", "update", "delete", "list":
	default:
		return nil, errf("BAD_REQUEST", 400, "action 非法", "action 只能是 add / update / delete / list")
	}
	if e := s.lookupSession(req.Session, slug); e != nil {
		return nil, e
	}
	name, _, e := ResolveUserName(req.UserName, req.HeaderUser, req.Session)
	if e != nil {
		return nil, e
	}
	req.UserName = name

	if req.Action == "list" {
		docs, err := s.st.ListDocs(slug)
		if err != nil {
			return nil, errf("INTERNAL", 500, "列文档失败", err.Error())
		}
		return &DocResp{OK: true, Action: "list", Docs: docs, Hint: "用 memory_read(path) 读取全文；新增或改动请用 doc_manage。"}, nil
	}

	rel := strings.TrimSpace(strings.ReplaceAll(req.Path, "\\", "/"))
	if !isDocPath(rel) {
		return nil, errf("PATH_NOT_ALLOWED", 400, "文档路径必须以 docs/ 开头、以 .md 结尾", "例如 docs/支付重构方案.md；可用 docs/子目录/名称.md 分类。")
	}
	if _, err := s.st.Abs(slug, rel); err != nil {
		return nil, errf("PATH_NOT_ALLOWED", 400, "路径不允许", "不能含 ..、不能以点开头或为绝对路径。")
	}
	if req.Action == "add" && strings.TrimSpace(req.Content) == "" {
		return nil, errf("BAD_REQUEST", 400, "content 必填", "add 需要给出方案/计划全文。")
	}

	unlock := s.st.Lock(slug + "|" + rel)
	defer unlock()
	old, _, rerr := s.st.ReadFile(slug, rel)
	exists := rerr == nil
	oldHash := ""
	if exists {
		oldHash = sha256Hex(old)
	}

	switch req.Action {
	case "add":
		if exists {
			return nil, &Error{Code: "ALREADY_EXISTS", Status: 409, Message: "文档已存在", Hint: "要改内容用 update；要整体重写用 memory_write(mode=replace)。", Extra: map[string]any{"hash": oldHash, "path": rel}}
		}
		if strings.TrimSpace(req.Scene) == "" || strings.TrimSpace(strings.Join(req.Examples, " ")) == "" {
			return nil, &Error{
				Code:    "INDEX_ROW_REQUIRED",
				Status:  409,
				Message: "新增方案/计划必须提供索引行",
				Hint:    "在 scene 写什么场景必须读这份方案，在 examples 给 2~3 个真实提问；服务端会写进 RULE.md 的方案索引。",
				Extra:   map[string]any{"sample": `scene: "涉及支付重构、灰度切换时必须先读", examples: ["支付重构怎么灰度？","旧接口怎么兼容？"]`},
			}
		}
	case "update":
		if !exists {
			return nil, errf("NOT_FOUND", 404, "文档不存在，无法 update", "新建请用 action=add。")
		}
		if strings.TrimSpace(req.Content) == "" {
			return nil, errf("BAD_REQUEST", 400, "content 必填", "update 需要给出修改后的全文。")
		}
	case "delete":
		if !exists {
			return nil, errf("NOT_FOUND", 404, "文档不存在，无法 delete", "")
		}
	}

	switch req.Action {
	case "add", "update":
		if err := s.st.WriteAtomic(slug, rel, []byte(req.Content)); err != nil {
			return nil, errf("INTERNAL", 500, "写入文档失败", err.Error())
		}
	case "delete":
		if err := s.st.Snapshot(slug, rel, old); err != nil {
			return nil, errf("INTERNAL", 500, "写历史快照失败", err.Error())
		}
		if err := s.st.Remove(slug, rel); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, errf("INTERNAL", 500, "删除文档失败", err.Error())
		}
	}

	// 索引行跟随文档：add 必须给场景与举例；update 只在显式给出场景时更新；delete 同步删行。
	indexUpdated, ie := s.syncDocIndex(slug, rel, req)
	if ie != nil {
		return nil, ie
	}

	resp := &DocResp{OK: true, Action: req.Action, Path: rel, IndexUpdated: indexUpdated}
	if req.Action != "delete" {
		resp.Hash = sha256Hex([]byte(req.Content))
		resp.Lines = strings.Count(req.Content, "\n") + 1
		if resp.Lines == 0 || req.Content == "" {
			resp.Lines = 0
		}
	}
	rule, _, _ := s.st.ReadFile(slug, "RULE.md")
	resp.Warnings = s.warnings(slug, string(rule))
	switch req.Action {
	case "add":
		resp.Next = "方案/计划已写入并登记索引；任务结束记得写 journal。"
	case "update":
		resp.Next = "方案有改动时，确认相关主题结论也已同步。"
	case "delete":
		resp.Hint = "已删除并移除索引行，历史快照仍在 .history。"
	}
	return resp, nil
}

// syncDocIndex 维护 RULE.md 的「方案与计划索引」小节，返回是否真的改了索引。
func (s *Service) syncDocIndex(slug, rel string, req DocReq) (bool, *Error) {
	unlock := s.st.Lock(slug + "|RULE.md")
	defer unlock()

	rule, _, err := s.st.ReadFile(slug, "RULE.md")
	if err != nil {
		return false, errf("INTERNAL", 500, "读取 RULE.md 失败", err.Error())
	}
	md := string(rule)
	idx := ParseDocIndex(md)
	_, indexed := idx.Find(rel)

	if req.Action == "delete" {
		if !indexed {
			return false, nil
		}
		md, removed := RemoveRow(md, docIndexHeading, rel)
		if !removed {
			return false, nil
		}
		return s.saveRuleIndex(slug, rule, []byte(md)), nil
	}

	// add 总是登记索引；update 仅在显式给出 scene 时刷新已有索引行。
	scene := strings.TrimSpace(req.Scene)
	if req.Action == "add" && !indexed && scene == "" {
		return false, nil
	}
	if req.Action == "update" && (scene == "" || !indexed) {
		return false, nil
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		content, _, _ := s.st.ReadFile(slug, rel)
		title = titleOf(string(content), rel)
	}
	quoted := make([]string, 0, len(req.Examples))
	for _, ex := range req.Examples {
		ex = strings.TrimSpace(ex)
		if ex == "" {
			continue
		}
		if !strings.HasPrefix(ex, `"`) {
			ex = `"` + ex + `"`
		}
		quoted = append(quoted, ex)
	}
	row := Row{Title: title, Path: rel, Scene: scene, Examples: strings.Join(quoted, " ")}
	if indexed {
		md, _ = RemoveRow(md, docIndexHeading, rel)
	}
	newMD, inserted, ierr := insertRow(md, row, docIndexHeading)
	if ierr != nil || !inserted {
		return false, nil
	}
	return s.saveRuleIndex(slug, rule, []byte(newMD)), nil
}

// saveRuleIndex 写回 RULE.md，并把本项目会话对齐到新的 ruleHash（索引是我们补的）。
func (s *Service) saveRuleIndex(slug string, old, next []byte) bool {
	if err := s.st.Snapshot(slug, "RULE.md", old); err != nil {
		return false
	}
	if err := s.st.WriteAtomic(slug, "RULE.md", []byte(next)); err != nil {
		return false
	}
	if h, e := s.ruleHash(slug); e == nil {
		s.mu.Lock()
		for k, v := range s.sessions {
			if v.project == slug {
				v.ruleHash = h
				s.sessions[k] = v
			}
		}
		s.mu.Unlock()
	}
	return true
}

// ParseDocIndex 解析 RULE.md 中的方案与计划索引。
func ParseDocIndex(md string) Index { return parseIndex(md, docIndexHeading) }
