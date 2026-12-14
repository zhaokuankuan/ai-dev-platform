package planning

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func buildTestDocx(t *testing.T, xmlContent string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(xmlContent)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractImportedDocumentText(t *testing.T) {
	// 1. Markdown with UTF-8 BOM
	mdRaw := append([]byte{0xEF, 0xBB, 0xBF}, []byte("# 智能客服\r\n\r\n## 核心目标\r\n实现高效接待。")...)
	mdTxt, err := ExtractImportedDocumentText("spec.md", mdRaw)
	if err != nil {
		t.Fatalf("md extract failed: %v", err)
	}
	if !strings.Contains(mdTxt, "# 智能客服") || !strings.Contains(mdTxt, "实现高效接待") {
		t.Fatalf("unexpected md text: %q", mdTxt)
	}

	// 2. Real .docx with heading + paragraph + table
	docxXML := `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>产品定位</w:t></w:r></w:p>
    <w:p><w:r><w:t>构建企业级智能客服中台。</w:t></w:r></w:p>
    <w:tbl>
      <w:tr>
        <w:tc><w:p><w:r><w:t>角色</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>职责</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>坐席</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>人工接管与回复</w:t></w:r></w:p></w:tc>
      </w:tr>
    </w:tbl>
  </w:body>
</w:document>`
	docxBytes := buildTestDocx(t, docxXML)
	docxTxt, err := ExtractImportedDocumentText("prd.docx", docxBytes)
	if err != nil {
		t.Fatalf("docx extract failed: %v", err)
	}
	for _, want := range []string{"# 产品定位", "构建企业级智能客服中台", "| 角色 | 职责 |", "| 坐席 | 人工接管与回复 |"} {
		if !strings.Contains(docxTxt, want) {
			t.Fatalf("docx missing %q in:\n%s", want, docxTxt)
		}
	}

	// 3. HTML-exported .doc
	htmlDoc := []byte(`<!DOCTYPE html><html><body><h1>数据模型</h1><p>会话表包含 conversation_id 与 status 字段。</p></body></html>`)
	htmlTxt, err := ExtractImportedDocumentText("legacy.doc", htmlDoc)
	if err != nil {
		t.Fatalf("html .doc failed: %v", err)
	}
	if !strings.Contains(htmlTxt, "数据模型") || !strings.Contains(htmlTxt, "conversation_id") {
		t.Fatalf("unexpected html .doc text: %q", htmlTxt)
	}

	// 4. Unsupported extension
	if _, err := ExtractImportedDocumentText("bad.pdf", []byte("%PDF-1.4")); err == nil {
		t.Fatal("expected error for unsupported .pdf")
	}
}
