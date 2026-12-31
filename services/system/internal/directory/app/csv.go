package app

import (
	"bytes"
	"encoding/csv"
	"strings"
)

// RosterCSV は名簿の行を CSV にする（10-FR-70・62）。UTF-8 の BOM 付き。
// 表計算で式として動かないよう、= + - @ で始まる値の先頭に ' を付ける（CSV インジェクション対策）。
func RosterCSV(rows []RosterRow) ([]byte, error) {
	// 日本語版 Excel で文字化けしないよう、UTF-8 の BOM を先頭に付ける
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{"参加", "種類", "氏名", "メール", "役割"}); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if err := w.Write([]string{
			csvSafe(r.ParticipationName), csvSafe(string(r.Kind)), csvSafe(r.DisplayName), csvSafe(r.Email), csvSafe(string(r.Role)),
		}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// csvSafe は、式として解釈されうる先頭の文字に ' を付ける。
func csvSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
