from __future__ import annotations

import re
from pathlib import Path
from urllib.parse import unquote, urldefrag

import ebooklib
from bs4 import BeautifulSoup, NavigableString, Tag
from ebooklib import epub

from shengye.domain import BookData, ChapterData
from shengye.text.normalization import normalize_text

_BLOCK_TAGS = {
    "address",
    "article",
    "aside",
    "blockquote",
    "br",
    "caption",
    "dd",
    "div",
    "dl",
    "dt",
    "figcaption",
    "figure",
    "footer",
    "h1",
    "h2",
    "h3",
    "h4",
    "h5",
    "h6",
    "header",
    "hr",
    "li",
    "main",
    "ol",
    "p",
    "pre",
    "section",
    "table",
    "td",
    "th",
    "tr",
    "ul",
}
_DROP_TAGS = {
    "audio",
    "button",
    "canvas",
    "form",
    "head",
    "iframe",
    "input",
    "nav",
    "noscript",
    "object",
    "script",
    "select",
    "style",
    "svg",
    "textarea",
    "video",
}


def _metadata_first(book: epub.EpubBook, namespace: str, name: str) -> str:
    values = book.get_metadata(namespace, name)
    return str(values[0][0]).strip() if values else ""


def _toc_entries(book: epub.EpubBook) -> dict[str, list[tuple[str | None, str]]]:
    result: dict[str, list[tuple[str | None, str]]] = {}

    def visit(items: object) -> None:
        if isinstance(items, list | tuple):
            for item in items:
                visit(item)
            return
        href = getattr(items, "href", None)
        title = getattr(items, "title", None)
        if href and title:
            raw_path, fragment = urldefrag(str(href))
            path = unquote(raw_path).lstrip("./")
            result.setdefault(path, []).append(
                (unquote(fragment) if fragment else None, str(title).strip())
            )
        subitems = getattr(items, "subitems", None)
        if subitems:
            visit(subitems)

    visit(book.toc)
    return result


def _visible_soup(content: bytes) -> BeautifulSoup:
    soup = BeautifulSoup(content, "html.parser")
    for tag in soup.find_all(_DROP_TAGS):
        tag.decompose()
    for tag in soup.find_all(True):
        style = str(tag.get("style", "")).replace(" ", "").lower()
        classes = " ".join(tag.get("class", [])).lower()
        if (
            tag.has_attr("hidden")
            or str(tag.get("aria-hidden", "")).lower() == "true"
            or "display:none" in style
            or "visibility:hidden" in style
            or "noteref" in classes
        ):
            tag.decompose()
    return soup


def _pieces_text(pieces: list[str]) -> str:
    text = " ".join(pieces)
    text = re.sub(r" *\n *", "\n", text)
    text = re.sub(r"\n{3,}", "\n\n", text)
    text = re.sub(r"[ \t]{2,}", " ", text)
    text = re.sub(r"\s*[↩↵]\s*$", "", text)
    return text.strip()


def _visible_text(content: bytes) -> str:
    soup = _visible_soup(content)
    pieces: list[str] = []
    root = soup.body or soup
    for node in root.descendants:
        if isinstance(node, NavigableString):
            value = re.sub(r"\s+", " ", str(node))
            if value.strip():
                pieces.append(value.strip())
        elif isinstance(node, Tag) and node.name in _BLOCK_TAGS:
            pieces.append("\n\n" if node.name != "br" else "\n")
    return _pieces_text(pieces)


