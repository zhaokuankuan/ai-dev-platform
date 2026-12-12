package planning

import "testing"

func TestParseChapterRewriteOutput(t *testing.T) {
	raw := `===CHANGES===
- 新增智能分流与兜底转人工规则
2. 明确会话与消息双状态机流转条件
===CONTENT===
` + "```markdown" + `
## 核心业务流程

### 1. 智能分流策略
仅当客户问题命中已发布 FAQ 时由 AI 接待。
` + "```"

	changes, content := parseChapterRewriteOutput(raw, "默认原因")
	if len(changes) != 2 {
		t.Fatalf("expected 2 changes, got %d: %#v", len(changes), changes)
	}
	if changes[0] != "新增智能分流与兜底转人工规则" {
		t.Fatalf("unexpected change[0]: %q", changes[0])
	}
	if changes[1] != "明确会话与消息双状态机流转条件" {
		t.Fatalf("unexpected change[1]: %q", changes[1])
	}
	expectedContent := "## 核心业务流程\n\n### 1. 智能分流策略\n仅当客户问题命中已发布 FAQ 时由 AI 接待。"
	if content != expectedContent {
		t.Fatalf("unexpected content:\ngot:\n%s\nwant:\n%s", content, expectedContent)
	}

	// Fallback when model omits markers
	fbChanges, fbContent := parseChapterRewriteOutput("## 直接输出的 Markdown\n\n正文内容", "根据对话更新")
	if len(fbChanges) != 1 || fbChanges[0] != "根据对话更新" {
		t.Fatalf("unexpected fallback changes: %#v", fbChanges)
	}
	if fbContent != "## 直接输出的 Markdown\n\n正文内容" {
		t.Fatalf("unexpected fallback content: %q", fbContent)
	}
}
