package domain

import (
	"archive/zip"
	"bytes"
	"errors"
	"testing"
)

func zipWith(names ...string) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, n := range names {
		f, _ := w.Create(n)
		f.Write([]byte("x"))
	}
	w.Close()
	return buf.Bytes()
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"a.pdf", []byte("%PDF-1.7 ..."), "pdf"},
		{"a.png", []byte("\x89PNG\r\n\x1a\nrest"), "png"},
		{"a.jpg", []byte{0xFF, 0xD8, 0xFF, 0xE0}, "jpeg"},
		{"a.webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "webp"},
		{"a.heic", []byte("\x00\x00\x00\x18ftypheic\x00"), "heic"},
		{"a.docx", zipWith("word/document.xml"), "docx"},
		{"a.xlsx", zipWith("xl/workbook.xml"), "xlsx"},
	}
	for _, c := range cases {
		got, err := Detect(c.name, c.data)
		if err != nil || got != c.want {
			t.Fatalf("%s: %s %v（want %s）", c.name, got, err, c.want)
		}
	}
	if _, err := Detect("a.docm", zipWith("word/document.xml")); !errors.Is(err, ErrMacro) {
		t.Fatalf("docm を通した: %v", err)
	}
	if _, err := Detect("a.docx", zipWith("word/document.xml", "word/vbaProject.bin")); !errors.Is(err, ErrMacro) {
		t.Fatalf("マクロ入りの docx を通した: %v", err)
	}
	if _, err := Detect("a.exe", []byte("MZ\x90\x00")); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("exe を通した: %v", err)
	}
	if _, err := Detect("a.pdf", make([]byte, MaxSize+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("大きすぎるのを通した: %v", err)
	}
}
