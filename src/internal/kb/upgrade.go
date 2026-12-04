package kb

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// upgradeTargetVersion 是「方案/计划知识库」能力对应的记忆 schema 版本。
// 老版本数据目录按旧规则初始化，缺少 docs/、方案索引与相关规则条款，
// 通过 memory_upgrade 幂等对齐到本版本。
const upgradeTargetVersion = "2.0.0"

// UpgradeItem 描述一项升级差异。
type UpgradeItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Needed bool   `json:"needed"`
	Detail string `json:"detail,omitempty"`
}

// UpgradeInfo 随 get_rules 返回，让还不知道升级能力的老客户端也能发现新版本。
type UpgradeInfo struct {
	Needed  bool          `json:"needed"`
	Version string        `json:"version"`
	Items   []UpgradeItem `json:"items,omitempty"`
	Hint    string        `json:"hint,omitempty"`
}

type UpgradeReq struct {
	Action     string `json:"action"` // check | dry_run | apply
	Session    string `json:"session"`
	DryRun     bool   `json:"dry_run,omitempty"`
	HeaderUser string `json:"-"`
}

type UpgradeResp struct {
	OK        bool          `json:"ok"`
	Action    string        `json:"action"`
	Version   string        `json:"version"`
	Needed    bool          `json:"needed"`
	Items     []UpgradeItem `json:"items"`
	Applied   []string      `json:"applied,omitempty"`
	Snapshots []string      `json:"snapshots,omitempty"`
	Hint      string        `json:"hint,omitempty"`
	Next      string        `json:"next,omitempty"`
}

const upgradeHint = "检测到当前项目按旧版本初始化，与最新版能力/规则/目录不一致。" +
	"用户说「升级团队记忆 / 升级记忆 / 对齐规则」时：先 memory_upgrade(action=check) 看差异，" +
	"再 memory_upgrade(action=apply) 幂等升级（自动快照，补齐 docs/ 方案知识库、RULE.md 方案索引与规则条款、TASKS.md 六列表头、刷新服务级规则）。" +
	"本提示来自服务端最新版本，即使你的规则文件是旧的也可直接调用该工具。"

// UpgradeInfo 计算当前项目与新版本的差异，只读、无副作用。
func (s *Service) upgradeInfo(slug string) *UpgradeInfo {
	items := s.collectUpgradeItems(slug)
	info := &UpgradeInfo{Version: upgradeTargetVersion, Items: items}
	for _, it := range items {
		if it.Needed {
			info.Needed = true
			break
		}
	}
	if info.Needed {
		info.Hint = upgradeHint
	}
	return info
}

// collectUpgradeItems 逐项检测：服务级规则、项目 RULE 小节与使用规则、TASKS 表头、docs 目录、方案索引回填。
func (s *Service) collectUpgradeItems(slug string) []UpgradeItem {
	items := make([]UpgradeItem, 0, 6)

	svc, err := s.ServiceRules()
	items = append(items, UpgradeItem{
		ID: "service_rules", Title: "刷新服务级规则到最新版（补齐 doc_manage / memory_upgrade 等条款）",
		Needed: err != nil || svc != serviceRules,
	})

	rule, _, rerr := s.st.ReadFile(slug, "RULE.md")
	ruleMD := string(rule)
	items = append(items, UpgradeItem{
		ID: "rule_doc_index_section", Title: "RULE.md 补齐「方案与计划索引」小节",
		Needed: rerr != nil || !strings.Contains(ruleMD, docIndexHeading),
	})
	items = append(items, UpgradeItem{
		ID: "rule_usage", Title: "RULE.md「使用规则」补齐 docs/ 方案知识库与升级说明",
		Needed: rerr != nil || !strings.Contains(ruleMD, "doc_manage"),
	})

	tb, _, terr := s.st.ReadFile(slug, "TASKS.md")
	items = append(items, UpgradeItem{
		ID: "tasks_header", Title: "TASKS.md 升级为六列表头（推进者（自报）/更新时间）",
		Needed: terr != nil || !strings.Contains(string(tb), tasksHeader),
	})

	dir, derr := s.st.ProjectDir(slug)
	items = append(items, UpgradeItem{
		ID: "docs_dir", Title: "创建 docs/ 方案与计划目录",
		Needed: derr != nil || !dirExists(filepath.Join(dir, "docs")),
	})

	docs, _ := s.st.ListDocs(slug)
	idx := ParseDocIndex(ruleMD)
	missing := 0
	for _, d := range docs {
		if _, ok := idx.Find(d); !ok {
			missing++
		}
	}
	backfill := UpgradeItem{
		ID: "doc_index_backfill", Title: "把 docs/ 下未登记的文档补进方案索引",
		Needed: missing > 0,
	}
	if missing > 0 {
		backfill.Detail = fmt.Sprintf("%d 篇文档未登记", missing)
	}
	items = append(items, backfill)
	return items
}

