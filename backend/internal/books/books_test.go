package books

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestTXTGB18030AndChapters(t *testing.T) {
	raw := []byte{0xb5, 0xda, 0xd2, 0xbb, 0xd5, 0xc2, 0x0a, 0xd5, 0xfd, 0xce, 0xc4}
	book, e := Parse("测试.txt", "txt", raw)
	if e != nil {
		t.Fatal(e)
	}
	if book.Language != "zh" || len(book.Chapters) != 1 || book.Chapters[0].Title != "第一章" {
		t.Fatalf("unexpected book: %#v", book)
	}
}

func TestEPUBSpineAndTOCFragments(t *testing.T) {
	raw := fixtureEPUB(t)
	book, e := Parse("book.epub", "epub", raw)
	if e != nil {
		t.Fatal(e)
	}
	if book.Title != "测试书" || len(book.Chapters) != 2 {
		t.Fatalf("unexpected book: %#v", book)
	}
	if book.Chapters[0].Title != "第一节" || book.Chapters[1].Title != "第二节" {
		t.Fatalf("TOC fragments not split: %#v", book.Chapters)
	}
}

func fixtureEPUB(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	add := func(name, content string, store bool) {
		h := &zip.FileHeader{Name: name}
		if store {
			h.Method = zip.Store
		} else {
			h.Method = zip.Deflate
		}
		f, e := w.CreateHeader(h)
		if e != nil {
			t.Fatal(e)
		}
		f.Write([]byte(content))
	}
	add("mimetype", "application/epub+zip", true)
	add("META-INF/container.xml", `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`, false)
	add("OEBPS/content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>测试书</dc:title><dc:language>zh</dc:language><dc:identifier id="id">x</dc:identifier></metadata><manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="c1" href="chapter.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`, false)
	add("OEBPS/nav.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><nav epub:type="toc" xmlns:epub="http://www.idpf.org/2007/ops"><ol><li><a href="chapter.xhtml#one">第一节</a></li><li><a href="chapter.xhtml#two">第二节</a></li></ol></nav></body></html>`, false)
	add("OEBPS/chapter.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><h1 id="one">第一节</h1><p>第一段正文。</p><h1 id="two">第二节</h1><p>第二段正文。</p></body></html>`, false)
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
