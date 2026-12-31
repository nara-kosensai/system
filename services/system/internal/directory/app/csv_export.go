package app

import (
	"bytes"
	"encoding/csv"
	"strconv"
)

// exportCSV は見出しと行を CSV にする（10-FR-62）。UTF-8 の BOM つき、行末は CRLF。
// すべての値に csvSafe をかける（式として動かないように）。
func exportCSV(header []string, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\ufeff") // 日本語版 Excel で文字化けしないよう BOM を付ける
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	if err := w.Write(safeCells(header)); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if err := w.Write(safeCells(r)); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func safeCells(cells []string) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		out[i] = csvSafe(c)
	}
	return out
}

// optInt は値がなければ空の文字列にする
func optInt(v *int) string {
	if v == nil {
		return ""
	}
	return strconv.Itoa(*v)
}

// optStr は値がなければ空の文字列にする
func optStr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// PeopleCSV は年度の人の CSV（10-FR-62）。見出しは id,display_name,kana,email,affiliation,student_no,grade,course,class_name。
// course は学科（person_term.department）を入れる。
func PeopleCSV(rows []PersonRow) ([]byte, error) {
	header := []string{"id", "display_name", "kana", "email", "affiliation", "student_no", "grade", "course", "class_name"}
	out := make([][]string, 0, len(rows))
	for _, p := range rows {
		out = append(out, []string{
			p.ID.String(), p.DisplayName, p.Kana, p.Email, p.Affiliation, p.StudentNo,
			optInt(p.Grade), optStr(p.Department), optStr(p.ClassName),
		})
	}
	return exportCSV(header, out)
}

// StaffCSV はスタッフの所属の CSV（10-FR-62）。見出しは person_id,display_name,department,position。
func StaffCSV(rows []StaffRow) ([]byte, error) {
	header := []string{"person_id", "display_name", "department", "position"}
	out := make([][]string, 0, len(rows))
	for _, s := range rows {
		out = append(out, []string{s.PersonID.String(), s.DisplayName, s.Department, s.Position})
	}
	return exportCSV(header, out)
}

// ParticipationsCSV は年度の参加の CSV（10-FR-62・13-FR-30）。
// 見出しは organization_name,organization_kind,participation_id,kind,name,status,location,owner_department,customer_code。
// owner_department は部門の名前。顧客コードは模擬店だけに入る。
func ParticipationsCSV(rows []ParticipationRow) ([]byte, error) {
	header := []string{"organization_name", "organization_kind", "participation_id", "kind", "name", "status", "location", "owner_department", "customer_code"}
	out := make([][]string, 0, len(rows))
	for _, p := range rows {
		out = append(out, []string{p.OrganizationName, p.OrganizationKind, p.ID.String(), string(p.Kind), p.Name, p.Status,
			p.Location, p.OwnerDepartment, p.CustomerCode})
	}
	return exportCSV(header, out)
}

// MembershipsCSV は年度の所属の CSV（10-FR-62）。
// 取込の見出し（参加,種類,氏名,メール,役割）の前に団体の列を足す。取込はこの列を外してから読む。
func MembershipsCSV(rows []MembershipRow) ([]byte, error) {
	header := []string{"団体", "参加", "種類", "氏名", "メール", "役割"}
	out := make([][]string, 0, len(rows))
	for _, m := range rows {
		out = append(out, []string{m.OrganizationName, m.ParticipationName, string(m.Kind), m.DisplayName, m.Email, string(m.Role)})
	}
	return exportCSV(header, out)
}