// Upgrade 执行升级：check 只看差异；dry_run 预演列出将执行的动作；apply 真正落盘。
func (s *Service) Upgrade(slug string, req UpgradeReq) (*UpgradeResp, *Error) {
	if e := s.ensureProject(slug); e != nil {
		return nil, e
	}
	if e := s.lookupSession(req.Session, slug); e != nil {
		return nil, e
	}
	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = "check"
	}
	if req.DryRun && action == "apply" {
		action = "dry_run"
	}
	if action != "check" && action != "dry_run" && action != "apply" {
		return nil, errf("BAD_ACTION", 400, "未知 action", "可用：check / dry_run / apply")
	}

	items := s.collectUpgradeItems(slug)
	resp := &UpgradeResp{Action: action, Version: upgradeTargetVersion, Items: items}
	for _, it := range items {
		if it.Needed {
			resp.Needed = true
			break
		}
	}

	switch action {
	case "check":
		resp.OK = true
		if resp.Needed {
			resp.Hint = "有差异待升级。用 memory_upgrade(action=dry_run) 预演，再 action=apply 执行。"
		} else {
			resp.Hint = "当前项目已是最新版本，无需升级。"
		}
		resp.Next = "若用户确认升级，执行 memory_upgrade(action=apply)。"
		return resp, nil
	case "dry_run", "apply":
		dry := action == "dry_run"
		applied, snapshots, e := s.applyUpgrade(slug, items, dry)
		if e != nil {
			return nil, e
		}
		resp.OK = true
		resp.Applied = applied
		resp.Snapshots = snapshots
		if dry {
			resp.Hint = "预演完成，未写入任何文件；上面列出的是将会执行的动作。确认无误后执行 memory_upgrade(action=apply)。"
			resp.Next = "memory_upgrade(action=apply)"
		} else {
			resp.Hint = "升级完成：目录、规则、索引已与最新版对齐；被改写的旧文件已存入 .history 快照。"
			resp.Next = "调用 memory_get_rules 复查 upgrade.needed 是否为 false，并把本次升级写入 journal。"
		}
		return resp, nil
	}
	return nil, errf("BAD_ACTION", 400, "未知 action", "可用：check / dry_run / apply")
}

// applyUpgrade 按差异执行幂等升级。所有改写先快照，dryRun 时只读不写。
func (s *Service) applyUpgrade(slug string, items []UpgradeItem, dryRun bool) ([]string, []string, *Error) {
	var applied, snapshots []string
	need := func(id string) bool {
		for _, it := range items {
			if it.ID == id {
				return it.Needed
			}
		}
		return false
	}

	// 1. 服务级规则：代码常量是唯一权威，先备份旧文件再覆盖。
	if need("service_rules") {
		p := filepath.Join(s.st.Root(), "_service", "RULES.md")
		old, _ := os.ReadFile(p)
		if !dryRun {
			if snap, err := backupScoped(s.st.Root(), "_service/RULES.md", old); err == nil && snap != "" {
				snapshots = append(snapshots, snap)
			}
			if err := writeFileAtomic(p, []byte(serviceRules)); err != nil {
				return nil, nil, errf("INTERNAL", 500, "刷新服务级规则失败", err.Error())
			}
		}
		applied = append(applied, "service_rules")
	}

	// 2. docs/ 目录对齐。
	if need("docs_dir") {
		if !dryRun {
			dir, err := s.st.ProjectDir(slug)
			if err != nil {
				return nil, nil, errf("INTERNAL", 500, "解析项目目录失败", err.Error())
			}
			if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
				return nil, nil, errf("INTERNAL", 500, "创建 docs/ 目录失败", err.Error())
			}
		}
		applied = append(applied, "docs_dir")
	}

	// 3. 项目 RULE.md：补小节、补使用规则、回填方案索引，合并为一次写。
	if need("rule_doc_index_section") || need("rule_usage") || need("doc_index_backfill") {
		unlock := s.st.Lock(slug + "|RULE.md")
		rule, _, _ := s.st.ReadFile(slug, "RULE.md")
		md := string(rule)
		changed := false
		if need("rule_doc_index_section") {
			if next, ok := ensureDocIndexSection(md); ok {
				md, changed = next, true
			}
		}
		if need("rule_usage") {
			if next, ok := appendUsageRules(md); ok {
				md, changed = next, true
			}
		}
		if need("doc_index_backfill") {
			docs, _ := s.st.ListDocs(slug)
			for _, d := range docs {
				idx := ParseDocIndex(md)
				if _, ok := idx.Find(d); ok {
					continue
				}
				row := Row{
					Title:    strings.TrimSuffix(filepath.Base(d), ".md"),
					Path:     d,
					Scene:    "方案/计划文档（升级时自动补登，建议用 doc_manage(update) 补充具体场景）",
					Examples: "这份方案讲什么？",
					Auto:     true,
				}
				if next, ok, _ := insertRow(md, row, docIndexHeading); ok {
					md, changed = next, true
				}
			}
		}
		if changed && !dryRun {
			if err := s.st.Snapshot(slug, "RULE.md", rule); err == nil {
				snapshots = append(snapshots, "RULE.md")
			}
			if err := s.st.WriteAtomic(slug, "RULE.md", []byte(md)); err != nil {
				unlock()
				return nil, nil, errf("INTERNAL", 500, "更新 RULE.md 失败", err.Error())
			}
		}
		unlock()
		applied = append(applied, "rule_alignment")
	}

	// 4. TASKS.md 六列表头对齐。
	if need("tasks_header") {
		unlock := s.st.Lock(slug + "|TASKS.md")
		tb, _, _ := s.st.ReadFile(slug, "TASKS.md")
		next := normalizeTasks(string(tb), "", "", s.now())
		if next != string(tb) && !dryRun {
			if err := s.st.Snapshot(slug, "TASKS.md", tb); err == nil {
				snapshots = append(snapshots, "TASKS.md")
			}
			if err := s.st.WriteAtomic(slug, "TASKS.md", []byte(next)); err != nil {
				unlock()
				return nil, nil, errf("INTERNAL", 500, "更新 TASKS.md 失败", err.Error())
			}
		}
		unlock()
		applied = append(applied, "tasks_header")
	}

	return applied, snapshots, nil
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ensureDocIndexSection 在 RULE.md 补上「方案与计划索引」小节（放在「## 技能」之前）。
func ensureDocIndexSection(md string) (string, bool) {
	if strings.Contains(md, docIndexHeading) {
		return md, false
	}
	block := []string{
		"", docIndexHeading, "",
		"（docs/ 下的方案、计划与团队知识库文档，用 doc_manage 增删改用；新增时必须给 scene 与 examples。）",
		"", "| 文档 | 适用场景 | 举例 |", "| --- | --- | --- |", "",
	}
	lines := strings.Split(md, "\n")
	for i, ln := range lines {
		if strings.TrimSpace(ln) == "## 技能" {
			out := append([]string{}, lines[:i]...)
			out = append(out, block...)
			out = append(out, lines[i:]...)
			return strings.Join(out, "\n"), true
		}
	}
	return strings.TrimRight(md, "\n") + "\n" + strings.Join(block, "\n"), true
}

