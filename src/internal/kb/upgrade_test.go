package kb

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeLegacyProject 模拟一个按旧版本初始化的项目：旧服务规则、旧 RULE.md（无方案索引与使用规则条款）、
// 旧四列 TASKS.md，且 docs 下有一篇未登记索引的老文档。
func makeLegacyProject(t *testing.T, svc *Service, slug string) string {
	t.Helper()

	// 旧服务级规则（缺 doc_manage / memory_upgrade 条款）。
	svcRulesPath := filepath.Join(svc.st.Root(), "_service", "RULES.md")
	if err := writeFileAtomic(svcRulesPath, []byte("# 旧服务级规则\n\n1. 动手前先 memory_get_rules。\n")); err != nil {
		t.Fatal(err)
	}

	// 触发 ensureProject 建出目录与默认文件，然后覆盖为旧版内容。
	mustRules(t, svc, slug)

	oldRule := `# demo 知识索引

## 文档索引

| 文档 | 适用场景 | 举例 |
| --- | --- | --- |

## 技能

（暂无项目技能。）
`
	if err := svc.st.WriteAtomic(slug, "RULE.md", []byte(oldRule)); err != nil {
		t.Fatal(err)
	}
	oldTasks := `# demo 任务

| 任务 | 状态 | 下一步 | 负责人 |
| --- | --- | --- | --- |
| 修支付回调 | 进行中 | 补幂等 | 张三 |
`
	if err := svc.st.WriteAtomic(slug, "TASKS.md", []byte(oldTasks)); err != nil {
		t.Fatal(err)
	}

	// 放一篇老版本手工建的文档到 docs，但未登记索引（测试回填）。
	dir, _ := svc.st.ProjectDir(slug)
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "老方案.md"), []byte("# 老方案\n\n历史方案。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 覆盖规则后再取一次会话，保证 session 的 ruleHash 与旧规则一致。
	return mustRules(t, svc, slug).Session
}

func TestUpgradeFlow(t *testing.T) {
	svc := newSvc(t)
	sess := makeLegacyProject(t, svc, "demo")

	// get_rules 应主动暴露 upgrade.needed=true，且提示来自服务端最新版。
	rules := mustRules(t, svc, "demo")
	if rules.Upgrade == nil || !rules.Upgrade.Needed {
		t.Fatalf("期望 upgrade.needed=true，得到 %+v", rules.Upgrade)
	}
	if !strings.Contains(rules.Upgrade.Hint, "升级团队记忆") || !strings.Contains(rules.Upgrade.Hint, "memory_upgrade") {
		t.Fatalf("升级提示缺触发词/工具名: %s", rules.Upgrade.Hint)
	}
	needMap := map[string]bool{}
	for _, it := range rules.Upgrade.Items {
		needMap[it.ID] = it.Needed
	}
	for _, id := range []string{"service_rules", "rule_doc_index_section", "rule_usage", "tasks_header", "doc_index_backfill"} {
		if !needMap[id] {
			t.Fatalf("期望差异项 %q 为 needed，实际 %+v", id, needMap)
		}
	}

	// dry_run 不写盘：升级前的规则内容应保持不变。
	before, _, _ := svc.st.ReadFile("demo", "RULE.md")
	dr, e := svc.Upgrade("demo", UpgradeReq{Action: "dry_run", Session: sess})
	if e != nil || !dr.OK {
		t.Fatalf("dry_run: %+v %+v", dr, e)
	}
	if len(dr.Applied) == 0 {
		t.Fatal("dry_run 应列出将执行的动作")
	}
	after, _, _ := svc.st.ReadFile("demo", "RULE.md")
	if string(before) != string(after) {
		t.Fatal("dry_run 不应写盘")
	}

	// apply 真正执行。
	ar, e := svc.Upgrade("demo", UpgradeReq{Action: "apply", Session: sess})
	if e != nil || !ar.OK {
		t.Fatalf("apply: %+v %+v", ar, e)
	}
	if len(ar.Snapshots) == 0 {
		t.Fatal("升级应留下快照")
	}

	// 校验各项对齐。
	svcRule, _ := svc.ServiceRules()
	if svcRule != serviceRules {
		t.Fatal("服务级规则未刷新到最新版")
	}
	ruleMD, _, _ := svc.st.ReadFile("demo", "RULE.md")
	if !strings.Contains(string(ruleMD), docIndexHeading) || !strings.Contains(string(ruleMD), "doc_manage") {
		t.Fatalf("RULE.md 未补齐方案索引/使用规则: %s", ruleMD)
	}
	idx := ParseDocIndex(string(ruleMD))
	row, ok := idx.Find("docs/老方案.md")
	if !ok || !row.Auto {
		t.Fatalf("老方案未回填到方案索引: %+v ok=%v", row, ok)
	}
	tb, _, _ := svc.st.ReadFile("demo", "TASKS.md")
	if !strings.Contains(string(tb), tasksHeader) {
		t.Fatalf("TASKS.md 未升级为六列: %s", tb)
	}
	if !strings.Contains(string(tb), "张三") {
		t.Fatal("升级不应丢失旧负责人")
	}
	dir, _ := svc.st.ProjectDir("demo")
	if !dirExists(filepath.Join(dir, "docs")) {
		t.Fatal("docs/ 目录未创建")
	}

	// 幂等：再次检查应 needed=false；重新取会话后再次 apply 不产生新动作。
	// （升级改写了 RULE.md，原 session 的 ruleHash 已失效，符合「升级后重新 get_rules」的提示。）
	rules2 := mustRules(t, svc, "demo")
	if rules2.Upgrade == nil || rules2.Upgrade.Needed {
		t.Fatalf("升级后应 needed=false，得到 %+v", rules2.Upgrade)
	}
	ar2, e := svc.Upgrade("demo", UpgradeReq{Action: "apply", Session: rules2.Session})
	if e != nil || len(ar2.Applied) != 0 {
		t.Fatalf("重复 apply 应无动作，得到 %+v %+v", ar2, e)
	}

	// 快照确实可读：RULE.md 有历史版本。
	snaps, err := svc.st.Snapshots("demo", "RULE.md")
	if err != nil || len(snaps) == 0 {
		t.Fatalf("RULE.md 应有历史快照: %v %v", snaps, err)
	}
}

func TestUpgradeGuards(t *testing.T) {
	svc := newSvc(t)
	// 未读规则（无 session）→ 428
	if _, e := svc.Upgrade("demo", UpgradeReq{Action: "check"}); e == nil || e.Code != "READ_RULES_FIRST" {
		t.Fatalf("期望 READ_RULES_FIRST，得到 %+v", e)
	}
	_ = mustRules(t, svc, "demo")
	// 未知 action → 400
	if _, e := svc.Upgrade("demo", UpgradeReq{Action: "bogus", Session: mustRules(t, svc, "demo").Session}); e == nil || e.Code != "BAD_ACTION" {
		t.Fatalf("期望 BAD_ACTION，得到 %+v", e)
	}
}

