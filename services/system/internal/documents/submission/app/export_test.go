package app

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestSafeFileNameReplacesWithFullWidth(t *testing.T) {
	cases := map[string]string{
		`a\b/c:d*e?f"g<h>i|j`: "a＼b／c：d＊e？f＂g＜h＞i｜j",
		"普通の名前.pdf":           "普通の名前.pdf",
		"tab\there\n":         "tab＿here＿",
	}
	for in, want := range cases {
		if got := safeFileName(in); got != want {
			t.Errorf("safeFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUniqueNameAddsSuffixBeforeExt(t *testing.T) {
	used := map[string]bool{}
	got := []string{
		uniqueName(used, "a_b.pdf"),
		uniqueName(used, "a_b.pdf"),
		uniqueName(used, "a_b.pdf"),
		uniqueName(used, "a_b.json"),
	}
	want := []string{"a_b.pdf", "a_b_2.pdf", "a_b_3.pdf", "a_b.json"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("uniqueName #%d = %q, want %q", i, got[i], want[i])
		}
	}
}

// ZIP の中の名前は UTF-8 の旗つきで、全角に直した名前になる（13-FR-26）。
func TestZipEntryHasUTF8FlagAndSafeName(t *testing.T) {
	var buf bytes.Buffer
	zw := &zipWriter{w: zip.NewWriter(&buf), used: map[string]bool{}}
	if err := zw.add("2026年度_販売届_A/団体_第1版.pdf", []byte("pdf")); err != nil {
		t.Fatal(err)
	}
	if err := zw.w.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.File) != 1 {
		t.Fatalf("%d entries, want 1", len(r.File))
	}
	f := r.File[0]
	if want := "2026年度_販売届_A／団体_第1版.pdf"; f.Name != want {
		t.Errorf("name = %q, want %q", f.Name, want)
	}
	if f.Flags&0x800 == 0 {
		t.Errorf("flags = %#x, want the UTF-8 flag (0x800)", f.Flags)
	}
	if f.Method != zip.Deflate {
		t.Errorf("method = %d, want Deflate", f.Method)
	}
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	body, _ := io.ReadAll(rc)
	if string(body) != "pdf" {
		t.Errorf("body = %q", body)
	}
}

func TestExhibitorCSVRowsAndEscaping(t *testing.T) {
	rows := []ExhibitorRow{
		{OrganizationName: "A団体", Name: "=HYPERLINK()", Kind: "shop", Location: "体育館", Representatives: []string{"山田", "鈴木"},
			Teachers: []string{"先生1", "先生2"}, CustomerCode: "C-1"},
		{OrganizationName: "B団体", Name: "展示", Kind: "exhibit"},
	}
	data, err := exhibitorCSV(rows)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.HasPrefix(s, "\ufeff団体名,企画名,種類,場所,代表者,担当教員,顧客コード\n") {
		t.Fatalf("header or BOM missing: %q", s)
	}
	if !strings.Contains(s, "A団体,'=HYPERLINK(),模擬店,体育館,山田、鈴木,先生1、先生2,C-1\n") {
		t.Errorf("first row wrong: %q", s)
	}
	if !strings.Contains(s, "B団体,展示,展示,,,,\n") {
		t.Errorf("second row wrong: %q", s)
	}
}