def _visible_sections(
    content: bytes, entries: list[tuple[str | None, str]]
) -> list[tuple[str, str]]:
    soup = _visible_soup(content)
    root = soup.body or soup
    buckets: list[list[str]] = [[] for _ in entries]
    anchors = {fragment: index for index, (fragment, _) in enumerate(entries) if fragment}
    active = next((index for index, (fragment, _) in enumerate(entries) if fragment is None), None)
    for node in root.descendants:
        if isinstance(node, Tag):
            identifier = str(node.get("id") or node.get("name") or "")
            if identifier in anchors:
                active = anchors[identifier]
            if active is not None and node.name in _BLOCK_TAGS:
                buckets[active].append("\n\n" if node.name != "br" else "\n")
        elif isinstance(node, NavigableString) and active is not None:
            value = re.sub(r"\s+", " ", str(node))
            if value.strip():
                buckets[active].append(value.strip())
    return [
        (title, _pieces_text(buckets[index]))
        for index, (_, title) in enumerate(entries)
        if _pieces_text(buckets[index])
    ]


def _is_generated_toc(content: bytes, text: str) -> bool:
    soup = BeautifulSoup(content, "html.parser")
    heading = soup.find(["h1", "h2", "h3", "title"])
    heading_text = heading.get_text(" ", strip=True).lower() if heading else ""
    first_line = text.splitlines()[0].strip().lower() if text else ""
    return (
        heading_text in {"table of contents", "contents", "目录"}
        or first_line in {"table of contents", "contents", "目录"}
    ) and len(soup.find_all("a", href=True)) >= 3


def _cover(book: epub.EpubBook) -> tuple[bytes | None, str | None]:
    for item in book.get_items():
        if item.get_type() == ebooklib.ITEM_COVER:
            suffix = Path(item.get_name()).suffix.lower() or ".jpg"
            return bytes(item.get_content()), suffix
    cover_id = next((value[0] for value in book.get_metadata("OPF", "cover")), None)
    if cover_id:
        item = book.get_item_with_id(str(cover_id))
        if item:
            return bytes(item.get_content()), Path(item.get_name()).suffix.lower() or ".jpg"
    return None, None


def parse_epub(path: Path) -> BookData:
    book = epub.read_epub(str(path), options={"ignore_ncx": False})
    title = _metadata_first(book, "DC", "title") or path.stem
    author = _metadata_first(book, "DC", "creator")
    language = _metadata_first(book, "DC", "language") or "auto"
    description = _metadata_first(book, "DC", "description")
    toc = _toc_entries(book)
    chapters: list[ChapterData] = []
    warnings: list[str] = []
    for item_id, linear in book.spine:
        if str(linear).lower() == "no":
            continue
        item = book.get_item_with_id(item_id)
        if item is None or item.get_type() != ebooklib.ITEM_DOCUMENT:
            continue
        href = unquote(urldefrag(item.get_name())[0]).lstrip("./")
        content = item.get_content()
        entries = toc.get(href, [])
        if entries:
            sections = _visible_sections(content, entries)
            for chapter_title, raw_text in sections:
                chapters.append(
                    ChapterData(
                        position=len(chapters),
                        title=chapter_title[:300],
                        href=href,
                        raw_text=raw_text,
                        normalized_text=normalize_text(raw_text, language),
                    )
                )
            continue
        raw_text = _visible_text(content)
        if not raw_text or _is_generated_toc(content, raw_text):
            warnings.append(f"跳过无正文或仅含导航的 spine 项：{href}")
            continue
        soup = BeautifulSoup(content, "html.parser")
        heading = soup.find(["h1", "h2", "h3"])
        chapter_title = (
            (heading.get_text(" ", strip=True) if heading else "")
            or f"章节 {len(chapters) + 1}"
        )
        chapters.append(
            ChapterData(
                position=len(chapters),
                title=chapter_title[:300],
                href=href,
                raw_text=raw_text,
                normalized_text=normalize_text(raw_text, language),
            )
        )
    if not chapters:
        raise ValueError("EPUB spine 中没有可朗读章节")
    cover_bytes, cover_extension = _cover(book)
    return BookData(
        title=title,
        author=author,
        language=language,
        description=description,
        cover_bytes=cover_bytes,
        cover_extension=cover_extension,
        chapters=chapters,
        warnings=warnings,
    )
