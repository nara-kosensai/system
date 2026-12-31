package app

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// ImportRowLimit は一度に取り込める行の上限（10-FR-61）。
const ImportRowLimit = 10000

// ErrImportTooLarge は取込の行数が上限を超えたとき（10-FR-61）。
var ErrImportTooLarge = errors.New("directory: import is limited to 10,000 rows")

// ErrImportFormat は取込の CSV の形が違うとき（見出しが名簿と違う、列の数が違う、など）。
var ErrImportFormat = errors.New("directory: CSV format does not match the roster")

// ErrImportEncoding は文字コードが UTF-8 でも Shift_JIS でもないとき（10-FR-61）。
var ErrImportEncoding = errors.New("directory: cannot read the character encoding (use UTF-8 or Shift_JIS)")

// DecodeImportCSV は取込の CSV の文字コードを判定して UTF-8 の文字列にする（10-FR-61）。
// UTF-8 の BOM があれば UTF-8 として BOM を外す。BOM がなく UTF-8 として正しければ UTF-8。
// それ以外は Shift_JIS として読む。
func DecodeImportCSV(b []byte) (string, error) {
	if bytes.HasPrefix(b, []byte("\xef\xbb\xbf")) {
		return string(b[3:]), nil
	}
	if utf8.Valid(b) {
		return string(b), nil
	}
	out, err := japanese.ShiftJIS.NewDecoder().Bytes(b)
	if err != nil {
		return "", ErrImportEncoding
	}
	return string(out), nil
}

// ImportRow は取込の CSV の一行（見出しの順）。値はまだ検証していない（取込の確認画面で検査する）。
type ImportRow struct {
	Line          int
	Participation string
	Kind          string
	Name          string
	Email         string
	Role          string
}

// ParseImportCSV は名簿の CSV（RosterCSV と同じ見出し）を行にする。行数は1万行まで（10-FR-61）。
// 見出しは「参加,種類,氏名,メール,役割」でなければならない。
func ParseImportCSV(text string) ([]ImportRow, error) {
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = 5
	head, err := r.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, ErrImportFormat
	}
	if strings.Join(head, ",") != "参加,種類,氏名,メール,役割" {
		return nil, ErrImportFormat
	}
	var rows []ImportRow
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, ErrImportFormat
		}
		if len(rows) >= ImportRowLimit {
			return nil, ErrImportTooLarge
		}
		line, _ := r.FieldPos(0)
		rows = append(rows, ImportRow{Line: line, Participation: rec[0], Kind: rec[1], Name: rec[2], Email: rec[3], Role: rec[4]})
	}
	return rows, nil
}
