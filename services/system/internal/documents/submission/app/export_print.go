package app

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"time"
)

// 出力の印刷用の HTML（SPEC-13 13-FR-20・21・22）。
// 値は html/template で組むので、利用者の入力は自動でエスケープされる（文字列の連結で HTML を作らない）。
// 版面は A4 に合わせ、PDF の変換（Chromium）に渡す。

// roleLabels は名札に出す役割の表示。
var roleLabels = map[string]string{
	"representative":     "代表者",
	"cook":               "調理従事者",
	"seller":             "販売従事者",
	"ingredient_manager": "食材管理者",
}

// nameTagRoles は名札に出す役割（この順に並べる）。
var nameTagRoles = []string{"representative", "cook", "seller", "ingredient_manager"}

// roleLabel は役割の表示。知らない値はそのまま出す。
func roleLabel(role string) string {
	if l, ok := roleLabels[role]; ok {
		return l
	}
	return role
}

// nameTagsPerPage は名札の一ページの枚数（A4 縦に 2 列 × 5 行。91×55mm）
const nameTagsPerPage = 10

// shopSignsPerPage は店札の一ページの枚数（A4 縦の上下）
const shopSignsPerPage = 2

// chunk は並びを n 個ずつに分ける（最後は端数）。
func chunk[T any](xs []T, n int) [][]T {
	var out [][]T
	for len(xs) > n {
		out = append(out, xs[:n])
		xs = xs[n:]
	}
	if len(xs) > 0 {
		out = append(out, xs)
	}
	return out
}

// ---- 出展者リスト（PDF） ----

type exhibitorRowView struct {
	Org, Name, Kind, Location, Reps, Teachers string
}

type exhibitorListView struct {
	Title string
	At    string
	Rows  []exhibitorRowView
}

var exhibitorListTmpl = template.Must(template.New("exhibitor").Parse(`<!DOCTYPE html>
<html lang="ja">
<head>
<meta charset="utf-8">
<title>{{.Title}}</title>
<style>
@page { size: A4 landscape; margin: 12mm 10mm; }
body { font-family: "Noto Sans CJK JP", "Noto Sans JP", "Hiragino Sans", "Yu Gothic", sans-serif; font-size: 9.5pt; color: #000; background: #fff; margin: 0; }
h1 { font-size: 15pt; margin: 0 0 2mm; }
.at { margin: 0 0 4mm; font-size: 9pt; }
table { border-collapse: collapse; width: 100%; }
th, td { border: 1px solid #000; padding: 1.5mm 2mm; text-align: left; vertical-align: top; }
thead { display: table-header-group; }
tr { page-break-inside: avoid; }
</style>
</head>
<body>
<h1>{{.Title}}</h1>
<p class="at">作成日時 {{.At}}</p>
<table>
<thead><tr><th>団体名</th><th>企画名</th><th>種類</th><th>場所</th><th>代表者</th><th>担当教員</th></tr></thead>
<tbody>{{range .Rows}}<tr><td>{{.Org}}</td><td>{{.Name}}</td><td>{{.Kind}}</td><td>{{.Location}}</td><td>{{.Reps}}</td><td>{{.Teachers}}</td></tr>{{end}}</tbody>
</table>
</body>
</html>
`))

