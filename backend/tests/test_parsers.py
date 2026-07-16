from __future__ import annotations

from pathlib import Path

from ebooklib import epub
from shengye.parsers.epub import parse_epub
from shengye.parsers.txt import parse_txt


def test_txt_gb18030_and_chapters(tmp_path: Path) -> None:
    path = tmp_path / "novel.txt"
    path.write_bytes("第一章 开始\n这里是正文。\n\n第二章 继续\n下一段。".encode("gb18030"))
    book = parse_txt(path, "测试书.txt")
    assert book.title == "测试书"
    assert book.language == "zh"
    assert [chapter.title for chapter in book.chapters] == ["第一章 开始", "第二章 继续"]


def test_epub_uses_spine_order_and_drops_hidden_content(tmp_path: Path) -> None:
    path = tmp_path / "ordered.epub"
    book = epub.EpubBook()
    book.set_identifier("id")
    book.set_title("有序之书")
    book.set_language("zh")
    book.add_author("作者")
    second = epub.EpubHtml(title="第二章", file_name="z-second.xhtml", lang="zh")
    second.content = "<h1>第二章</h1><p>第二段。</p><script>不朗读</script>"
    first = epub.EpubHtml(title="第一章", file_name="a-first.xhtml", lang="zh")
    first.content = "<h1>第一章</h1><p>第一段。</p><p hidden>隐藏文字</p>"
    book.add_item(second)
    book.add_item(first)
    book.toc = (
        epub.Link("a-first.xhtml", "第一章", "c1"),
        epub.Link("z-second.xhtml", "第二章", "c2"),
    )
    book.spine = ["nav", first, second]
    book.add_item(epub.EpubNcx())
    book.add_item(epub.EpubNav())
    epub.write_epub(str(path), book)
    parsed = parse_epub(path)
    assert [chapter.title for chapter in parsed.chapters] == ["第一章", "第二章"]
    assert "隐藏文字" not in parsed.chapters[0].raw_text
    assert "不朗读" not in parsed.chapters[1].raw_text
