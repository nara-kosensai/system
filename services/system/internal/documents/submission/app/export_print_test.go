package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/pdf"
)

// 呼ばれた中身と用紙の設定を記録し、決まった結果を返す PDF の変換
type recordPDF struct {
	html []byte
	opt  pdf.Options
	err  error
}

func (r *recordPDF) HTMLToPDF(_ context.Context, html []byte, opt pdf.Options) ([]byte, error) {
	r.html, r.opt = html, opt
	if r.err != nil {
		return nil, r.err
	}
	return []byte("%PDF-1.7 fake"), nil
}

func TestNameTagsPaginatesTenPerPage(t *testing.T) {
	var rows []NameTagRow
	for i := 0; i < 11; i++ {
		rows = append(rows, NameTagRow{Role: "cook", PersonName: "人" + strings.Repeat("あ", i), OrganizationName: "団体", ParticipationName: "店"})
	}
	html, err := nameTagsHTML(rows)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	if n := strings.Count(s, `class="page"`); n != 2 {
		t.Errorf("pages = %d, want 2", n)
	}
	if n := strings.Count(s, `class="tag"`); n != 11 {
		t.Errorf("tags = %d, want 11", n)
	}
}

func TestNameTagsRoleLabelsAndEscaping(t *testing.T) {
	rows := []NameTagRow{
		{Role: "representative", PersonName: "<script>x</script>", OrganizationName: "A & B", ParticipationName: "店"},
		{Role: "seller", PersonName: "販売", OrganizationName: "団体", ParticipationName: "店"},
		{Role: "ingredient_manager", PersonName: "食材", OrganizationName: "団体", ParticipationName: "店"},
	}
	html, err := nameTagsHTML(rows)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, label := range []string{"代表者", "販売従事者", "食材管理者"} {
		if !strings.Contains(s, label) {
			t.Errorf("label %q missing", label)
		}
	}
	if strings.Contains(s, "<script>x</script>") || !strings.Contains(s, "&lt;script&gt;x&lt;/script&gt;") {
		t.Errorf("name is not escaped: %s", s)
	}
	if !strings.Contains(s, "A &amp; B") {
		t.Errorf("organization is not escaped")
	}
}

func TestShopSignsTwoPerPage(t *testing.T) {
	rows := []ExhibitorRow{
		{OrganizationName: "A団体", Name: "焼きそば", Location: "体育館前"},
		{OrganizationName: "B団体", Name: "<b>たこ焼き</b>"},
		{OrganizationName: "C団体", Name: "かき氷", Location: "中庭"},
	}
	html, err := shopSignsHTML(rows)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	if n := strings.Count(s, `class="page"`); n != 2 {
		t.Errorf("pages = %d, want 2", n)
	}
	if n := strings.Count(s, `class="sign"`); n != 3 {
		t.Errorf("signs = %d, want 3", n)
	}
	if !strings.Contains(s, "場所: 体育館前") || strings.Contains(s, "場所: <") {
		t.Errorf("location line wrong")
	}
	if strings.Contains(s, "<b>") {
		t.Errorf("name is not escaped")
	}
}

func TestExhibitorListHTMLColumnsAndTitle(t *testing.T) {
	at := time.Date(2026, 12, 19, 1, 30, 0, 0, time.UTC) // JST で 10:30
	rows := []ExhibitorRow{{OrganizationName: "A団体", Name: "展示A", Kind: "exhibit", Location: "体育館",
		Representatives: []string{"山田", "鈴木"}, Teachers: []string{"先生"}}}
	html, err := exhibitorListHTML(2026, rows, at)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, want := range []string{"2026年度 出展者リスト", "作成日時 2026年12月19日 10:30", "<th>団体名</th>", "<th>担当教員</th>",
		"<td>展示</td>", "<td>山田、鈴木</td>", "@page { size: A4 landscape"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
}

// 出展者の行を返す保存先（出展者リストの PDF の検査用）
type exhibitorExports struct {
	ExportStore
}

func (exhibitorExports) FiscalYearNumber(context.Context, uuid.UUID) (int, error) { return 2026, nil }
func (exhibitorExports) ExhibitorRows(context.Context, uuid.UUID, string) ([]ExhibitorRow, error) {
	return []ExhibitorRow{{OrganizationName: "A団体", Name: "展示A", Kind: "exhibit"}}, nil
}

func TestExhibitorListPDFUsesLandscapeAndNeedsPDF(t *testing.T) {
	rp := &recordPDF{}
	s := &Service{Exports: exhibitorExports{}, PDF: rp, Now: func() time.Time { return time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC) }}
	name, ctype, data, err := s.buildExhibitorListPDF(context.Background(), ExportParams{FiscalYearID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if name != "2026年度_出展者リスト.pdf" || ctype != "application/pdf" || string(data) != "%PDF-1.7 fake" {
		t.Errorf("name=%q ctype=%q", name, ctype)
	}
	if !rp.opt.Landscape {
		t.Errorf("exhibitor list PDF must be landscape")
	}

	none := &Service{Exports: exhibitorExports{}, Now: time.Now}
	if _, _, _, err := none.buildExhibitorListPDF(context.Background(), ExportParams{}); !errors.Is(err, ErrPDFNotConfigured) {
		t.Errorf("without the PDF port: %v, want ErrPDFNotConfigured", err)
	}
}

func TestPDFOutputsRefuseWithoutPDFPort(t *testing.T) {
	s := &Service{Exports: exhibitorExports{}, Now: time.Now}
	builds := map[string]func() error{
		"name-tags": func() error {
			_, _, _, err := s.buildNameTags(context.Background(), ExportParams{FiscalYearID: uuid.New()})
			return err
		},
		"shop-signs": func() error {
			_, _, _, err := s.buildShopSigns(context.Background(), ExportParams{FiscalYearID: uuid.New()})
			return err
		},
	}
	for kind, build := range builds {
		if err := build(); !errors.Is(err, ErrPDFNotConfigured) {
			t.Errorf("%s without the PDF port: %v", kind, err)
		}
	}
}

func TestWorkExportStoresPDFNotConfiguredText(t *testing.T) {
	fx := &finishRecorder{claim: Export{ID: uuid.New(), Kind: ExportKindNameTags, Params: ExportParams{FiscalYearID: uuid.New()}, PersonID: uuid.New(), CreatedAt: time.Now()}}
	s := &Service{Exports: fx, Now: time.Now}
	e, did, err := s.WorkExport(context.Background())
	if !did || !errors.Is(err, ErrPDFNotConfigured) {
		t.Fatalf("did=%v err=%v", did, err)
	}
	if e.State != ExportFailed || e.Error != "the PDF service is not configured" {
		t.Errorf("state=%q error=%q", e.State, e.Error)
	}
}

// 作る一件を渡し、結果を記録する保存先（WorkExport の検査用）
type finishRecorder struct {
	ExportStore
	claim    Export
	finished *Export
}

func (f *finishRecorder) ClaimExport(context.Context) (Export, bool, error) {
	if f.finished != nil {
		return Export{}, false, nil
	}
	return f.claim, true, nil
}

func (f *finishRecorder) FinishExport(_ context.Context, e Export) error {
	f.finished = &e
	return nil
}

func (f *finishRecorder) FiscalYearNumber(context.Context, uuid.UUID) (int, error) { return 2026, nil }
func (f *finishRecorder) PersonName(context.Context, uuid.UUID) (string, error) {
	return "管理者", nil
}