// exhibitorListHTML は出展者リストの HTML を作る（A4 横。作成日時は JST）。
func exhibitorListHTML(n int, rows []ExhibitorRow, at time.Time) ([]byte, error) {
	v := exhibitorListView{
		Title: fmt.Sprintf("%d年度 出展者リスト", n),
		At:    at.In(jst).Format("2006年1月2日 15:04"),
		Rows:  []exhibitorRowView{},
	}
	for _, r := range rows {
		v.Rows = append(v.Rows, exhibitorRowView{
			Org: r.OrganizationName, Name: r.Name, Kind: kindLabel(r.Kind), Location: r.Location,
			Reps: strings.Join(r.Representatives, "、"), Teachers: strings.Join(r.Teachers, "、"),
		})
	}
	var buf bytes.Buffer
	if err := exhibitorListTmpl.Execute(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---- 名札 ----

type nameTagView struct {
	Role, Name, Org, Part string
}

type nameTagPageView struct {
	Tags []nameTagView
}

var nameTagsTmpl = template.Must(template.New("nametags").Parse(`<!DOCTYPE html>
<html lang="ja">
<head>
<meta charset="utf-8">
<title>名札</title>
<style>
@page { size: A4 portrait; margin: 0; }
body { font-family: "Noto Sans CJK JP", "Noto Sans JP", "Hiragino Sans", "Yu Gothic", sans-serif; color: #000; background: #fff; margin: 0; }
.page { box-sizing: border-box; width: 210mm; height: 297mm; padding: 11mm 14mm; overflow: hidden; display: grid; grid-template-columns: 91mm 91mm; grid-template-rows: repeat(5, 55mm); page-break-after: always; }
.page:last-child { page-break-after: auto; }
.tag { box-sizing: border-box; width: 91mm; height: 55mm; border: 0.3mm dashed #888; padding: 4mm 5mm; overflow: hidden; display: flex; flex-direction: column; justify-content: center; }
.role { font-size: 10pt; margin: 0; }
.name { font-size: 24pt; font-weight: bold; margin: 1mm 0; line-height: 1.2; }
.org { font-size: 12pt; margin: 0; }
.part { font-size: 9pt; margin: 1mm 0 0; color: #333; }
</style>
</head>
<body>
<main>{{range .}}<section class="page">{{range .Tags}}<div class="tag"><p class="role">{{.Role}}</p><p class="name">{{.Name}}</p><p class="org">{{.Org}}</p><p class="part">{{.Part}}</p></div>{{end}}</section>{{end}}</main>
</body>
</html>
`))

// nameTagsHTML は名札の HTML を作る。一ページに十枚。
func nameTagsHTML(rows []NameTagRow) ([]byte, error) {
	var pages []nameTagPageView
	for _, group := range chunk(rows, nameTagsPerPage) {
		p := nameTagPageView{}
		for _, r := range group {
			p.Tags = append(p.Tags, nameTagView{Role: roleLabel(r.Role), Name: r.PersonName, Org: r.OrganizationName, Part: r.ParticipationName})
		}
		pages = append(pages, p)
	}
	var buf bytes.Buffer
	if err := nameTagsTmpl.Execute(&buf, pages); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---- 店札 ----

type shopSignView struct {
	Name, Org, Loc string
}

type shopSignPageView struct {
	Signs []shopSignView
}

var shopSignsTmpl = template.Must(template.New("shopsigns").Parse(`<!DOCTYPE html>
<html lang="ja">
<head>
<meta charset="utf-8">
<title>店札</title>
<style>
@page { size: A4 portrait; margin: 0; }
body { font-family: "Noto Sans CJK JP", "Noto Sans JP", "Hiragino Sans", "Yu Gothic", sans-serif; color: #000; background: #fff; margin: 0; }
.page { box-sizing: border-box; width: 210mm; height: 297mm; overflow: hidden; display: flex; flex-direction: column; page-break-after: always; }
.page:last-child { page-break-after: auto; }
.sign { box-sizing: border-box; width: 210mm; height: 148.5mm; padding: 14mm; border-bottom: 0.3mm dashed #888; display: flex; flex-direction: column; justify-content: center; }
.name { font-size: 60pt; font-weight: bold; margin: 0; line-height: 1.15; word-break: break-all; }
.org { font-size: 22pt; margin: 4mm 0 0; }
.loc { font-size: 18pt; margin: 3mm 0 0; }
</style>
</head>
<body>
<main>{{range .}}<section class="page">{{range .Signs}}<div class="sign"><p class="name">{{.Name}}</p><p class="org">{{.Org}}</p>{{if .Loc}}<p class="loc">場所: {{.Loc}}</p>{{end}}</div>{{end}}</section>{{end}}</main>
</body>
</html>
`))

// shopSignsHTML は店札の HTML を作る。一ページに二枚（上下）。
func shopSignsHTML(rows []ExhibitorRow) ([]byte, error) {
	var pages []shopSignPageView
	for _, group := range chunk(rows, shopSignsPerPage) {
		p := shopSignPageView{}
		for _, r := range group {
			p.Signs = append(p.Signs, shopSignView{Name: r.Name, Org: r.OrganizationName, Loc: r.Location})
		}
		pages = append(pages, p)
	}
	var buf bytes.Buffer
	if err := shopSignsTmpl.Execute(&buf, pages); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
