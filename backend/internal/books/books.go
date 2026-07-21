package books

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"audiobook/backend/internal/domain"
	"audiobook/backend/internal/textproc"

	epubreader "github.com/simp-lee/epub"
	"golang.org/x/net/html"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

var chapterRE = regexp.MustCompile(`(?i)^(?:第[0-9一二三四五六七八九十百千万零〇两]+[章节卷回部篇]|chapter\s+[0-9ivxlcdm]+\b|序章|楔子|前言|后记|尾声).{0,80}$`)

func Parse(filename, kind string, raw []byte) (domain.Book, error) {
	if kind == "txt" {
		return parseTXT(filename, raw)
	}
	return parseEPUB(filename, raw)
}

func decodeTXT(raw []byte) (string, string, error) {
	if bytes.HasPrefix(raw, []byte{0xef, 0xbb, 0xbf}) {
		return string(raw[3:]), "utf-8-sig", nil
	}
	if len(raw) >= 2 && ((raw[0] == 0xff && raw[1] == 0xfe) || (raw[0] == 0xfe && raw[1] == 0xff)) {
		little := raw[0] == 0xff
		words := make([]uint16, 0, (len(raw)-2)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			if little {
				words = append(words, uint16(raw[i])|uint16(raw[i+1])<<8)
			} else {
				words = append(words, uint16(raw[i])<<8|uint16(raw[i+1]))
			}
		}
		return string(utf16.Decode(words)), "utf-16", nil
	}
	if utf8.Valid(raw) {
		return string(raw), "utf-8", nil
	}
	reader := transform.NewReader(bytes.NewReader(raw), simplifiedchinese.GB18030.NewDecoder())
	decoded, err := io.ReadAll(reader)
	if err != nil || !utf8.Valid(decoded) {
		return "", "", fmt.Errorf("无法可靠识别 TXT 编码，请转换为 UTF-8 后重试")
	}
	return string(decoded), "gb18030", nil
}

func parseTXT(filename string, raw []byte) (domain.Book, error) {
	text, enc, err := decodeTXT(raw)
	if err != nil {
		return domain.Book{}, err
	}
	probe := []rune(textproc.Normalize(firstRunes(text, 20000), "auto"))
	cjk := 0
	for _, r := range probe {
		if r >= 0x3040 && r <= 0x9fff {
			cjk++
		}
	}
	language := "en"
	if float64(cjk)/float64(max(1, len(probe))) > .15 {
		language = "zh"
	}
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
	bounds := []int{}
	for i, line := range lines {
		if chapterRE.MatchString(strings.TrimSpace(line)) {
			bounds = append(bounds, i)
		}
	}
	chapters := []domain.Chapter{}
	if len(bounds) == 0 {
		chapters = append(chapters, domain.Chapter{Position: 0, Title: "正文", RawText: text, NormalizedText: textproc.Normalize(text, language), Included: true})
	} else {
		if bounds[0] > 0 && strings.TrimSpace(strings.Join(lines[:bounds[0]], "")) != "" {
			bounds = append([]int{0}, bounds...)
		}
		bounds = append(bounds, len(lines))
		for i := 0; i+1 < len(bounds); i++ {
			left, right := bounds[i], bounds[i+1]
			block := strings.TrimSpace(strings.Join(lines[left:right], "\n"))
			if block == "" {
				continue
			}
			titleLine := strings.TrimSpace(lines[left])
			title := "正文"
			body := block
			if chapterRE.MatchString(titleLine) {
				title = titleLine
				body = strings.TrimSpace(strings.Join(lines[left+1:right], "\n"))
				if body == "" {
					body = title
				}
			}
			chapters = append(chapters, domain.Chapter{Position: len(chapters), Title: title, RawText: block, NormalizedText: textproc.Normalize(body, language), Included: true})
		}
	}
	title := strings.TrimSpace(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename)))
	if title == "" {
		title = "未命名书籍"
	}
	return domain.Book{Title: title, Language: language, Chapters: chapters, Warnings: []string{"TXT 编码识别为 " + enc}}, nil
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

