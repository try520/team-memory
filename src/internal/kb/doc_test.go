package kb

import (
	"strings"
	"testing"
)

func TestDocManageLifecycle(t *testing.T) {
	svc := newSvc(t)
	rules := mustRules(t, svc, "demo")
	sess := rules.Session

	// list 空目录
	lr, e := svc.DocManage("demo", DocReq{Action: "list", Session: sess})
	if e != nil || len(lr.Docs) != 0 {
		t.Fatalf("空 list: %+v %+v", lr, e)
	}

	// add 缺索引行 → 409
	_, e = svc.DocManage("demo", DocReq{
		Action: "add", Session: sess, Path: "docs/支付重构方案.md",
		Content: "# 支付重构方案\n\n分期切换。\n",
	})
	if e == nil || e.Code != "INDEX_ROW_REQUIRED" {
		t.Fatalf("期望 INDEX_ROW_REQUIRED，得到 %+v", e)
	}

	// add 成功并自动登记索引
	req := DocReq{
		Action: "add", Session: sess, Path: "docs/支付重构方案.md",
		Content:  "# 支付重构方案\n\n分两期切换，灰度 10%。\n",
		Scene:    "涉及支付重构、灰度切换的方案评审前必读",
		Examples: []string{"支付重构怎么灰度？", "旧接口怎么兼容？"},
	}
	ar, e := svc.DocManage("demo", req)
	if e != nil || !ar.OK || !ar.IndexUpdated || ar.Hash == "" {
		t.Fatalf("add: %+v %+v", ar, e)
	}
	if !svc.st.Exists("demo", "docs/支付重构方案.md") {
		t.Fatal("文档文件未创建")
	}
	ruleMD, _, _ := svc.st.ReadFile("demo", "RULE.md")
	didx := ParseDocIndex(string(ruleMD))
	row, ok := didx.Find("docs/支付重构方案.md")
	if !ok || !strings.Contains(row.Scene, "灰度切换") || row.Title != "支付重构方案" {
		t.Fatalf("方案索引行错误: %+v ok=%v", row, ok)
	}

	// 重复 add → 409
	_, e = svc.DocManage("demo", req)
	if e == nil || e.Code != "ALREADY_EXISTS" {
		t.Fatalf("期望 ALREADY_EXISTS，得到 %+v", e)
	}

	// list 能看到它
	lr, e = svc.DocManage("demo", DocReq{Action: "list", Session: sess})
	if e != nil || len(lr.Docs) != 1 || lr.Docs[0] != "docs/支付重构方案.md" {
		t.Fatalf("list: %+v %+v", lr, e)
	}

	// memory_read 能读到全文
	rd, e := svc.Read("demo", "docs/支付重构方案.md", "", 0)
	if e != nil || !strings.Contains(rd.Content, "灰度 10%") {
		t.Fatalf("read: %+v %+v", rd, e)
	}

	// update 全文并同步索引行
	ur, e := svc.DocManage("demo", DocReq{
		Action: "update", Session: sess, Path: "docs/支付重构方案.md",
		Content:  "# 支付重构方案（修订）\n\n灰度 5%，双写一周。\n",
		Scene:    "支付重构方案最新版本，评审前必读",
		Examples: []string{"灰度比例改成多少了？"},
	})
	if e != nil || !ur.OK || !ur.IndexUpdated {
		t.Fatalf("update: %+v %+v", ur, e)
	}
	ruleMD, _, _ = svc.st.ReadFile("demo", "RULE.md")
	didx = ParseDocIndex(string(ruleMD))
	if len(didx.Rows) != 1 || !strings.Contains(didx.Rows[0].Title, "修订") {
		t.Fatalf("更新后索引行异常: %+v", didx.Rows)
	}
	content, _, _ := svc.st.ReadFile("demo", "docs/支付重构方案.md")
	if !strings.Contains(string(content), "双写一周") {
		t.Fatalf("update 未写正文: %s", content)
	}

	// delete 移除文件与索引
	dr, e := svc.DocManage("demo", DocReq{Action: "delete", Session: sess, Path: "docs/支付重构方案.md"})
	if e != nil || !dr.OK {
		t.Fatalf("delete: %+v %+v", dr, e)
	}
	if svc.st.Exists("demo", "docs/支付重构方案.md") {
		t.Fatal("文档未删除")
	}
	ruleMD, _, _ = svc.st.ReadFile("demo", "RULE.md")
	if _, ok := ParseDocIndex(string(ruleMD)).Find("docs/支付重构方案.md"); ok {
		t.Fatal("删除后索引行仍存在")
	}
}

func TestDocManageGuards(t *testing.T) {
	svc := newSvc(t)
	rules := mustRules(t, svc, "demo")

	// 未读规则（无 session）
	if _, e := svc.DocManage("demo", DocReq{Action: "list"}); e == nil || e.Code != "READ_RULES_FIRST" {
		t.Fatalf("期望 READ_RULES_FIRST，得到 %+v", e)
	}

	// 非法路径
	bad := []string{"plan.md", "topics/计划.md", "docs/../secret.md", "docs/x.txt"}
	for _, p := range bad {
		_, e := svc.DocManage("demo", DocReq{
			Action: "add", Session: rules.Session, Path: p, Content: "x",
			Scene: "s", Examples: []string{"e"},
		})
		if e == nil {
			t.Fatalf("路径 %q 应被拒绝", p)
		}
	}
}
