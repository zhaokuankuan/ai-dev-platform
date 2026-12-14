package planning

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// ExtractImportedDocumentText parses .md, .markdown, .txt, .docx, and .doc files into clean Markdown/plain text.
func ExtractImportedDocumentText(filename string, raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("上传的文档为空")
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))

	// Auto-detect ZIP-based .docx even if saved with .doc extension
	if len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' && raw[2] == 0x03 && raw[3] == 0x04 {
		txt, err := extractDocxMarkdown(raw)
		if err != nil {
			return "", fmt.Errorf("解析 Word (.docx) 文档失败：%w", err)
		}
		if strings.TrimSpace(txt) == "" {
			return "", errors.New("未从 Word 文档中提取到有效正文内容")
		}
		return txt, nil
	}

	switch ext {
	case ".md", ".markdown", ".txt":
		txt := decodeTextUTF8(raw)
		if strings.TrimSpace(txt) == "" {
			return "", errors.New("文档正文为空")
		}
		return txt, nil

	case ".docx":
		return "", errors.New("文件不是有效的 .docx 格式（缺少 ZIP 结构）")

	case ".doc":
		// 1. RTF-encoded .doc
		trimmed := bytes.TrimSpace(raw)
		if bytes.HasPrefix(trimmed, []byte(`{\rtf`)) {
			txt := extractRTFText(string(trimmed))
			if len([]rune(strings.TrimSpace(txt))) >= 20 {
				return txt, nil
			}
		}
		// 2. HTML-saved-as-.doc (common in WPS / Word HTML export)
		lowerHead := strings.ToLower(string(trimmed[:minInt(len(trimmed), 512)]))
		if strings.Contains(lowerHead, "<html") || strings.Contains(lowerHead, "<!doctype") || strings.Contains(lowerHead, "<body") {
			txt := extractHTMLText(decodeTextUTF8(raw))
			if len([]rune(strings.TrimSpace(txt))) >= 20 {
				return txt, nil
			}
		}
		// 3. Legacy binary OLE2 .doc
		if len(raw) >= 8 && raw[0] == 0xD0 && raw[1] == 0xCF && raw[2] == 0x11 && raw[3] == 0xE0 {
			if txt, ok := tryExternalDocConverter(raw); ok && len([]rune(strings.TrimSpace(txt))) >= 20 {
				return strings.TrimSpace(txt), nil
			}
			txt := extractOLE2FallbackText(raw)
			if len([]rune(strings.TrimSpace(txt))) >= 40 {
				return txt, nil
			}
			return "", errors.New("旧版二进制 .doc 文档暂无法完整解析（可能已加密或含复杂排版），建议用 Word/WPS 另存为 .docx 或 .md 后重新导入")
		}
		// 4. Plain text masquerading as .doc
		if utf8.Valid(raw) {
			txt := decodeTextUTF8(raw)
			if len([]rune(strings.TrimSpace(txt))) >= 10 {
				return txt, nil
			}
		}
		return "", errors.New("无法识别该 .doc 文件格式，请另存为 .docx 或 .md 后重新导入")

	default:
		return "", fmt.Errorf("不支持的文件格式「%s」，请上传 .md、.docx、.doc 或 .txt 文档", ext)
	}
}

func decodeTextUTF8(raw []byte) string {
	// Strip UTF-8 BOM if present
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	// Handle UTF-16LE BOM
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		return decodeUTF16LE(raw[2:])
	}
	s := string(raw)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

func decodeUTF16LE(b []byte) string {
	n := len(b) / 2
	u16 := make([]uint16, n)
	for i := 0; i < n; i++ {
		u16[i] = binary.LittleEndian.Uint16(b[2*i : 2*i+2])
	}
	s := string(utf16.Decode(u16))
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

// extractDocxMarkdown parses word/document.xml inside a .docx archive, preserving headings and tables as Markdown.
func extractDocxMarkdown(raw []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", err
	}
	var docFile *zip.File
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "word/document.xml") {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return "", errors.New("docx 中缺少 word/document.xml")
	}
	rc, err := docFile.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()

	xmlBytes, err := io.ReadAll(io.LimitReader(rc, 20*1024*1024))
	if err != nil {
		return "", err
	}

	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var blocks []string

	inTable := false
	var tableRows [][]string
	var curRow []string
	var curCell strings.Builder
	inCell := false

	inPara := false
	var paraText strings.Builder
	paraHeading := 0

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				inTable = true
				tableRows = nil
			case "tr":
				if inTable {
					curRow = nil
				}
			case "tc":
				if inTable {
					inCell = true
					curCell.Reset()
				}
			case "p":
				inPara = true
				paraText.Reset()
				paraHeading = 0
			case "pStyle":
				if inPara && !inCell {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							paraHeading = detectDocxHeadingLevel(a.Value)
						}
					}
				}
			case "tab":
				if inPara {
					paraText.WriteString("  ")
				}
			case "br":
				if inPara {
					paraText.WriteString("\n")
				}
			case "t":
				if inPara {
					var txt string
					if err := dec.DecodeElement(&txt, &t); err == nil {
						paraText.WriteString(txt)
					}
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p":
				if inPara {
					pStr := strings.TrimSpace(paraText.String())
					if inCell {
						if pStr != "" {
							if curCell.Len() > 0 {
								curCell.WriteString(" / ")
							}
							curCell.WriteString(strings.ReplaceAll(pStr, "|", "\\|"))
						}
					} else if pStr != "" {
						if paraHeading > 0 && paraHeading <= 4 {
							blocks = append(blocks, strings.Repeat("#", paraHeading)+" "+pStr)
						} else {
							blocks = append(blocks, pStr)
						}
					}
					inPara = false
				}
			case "tc":
				if inCell {
					curRow = append(curRow, strings.TrimSpace(curCell.String()))
					inCell = false
				}
			case "tr":
				if inTable && len(curRow) > 0 {
					tableRows = append(tableRows, curRow)
				}
			case "tbl":
				if inTable {
					if len(tableRows) > 0 {
						blocks = append(blocks, formatMarkdownTable(tableRows))
					}
					inTable = false
				}
			}
		}
	}

	return strings.TrimSpace(strings.Join(blocks, "\n\n")), nil
}