// appendUsageRules 在「## 使用规则」小节末尾补齐方案知识库与升级说明（用子标题避免与既有编号冲突）。
func appendUsageRules(md string) (string, bool) {
	if strings.Contains(md, "doc_manage") {
		return md, false
	}
	block := []string{
		"### 方案知识库与升级（本次升级补齐）",
		"- docs/ 方案/计划：用 doc_manage(add/update/delete/list) 管理，新增必须给 scene/examples 登记方案索引；全文用 memory_read 读。",
		"- 升级：用户说「升级团队记忆」时调 memory_upgrade(action=check) 看差异、action=apply 执行对齐（幂等，自动快照）。",
	}
	lines := strings.Split(md, "\n")
	for i, ln := range lines {
		if strings.TrimSpace(ln) != "## 使用规则" {
			continue
		}
		end := len(lines)
		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(strings.TrimSpace(lines[j]), "## ") {
				end = j
				break
			}
		}
		out := append([]string{}, lines[:end]...)
		out = append(out, block...)
		if end < len(lines) {
			out = append(out, "")
		}
		out = append(out, lines[end:]...)
		return strings.Join(out, "\n"), true
	}
	out := strings.TrimRight(md, "\n") + "\n\n## 使用规则\n\n" + strings.Join(block, "\n") + "\n"
	return out, true
}

// writeFileAtomic 以 tmp → fsync → rename 替换任意路径的文件（服务级规则不在项目白名单内）。
func writeFileAtomic(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp-" + fmt.Sprintf("%d", time.Now().UnixNano())
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// backupScoped 把旧内容备份到数据根目录下 .history/<rel>/<时间>.md，最多保留 50 份。
func backupScoped(root, rel string, old []byte) (string, error) {
	dir := filepath.Join(root, ".history", filepath.FromSlash(rel))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := time.Now().Format("2006-01-02T15-04-05.000") + ".md"
	dest := filepath.Join(dir, name)
	for i := 2; ; i++ {
		if _, statErr := os.Stat(dest); os.IsNotExist(statErr) {
			break
		}
		dest = filepath.Join(dir, strings.TrimSuffix(name, ".md")+fmt.Sprintf("-%d.md", i))
	}
	if err := os.WriteFile(dest, old, 0o644); err != nil {
		return "", err
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > 50 {
		os.Remove(filepath.Join(dir, names[0]))
		names = names[1:]
	}
	return filepath.ToSlash(filepath.Join(".history", rel, filepath.Base(dest))), nil
}
