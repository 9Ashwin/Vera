package knowledge

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/dslipak/pdf"
)

// ParsedDocument holds the normalized Markdown extracted from an uploaded document.
type ParsedDocument struct {
	Title    string
	FileType string
	Content  string
}

// ParseUploadedFile converts .md, .txt, .csv, .docx, .xlsx, or .pdf bytes into clean Markdown.
func ParseUploadedFile(filename string, raw []byte) (ParsedDocument, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	base := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	base = strings.TrimSpace(base)
	if base == "" {
		base = "未命名文档"
	}

	switch ext {
	case ".md", ".markdown":
		return ParsedDocument{Title: base, FileType: "markdown", Content: strings.TrimSpace(string(raw))}, nil
	case ".txt":
		return ParsedDocument{Title: base, FileType: "text", Content: strings.TrimSpace(string(raw))}, nil
	case ".csv":
		md, err := parseCSVToMarkdown(raw)
		if err != nil {
			return ParsedDocument{}, err
		}
		return ParsedDocument{Title: base, FileType: "csv", Content: md}, nil
	case ".docx":
		md, err := parseDOCXToMarkdown(raw)
		if err != nil {
			return ParsedDocument{}, err
		}
		return ParsedDocument{Title: base, FileType: "docx", Content: md}, nil
	case ".xlsx":
		md, err := parseXLSXToMarkdown(raw)
		if err != nil {
			return ParsedDocument{}, err
		}
		return ParsedDocument{Title: base, FileType: "xlsx", Content: md}, nil
	case ".pdf":
		md, err := parsePDFToMarkdown(raw)
		if err != nil {
			return ParsedDocument{}, err
		}
		return ParsedDocument{Title: base, FileType: "pdf", Content: md}, nil
	default:
		return ParsedDocument{}, fmt.Errorf("不支持的文件格式 %q，支持 .md/.txt/.pdf/.docx/.xlsx/.csv", ext)
	}
}

func parseCSVToMarkdown(raw []byte) (string, error) {
	// Strip UTF-8 BOM if present.
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return "", fmt.Errorf("解析 CSV 失败: %w", err)
	}
	return rowsToMarkdown(rows), nil
}

func parseDOCXToMarkdown(raw []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("解析 Word 文档失败: %w", err)
	}
	var docFile *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return "", fmt.Errorf("docx archive missing word/document.xml")
	}
	rc, err := docFile.Open()
	if err != nil {
		return "", fmt.Errorf("读取 Word 正文失败: %w", err)
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	var paragraphs []string
	var cur strings.Builder
	inText := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("解析 Word XML 失败: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t":
				inText = true
			case "tab":
				cur.WriteString(" ")
			case "br":
				cur.WriteString("\n")
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				line := strings.TrimSpace(cur.String())
				if line != "" {
					paragraphs = append(paragraphs, line)
				}
				cur.Reset()
			}
		case xml.CharData:
			if inText {
				cur.Write(t)
			}
		}
	}
	out := strings.TrimSpace(strings.Join(paragraphs, "\n\n"))
	if out == "" {
		return "", fmt.Errorf("未能从 Word 文档中提取到有效文本")
	}
	return out, nil
}

func parseXLSXToMarkdown(raw []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("解析 Excel 文档失败: %w", err)
	}
	var sharedStrings []string
	var sheetFiles []*zip.File
	for _, f := range zr.File {
		if f.Name == "xl/sharedStrings.xml" {
			sharedStrings, _ = readXLSXSharedStrings(f)
		} else if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			sheetFiles = append(sheetFiles, f)
		}
	}
	if len(sheetFiles) == 0 {
		return "", fmt.Errorf("xlsx archive has no worksheet")
	}
	var sections []string
	for idx, sf := range sheetFiles {
		rows, err := readXLSXSheet(sf, sharedStrings)
		if err != nil || len(rows) == 0 {
			continue
		}
		md := rowsToMarkdown(rows)
		if md != "" {
			if len(sheetFiles) > 1 {
				sections = append(sections, fmt.Sprintf("# 工作表 %d\n\n%s", idx+1, md))
			} else {
				sections = append(sections, md)
			}
		}
	}
	out := strings.TrimSpace(strings.Join(sections, "\n\n"))
	if out == "" {
		return "", fmt.Errorf("未能从 Excel 文档中提取到有效数据")
	}
	return out, nil
}

func readXLSXSharedStrings(f *zip.File) ([]string, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	type si struct {
		T string `xml:"t"`
		R []struct {
			T string `xml:"t"`
		} `xml:"r"`
	}
	type sst struct {
		Items []si `xml:"si"`
	}
	var s sst
	if err := xml.NewDecoder(rc).Decode(&s); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(s.Items))
	for _, item := range s.Items {
		if item.T != "" {
			out = append(out, item.T)
			continue
		}
		var sb strings.Builder
		for _, r := range item.R {
			sb.WriteString(r.T)
		}
		out = append(out, sb.String())
	}
	return out, nil
}