func detectDocxHeadingLevel(styleVal string) int {
	v := strings.ToLower(strings.TrimSpace(styleVal))
	if v == "" {
		return 0
	}
	if v == "title" || v == "subtitle" {
		return 1
	}
	for _, prefix := range []string{"heading", "标题", "toc"} {
		if strings.HasPrefix(v, prefix) {
			rest := strings.TrimSpace(strings.TrimPrefix(v, prefix))
			if n, err := strconv.Atoi(rest); err == nil && n >= 1 && n <= 4 {
				return n
			}
		}
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 4 {
		return n
	}
	return 0
}

func formatMarkdownTable(rows [][]string) string {
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return ""
	}
	var sb strings.Builder
	for i, r := range rows {
		sb.WriteString("|")
		for c := 0; c < cols; c++ {
			val := ""
			if c < len(r) {
				val = strings.ReplaceAll(r[c], "\n", " ")
			}
			sb.WriteString(" " + val + " |")
		}
		sb.WriteString("\n")
		if i == 0 {
			sb.WriteString("|")
			for c := 0; c < cols; c++ {
				sb.WriteString(" --- |")
			}
			sb.WriteString("\n")
		}
	}
	return strings.TrimSpace(sb.String())
}

var (
	reHTMLScript = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reHTMLBlock  = regexp.MustCompile(`(?i)</?(p|div|br|tr|li|h[1-6]|section|article)[^>]*>`)
	reHTMLTag    = regexp.MustCompile(`<[^>]+>`)
	reMultiNL    = regexp.MustCompile(`\n{3,}`)
)

func extractHTMLText(s string) string {
	s = reHTMLScript.ReplaceAllString(s, "\n")
	s = reHTMLBlock.ReplaceAllString(s, "\n")
	s = reHTMLTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = reMultiNL.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

var (
	reRTFUni  = regexp.MustCompile(`\\u(-?\d+)\??`)
	reRTFCtrl = regexp.MustCompile(`\\[a-zA-Z]+-?\d* ?|\\'[0-9a-fA-F]{2}|[{}]`)
)

func extractRTFText(s string) string {
	s = strings.ReplaceAll(s, `\par`, "\n")
	s = strings.ReplaceAll(s, `\line`, "\n")
	s = reRTFUni.ReplaceAllStringFunc(s, func(m string) string {
		sub := reRTFUni.FindStringSubmatch(m)
		if len(sub) < 2 {
			return ""
		}
		n, err := strconv.Atoi(sub[1])
		if err != nil {
			return ""
		}
		if n < 0 {
			n += 65536
		}
		return string(rune(n))
	})
	s = reRTFCtrl.ReplaceAllString(s, "")
	s = reMultiNL.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

func tryExternalDocConverter(raw []byte) (string, bool) {
	tmpDir, err := os.MkdirTemp("", "aidev-doc-*")
	if err != nil {
		return "", false
	}
	defer os.RemoveAll(tmpDir)
	inPath := filepath.Join(tmpDir, "input.doc")
	if err := os.WriteFile(inPath, raw, 0o600); err != nil {
		return "", false
	}
	if antiword, err := exec.LookPath("antiword"); err == nil {
		if out, err := exec.Command(antiword, "-m", "UTF-8.txt", inPath).Output(); err == nil && len(out) > 0 {
			return decodeTextUTF8(out), true
		}
	}
	if soffice, err := exec.LookPath("soffice"); err == nil {
		if err := exec.Command(soffice, "--headless", "--convert-to", "txt:Text (encoded):UTF8", "--outdir", tmpDir, inPath).Run(); err == nil {
			if out, err := os.ReadFile(filepath.Join(tmpDir, "input.txt")); err == nil && len(out) > 0 {
				return decodeTextUTF8(out), true
			}
		}
	}
	return "", false
}

// extractOLE2FallbackText extracts readable UTF-16LE CJK/ASCII text runs from legacy binary .doc files.
func extractOLE2FallbackText(raw []byte) string {
	var runs []string
	var cur []rune
	flush := func() {
		if len(cur) >= 8 {
			s := strings.TrimSpace(string(cur))
			if s != "" && !strings.Contains(s, "Root Entry") && !strings.Contains(s, "WordDocument") && !strings.Contains(s, "Microsoft") {
				runs = append(runs, s)
			}
		}
		cur = cur[:0]
	}
	for i := 0; i+1 < len(raw); i += 2 {
		v := binary.LittleEndian.Uint16(raw[i : i+2])
		r := rune(v)
		isCJK := (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF)
		isASCII := (r >= 0x20 && r <= 0x7E) || r == '\n' || r == '\r' || r == '\t'
		if isCJK || isASCII {
			if r == '\r' {
				r = '\n'
			}
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()
	txt := strings.Join(runs, "\n")
	txt = reMultiNL.ReplaceAllString(txt, "\n\n")
	return strings.TrimSpace(txt)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