type containerXML struct {
	Rootfiles []struct {
		FullPath string `xml:"full-path,attr"`
	} `xml:"rootfiles>rootfile"`
}
type packageXML struct {
	Metadata struct {
		Title       string `xml:"title"`
		Creator     string `xml:"creator"`
		Language    string `xml:"language"`
		Description string `xml:"description"`
		Meta        []struct {
			Name    string `xml:"name,attr"`
			Content string `xml:"content,attr"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest []struct {
		ID         string `xml:"id,attr"`
		Href       string `xml:"href,attr"`
		MediaType  string `xml:"media-type,attr"`
		Properties string `xml:"properties,attr"`
	} `xml:"manifest>item"`
	Spine struct {
		TOC   string `xml:"toc,attr"`
		Items []struct {
			IDRef  string `xml:"idref,attr"`
			Linear string `xml:"linear,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}
type manifestItem struct{ ID, Href, MediaType, Properties string }
type tocEntry struct{ Fragment, Title string }

func parseEPUB(filename string, raw []byte) (domain.Book, error) {
	parsed, err := epubreader.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return domain.Book{}, fmt.Errorf("EPUB 解析失败：%v", err)
	}
	defer parsed.Close()
	md := parsed.Metadata()
	book := domain.Book{Warnings: append([]string{}, parsed.Warnings()...)}
	if len(md.Titles) > 0 {
		book.Title = strings.TrimSpace(md.Titles[0])
	}
	if book.Title == "" {
		book.Title = strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	}
	if len(md.Authors) > 0 {
		book.Author = strings.TrimSpace(md.Authors[0].Name)
	}
	if len(md.Language) > 0 {
		book.Language = strings.TrimSpace(md.Language[0])
	}
	if book.Language == "" {
		book.Language = "auto"
	}
	book.Description = strings.TrimSpace(md.Description)
	entriesBySpine := map[int][]tocEntry{}
	var flatten func([]epubreader.TOCItem)
	flatten = func(items []epubreader.TOCItem) {
		for _, item := range items {
			if item.SpineIndex >= 0 {
				fragment := ""
				if parts := strings.SplitN(item.Href, "#", 2); len(parts) == 2 {
					fragment = parts[1]
				}
				entriesBySpine[item.SpineIndex] = append(entriesBySpine[item.SpineIndex], tocEntry{fragment, item.Title})
			}
			flatten(item.Children)
		}
	}
	flatten(parsed.TOC())
	for spineIndex, ch := range parsed.Chapters() {
		if !ch.Linear {
			continue
		}
		content, e := ch.RawContent()
		if e != nil {
			return domain.Book{}, fmt.Errorf("EPUB 清单引用了不存在的文件：%s", ch.Href)
		}
		entries := entriesBySpine[spineIndex]
		if len(entries) > 0 {
			sections := visibleSections(content, entries)
			if len(sections) > 0 {
				for _, section := range sections {
					href := ch.Href
					book.Chapters = append(book.Chapters, domain.Chapter{Position: len(book.Chapters), Title: truncateRunes(section.Title, 300), Href: &href, RawText: section.Text, NormalizedText: textproc.Normalize(section.Text, book.Language), Included: true})
				}
				continue
			}
		}
		text, heading, links := visibleText(content)
		if text == "" || (isTOCTitle(heading, text) && links >= 3) {
			book.Warnings = append(book.Warnings, "跳过无正文或仅含导航的 spine 项："+ch.Href)
			continue
		}
		if ch.Title != "" {
			heading = ch.Title
		}
		if heading == "" {
			heading = fmt.Sprintf("章节 %d", len(book.Chapters)+1)
		}
		href := ch.Href
		book.Chapters = append(book.Chapters, domain.Chapter{Position: len(book.Chapters), Title: truncateRunes(heading, 300), Href: &href, RawText: text, NormalizedText: textproc.Normalize(text, book.Language), Included: true})
	}
	if len(book.Chapters) == 0 {
		return domain.Book{}, fmt.Errorf("EPUB spine 中没有可朗读章节")
	}
	if cover, e := parsed.Cover(); e == nil {
		book.Cover = cover.Data
		book.CoverExtension = filepath.Ext(cover.Path)
	}
	return book, nil
}

func readZip(files map[string]*zip.File, name string) ([]byte, error) {
	f, ok := files[path.Clean(name)]
	if !ok {
		return nil, fmt.Errorf("missing")
	}
	r, e := f.Open()
	if e != nil {
		return nil, e
	}
	defer r.Close()
	return io.ReadAll(r)
}
func joinEPUB(base, href string) string {
	u, _ := url.PathUnescape(strings.Split(href, "#")[0])
	return path.Clean(path.Join(base, u))
}

func parseNav(data []byte) map[string][]tocEntry {
	result := map[string][]tocEntry{}
	doc, e := html.Parse(bytes.NewReader(data))
	if e != nil {
		return result
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			href := attr(n, "href")
			title := strings.TrimSpace(nodeText(n))
			if href != "" && title != "" {
				u, _ := url.PathUnescape(href)
				parts := strings.SplitN(u, "#", 2)
				frag := ""
				if len(parts) == 2 {
					frag = parts[1]
				}
				key := path.Clean(strings.TrimPrefix(parts[0], "./"))
				result[key] = append(result[key], tocEntry{frag, title})
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return result
}
func parseNCX(data []byte) map[string][]tocEntry {
	type point struct {
		Label  string  `xml:"navLabel>text"`
		Src    string  `xml:"content>src,attr"`
		Points []point `xml:"navPoint"`
	}
	var nav struct {
		Points []point `xml:"navMap>navPoint"`
	}
	result := map[string][]tocEntry{}
	if xml.Unmarshal(data, &nav) != nil {
		return result
	}
	var add func([]point)
	add = func(ps []point) {
		for _, p := range ps {
			parts := strings.SplitN(p.Src, "#", 2)
			frag := ""
			if len(parts) == 2 {
				frag = parts[1]
			}
			key := path.Clean(strings.TrimPrefix(parts[0], "./"))
			result[key] = append(result[key], tocEntry{frag, strings.TrimSpace(p.Label)})
			add(p.Points)
		}
	}
	add(nav.Points)
	return result
}

var blockTags = map[string]bool{"address": true, "article": true, "aside": true, "blockquote": true, "br": true, "caption": true, "dd": true, "div": true, "dl": true, "dt": true, "figcaption": true, "figure": true, "footer": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "header": true, "hr": true, "li": true, "main": true, "ol": true, "p": true, "pre": true, "section": true, "table": true, "td": true, "th": true, "tr": true, "ul": true}
var dropTags = map[string]bool{"audio": true, "button": true, "canvas": true, "form": true, "head": true, "iframe": true, "input": true, "nav": true, "noscript": true, "object": true, "script": true, "select": true, "style": true, "svg": true, "textarea": true, "video": true}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
func hidden(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if dropTags[n.Data] || attr(n, "hidden") != "" || strings.EqualFold(attr(n, "aria-hidden"), "true") {
		return true
	}
	style := strings.ToLower(strings.ReplaceAll(attr(n, "style"), " ", ""))
	class := strings.ToLower(attr(n, "class"))
	return strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden") || strings.Contains(class, "noteref")
}
func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		if hidden(x) {
			return
		}
		if x.Type == html.TextNode {
			b.WriteString(" " + strings.Join(strings.Fields(x.Data), " "))
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.TrimSpace(b.String())
}
func cleanPieces(parts []string) string {
	s := strings.Join(parts, " ")
	s = regexp.MustCompile(` *\n *`).ReplaceAllString(s, "\n")
	s = regexp.MustCompile(`\n{3,}`).ReplaceAllString(s, "\n\n")
	s = regexp.MustCompile(`[ \t]{2,}`).ReplaceAllString(s, " ")
	s = regexp.MustCompile(`\s*[↩↵]\s*$`).ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}
func visibleText(data []byte) (string, string, int) {
	doc, e := html.Parse(bytes.NewReader(data))
	if e != nil {
		return "", "", 0
	}
	parts := []string{}
	heading := ""
	links := 0
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if hidden(n) {
			return
		}
		if n.Type == html.ElementNode {
			if n.Data == "a" && attr(n, "href") != "" {
				links++
			}
			if heading == "" && (n.Data == "h1" || n.Data == "h2" || n.Data == "h3") {
				heading = nodeText(n)
			}
			if blockTags[n.Data] {
				if n.Data == "br" {
					parts = append(parts, "\n")
				} else {
					parts = append(parts, "\n\n")
				}
			}
		}
		if n.Type == html.TextNode {
			if v := strings.Join(strings.Fields(n.Data), " "); v != "" {
				parts = append(parts, v)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return cleanPieces(parts), heading, links
}

type section struct{ Title, Text string }

func visibleSections(data []byte, entries []tocEntry) []section {
	doc, e := html.Parse(bytes.NewReader(data))
	if e != nil {
		return nil
	}
	buckets := make([][]string, len(entries))
	anchors := map[string]int{}
	active := -1
	for i, x := range entries {
		if x.Fragment != "" {
			anchors[x.Fragment] = i
		} else if active < 0 {
			active = i
		}
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if hidden(n) {
			return
		}
		if n.Type == html.ElementNode {
			if id := attr(n, "id"); anchors[id] >= 0 && id != "" {
				if idx, ok := anchors[id]; ok {
					active = idx
				}
			}
			if name := attr(n, "name"); name != "" {
				if idx, ok := anchors[name]; ok {
					active = idx
				}
			}
			if active >= 0 && blockTags[n.Data] {
				if n.Data == "br" {
					buckets[active] = append(buckets[active], "\n")
				} else {
					buckets[active] = append(buckets[active], "\n\n")
				}
			}
		}
		if n.Type == html.TextNode && active >= 0 {
			if v := strings.Join(strings.Fields(n.Data), " "); v != "" {
				buckets[active] = append(buckets[active], v)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	out := []section{}
	for i, b := range buckets {
		if t := cleanPieces(b); t != "" {
			out = append(out, section{entries[i].Title, t})
		}
	}
	return out
}
func isTOCTitle(heading, text string) bool {
	h := strings.ToLower(strings.TrimSpace(heading))
	first := strings.ToLower(strings.TrimSpace(strings.Split(text, "\n")[0]))
	for _, x := range []string{"table of contents", "contents", "目录"} {
		if h == x || first == x {
			return true
		}
	}
	return false
}
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}
