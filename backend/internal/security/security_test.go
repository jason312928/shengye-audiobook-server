package security

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestRejectsDisguisedBinary(t *testing.T) {
	if _, e := ValidateUpload([]byte{'a', 0, 'b'}, "book.txt", 100, 10, 1000); e == nil {
		t.Fatal("expected binary rejection")
	}
}
func TestRejectsZipSlip(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	h := &zip.FileHeader{Name: "mimetype", Method: zip.Store}
	f, _ := w.CreateHeader(h)
	f.Write([]byte("application/epub+zip"))
	f, _ = w.Create("../evil")
	f.Write([]byte("x"))
	w.Close()
	if e := ValidateEPUB(b.Bytes(), 10, 1000); e == nil {
		t.Fatal("expected traversal rejection")
	}
}