func readXLSXSheet(f *zip.File, shared []string) ([][]string, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	type cell struct {
		T  string `xml:"t,attr"`
		V  string `xml:"v"`
		IS struct {
			T string `xml:"t"`
		} `xml:"is"`
	}
	type row struct {
		Cells []cell `xml:"c"`
	}
	type worksheet struct {
		Rows []row `xml:"sheetData>row"`
	}
	var ws worksheet
	if err := xml.NewDecoder(rc).Decode(&ws); err != nil {
		return nil, err
	}
	var rows [][]string
	for _, r := range ws.Rows {
		var vals []string
		for _, c := range r.Cells {
			val := strings.TrimSpace(c.V)
			switch c.T {
			case "s":
				if idx, err := strconv.Atoi(val); err == nil && idx >= 0 && idx < len(shared) {
					val = strings.TrimSpace(shared[idx])
				}
			case "inlineStr":
				val = strings.TrimSpace(c.IS.T)
			}
			vals = append(vals, val)
		}
		rows = append(rows, vals)
	}
	return rows, nil
}

func rowsToMarkdown(rows [][]string) string {
	if len(rows) == 0 {
		return ""
	}
	// Detect FAQ-like two-column table (问题/答案) and render clean Q&A Markdown sections.
	header := rows[0]
	isFAQ := len(header) >= 2 &&
		(strings.Contains(header[0], "问") || strings.Contains(strings.ToLower(header[0]), "q")) &&
		(strings.Contains(header[1], "答") || strings.Contains(strings.ToLower(header[1]), "a"))

	var sb strings.Builder
	if isFAQ {
		for _, r := range rows[1:] {
			if len(r) < 2 {
				continue
			}
			q, a := strings.TrimSpace(r[0]), strings.TrimSpace(r[1])
			if q == "" && a == "" {
				continue
			}
			fmt.Fprintf(&sb, "## %s\n%s\n\n", q, a)
		}
		return strings.TrimSpace(sb.String())
	}

	// Generic structured table -> Markdown table + paragraph summaries.
	cols := len(header)
	if cols == 0 {
		return ""
	}
	sb.WriteString("| ")
	for i := range cols {
		sb.WriteString(strings.ReplaceAll(strings.TrimSpace(header[i]), "|", "/"))
		sb.WriteString(" | ")
	}
	sb.WriteString("\n| ")
	for range cols {
		sb.WriteString("--- | ")
	}
	sb.WriteString("\n")
	for _, r := range rows[1:] {
		sb.WriteString("| ")
		for i := range cols {
			v := ""
			if i < len(r) {
				v = strings.ReplaceAll(strings.TrimSpace(r[i]), "|", "/")
			}
			sb.WriteString(v)
			sb.WriteString(" | ")
		}
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String())
}

func parsePDFToMarkdown(raw []byte) (string, error) {
	// Prefer Poppler's pdftotext when installed: handles CJK CIDFont / Identity-H
	// ToUnicode CMaps and preserves natural paragraph breaks reliably.
	if out, ok := extractPDFWithPoppler(raw); ok {
		return out, nil
	}

	out, err := extractPDFPureGo(raw)
	if err != nil {
		return "", err
	}
	if isLikelyGarbledPDFText(out) {
		return "", fmt.Errorf("检测到 PDF 包含无法通过纯 Go 解码的 CJK/自定义字体映射，请安装 poppler (pdftotext) 或导出为 .md/.docx 后再上传")
	}
	return out, nil
}

func extractPDFWithPoppler(raw []byte) (string, bool) {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, "-enc", "UTF-8", "-nopgbrk", "-", "-")
	cmd.Stdin = bytes.NewReader(raw)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", false
	}
	cleaned := normalizeExtractedPDFText(stdout.String())
	if cleaned == "" || isLikelyGarbledPDFText(cleaned) {
		return "", false
	}
	return cleaned, true
}

func extractPDFPureGo(raw []byte) (string, error) {
	r, err := pdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("解析 PDF 文档失败: %w", err)
	}
	var pages []string
	total := r.NumPage()
	for i := 1; i <= total; i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		var pageText string
		if rows, rowErr := p.GetTextByRow(); rowErr == nil && len(rows) > 0 {
			var lines []string
			for _, row := range rows {
				var line strings.Builder
				for _, word := range row.Content {
					line.WriteString(word.S)
				}
				if s := strings.TrimSpace(line.String()); s != "" {
					lines = append(lines, s)
				}
			}
			pageText = strings.Join(lines, "\n")
		}
		if pageText == "" {
			if txt, err := p.GetPlainText(nil); err == nil {
				pageText = txt
			}
		}
		pageText = normalizeExtractedPDFText(pageText)
		if pageText != "" {
			pages = append(pages, pageText)
		}
	}
	out := strings.TrimSpace(strings.Join(pages, "\n\n"))
	if out == "" {
		return "", fmt.Errorf("未能从 PDF 中提取到文本（可能是纯图片扫描件）")
	}
	return out, nil
}

func normalizeExtractedPDFText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\f", "\n\n")
	lines := strings.Split(s, "\n")
	var out []string
	blankRun := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			blankRun++
			if blankRun == 1 && len(out) > 0 {
				out = append(out, "")
			}
			continue
		}
		blankRun = 0
		out = append(out, trimmed)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// isLikelyGarbledPDFText detects broken Identity-H CIDFont dumps (control bytes
// or excessive Latin-1 mojibake symbols with almost no real words/CJK runes).
func isLikelyGarbledPDFText(s string) bool {
	var total, ctrl, replacement, validWord int
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		total++
		switch {
		case r == unicode.ReplacementChar:
			replacement++
		case unicode.IsControl(r):
			ctrl++
		case unicode.Is(unicode.Han, r) || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			validWord++
		}
	}
	if total == 0 {
		return true
	}
	if ctrl*20 >= total || replacement*10 >= total {
		return true
	}
	return total >= 24 && validWord*3 < total
}
