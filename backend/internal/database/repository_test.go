package database

import (
	"path/filepath"
	"testing"
)

func TestUpdateBookPersistsMetadataAndChapters(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "audiobook.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err = db.CreateBook(BookshelfBookInput{
		ID: "book-1", Title: "Before", Author: "Old", Language: "en",
		Description: "Description", SourceFilename: "book.txt", SourceSHA256: "hash",
		SourceKind: "txt", FilePath: filepath.Join(t.TempDir(), "book.txt"),
		ChaptersJSON: `[{"position":1,"title":"One","text":"Text","included":true}]`,
		WarningsJSON: `[]`,
	}); err != nil {
		t.Fatal(err)
	}

	err = db.UpdateBook(
		"book-1",
		"After",
		"New",
		"zh",
		`[{"position":1,"title":"Updated","text":"New text","included":true}]`,
		`[]`,
	)
	if err != nil {
		t.Fatal(err)
	}
	book, err := db.GetBook("book-1")
	if err != nil {
		t.Fatal(err)
	}
	if book["title"] != "After" || book["author"] != "New" || book["language"] != "zh" {
		t.Fatalf("metadata was not persisted: %+v", book)
	}
	if book["chapter_count"] != 1 {
		t.Fatalf("chapter_count = %v, want 1", book["chapter_count"])
	}
}
