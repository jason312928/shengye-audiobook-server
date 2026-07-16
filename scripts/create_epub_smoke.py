from __future__ import annotations

import argparse
from pathlib import Path

from ebooklib import epub


def build_epub(destination: Path) -> None:
    book = epub.EpubBook()
    book.set_identifier("shengye-epub-smoke")
    book.set_title("EPUB 端到端验收")
    book.set_language("zh")
    book.add_author("Codex")

    first = epub.EpubHtml(title="第一章 清晨", file_name="chapter-1.xhtml", lang="zh")
    first.content = "<h1>第一章 清晨</h1><p>晨光越过窗沿，安静地落在书页上。</p>"
    second = epub.EpubHtml(title="第二章 远行", file_name="chapter-2.xhtml", lang="zh")
    second.content = "<h1>第二章 远行</h1><p>列车穿过原野，故事在风里继续向前。</p>"
    book.add_item(first)
    book.add_item(second)
    book.toc = (
        epub.Link(first.file_name, first.title, "chapter-1"),
        epub.Link(second.file_name, second.title, "chapter-2"),
    )
    book.spine = ["nav", first, second]
    book.add_item(epub.EpubNcx())
    book.add_item(epub.EpubNav())
    destination.parent.mkdir(parents=True, exist_ok=True)
    epub.write_epub(str(destination), book)


def main() -> None:
    parser = argparse.ArgumentParser(description="创建声页端到端 EPUB 验收文件")
    parser.add_argument("destination", type=Path)
    args = parser.parse_args()
    build_epub(args.destination.resolve())


if __name__ == "__main__":
    main()
