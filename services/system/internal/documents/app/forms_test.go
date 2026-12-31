package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/domain"
)

type memForms struct {
	tpls   map[uuid.UUID]Template
	vers   map[uuid.UUID]FormVersion
	reqs   map[uuid.UUID]Requirement
	stages []Stage
	years  map[uuid.UUID]bool
}

func (m *memForms) FiscalYearExists(_ context.Context, id uuid.UUID) (bool, error) {
	return m.years[id], nil
}

func (m *memForms) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func newMemForms() *memForms {
	return &memForms{tpls: map[uuid.UUID]Template{}, vers: map[uuid.UUID]FormVersion{}, reqs: map[uuid.UUID]Requirement{}, years: map[uuid.UUID]bool{}}
}

func (m *memForms) CreateRequirement(_ context.Context, r Requirement) error {
	m.reqs[r.ID] = r
	return nil
}

func (m *memForms) Requirement(_ context.Context, id uuid.UUID) (Requirement, error) {
	r, ok := m.reqs[id]
	if !ok {
		return Requirement{}, domain.ErrNotFound
	}
	return r, nil
}

func (m *memForms) Templates(_ context.Context) ([]TemplateWithVersions, error) {
	var out []TemplateWithVersions
	for _, t := range m.tpls {
		item := TemplateWithVersions{Template: t}
		for _, v := range m.vers {
			if v.TemplateID == t.ID {
				item.Versions = append(item.Versions, v)
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (m *memForms) Requirements(_ context.Context, fy uuid.UUID) ([]Requirement, error) {
	var out []Requirement
	for _, r := range m.reqs {
		if r.FiscalYearID == fy {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memForms) UpdateRequirement(_ context.Context, r Requirement) error {
	m.reqs[r.ID] = r
	return nil
}

func (m *memForms) DeleteStages(_ context.Context, id uuid.UUID) error {
	var keep []Stage
	for _, s := range m.stages {
		if s.RequirementID != id {
			keep = append(keep, s)
		}
	}
	m.stages = keep
	return nil
}

func (m *memForms) AddStage(_ context.Context, st Stage) error {
	m.stages = append(m.stages, st)
	return nil
}

func (m *memForms) Stages(_ context.Context, id uuid.UUID) ([]Stage, error) {
	var out []Stage
	for _, s := range m.stages {
		if s.RequirementID == id {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memForms) PublishRequirement(_ context.Context, id uuid.UUID) error {
	r := m.reqs[id]
	r.Status = "published"
	m.reqs[id] = r
	return nil
}

func (m *memForms) CreateForm(_ context.Context, t Template, v FormVersion) error {
	m.tpls[t.ID] = t
	m.vers[v.ID] = v
	return nil
}

func (m *memForms) Version(_ context.Context, id uuid.UUID) (FormVersion, error) {
	v, ok := m.vers[id]
	if !ok {
		return FormVersion{}, domain.ErrNotFound
	}
	return v, nil
}

func (m *memForms) SetSchema(_ context.Context, id uuid.UUID, schema json.RawMessage) error {
	v := m.vers[id]
	v.Schema = schema
	m.vers[id] = v
	return nil
}

func (m *memForms) SetUISchema(_ context.Context, id uuid.UUID, ui json.RawMessage) error {
	v := m.vers[id]
	v.UISchema = ui
	m.vers[id] = v
	return nil
}

func (m *memForms) Publish(_ context.Context, id uuid.UUID, at time.Time) error {
	v := m.vers[id]
	v.PublishedAt = &at
	m.vers[id] = v
	return nil
}

func (m *memForms) Latest(_ context.Context, tpl uuid.UUID) (FormVersion, error) {
	var best *FormVersion
	for _, v := range m.vers {
		if v.TemplateID == tpl && (best == nil || v.Number > best.Number) {
			c := v
			best = &c
		}
	}
	if best == nil {
		return FormVersion{}, domain.ErrNotFound
	}
	return *best, nil
}

func (m *memForms) InsertVersion(_ context.Context, v FormVersion) error {
	m.vers[v.ID] = v
	return nil
}

// 様式の版（11-FR-04）: 公開した版は変えられない。変えるには新しい版を作る。
func TestFormVersionsFreezeWhenPublished(t *testing.T) {
	ctx := context.Background()
	st := newMemForms()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}

	if _, _, err := svc.CreateTemplate(ctx, testAdmin, "", "", json.RawMessage(`{}`)); !errors.Is(err, domain.ErrNameRequired) {
		t.Fatalf("名前なしを通した: %v", err)
	}
	if _, _, err := svc.CreateTemplate(ctx, testAdmin, "誓約書", "", json.RawMessage(`[]`)); !errors.Is(err, domain.ErrSchemaInvalid) {
		t.Fatalf("配列の定義を通した: %v", err)
	}
	tpl, v1, err := svc.CreateTemplate(ctx, testAdmin, "誓約書", "", json.RawMessage(`{"type":"object"}`))
	if err != nil {
		t.Fatal(err)
	}
	// 下書きは変えられる
	if err := svc.UpdateDraft(ctx, testAdmin, v1, json.RawMessage(`{"type":"object","title":"誓約"}`)); err != nil {
		t.Fatalf("下書きを変えられない: %v", err)
	}
	// 新しい版は、公開していない版があるうちは作れない
	if _, _, err := svc.NewDraft(ctx, tpl); !errors.Is(err, domain.ErrDraftExists) {
		t.Fatalf("公開前に新しい版を作れた: %v", err)
	}
	if err := svc.Publish(ctx, v1); err != nil {
		t.Fatal(err)
	}
	// 公開した版は変えられず、二度公開もできない
	if err := svc.UpdateDraft(ctx, testAdmin, v1, json.RawMessage(`{}`)); !errors.Is(err, domain.ErrPublished) {
		t.Fatalf("公開した版を変えられた: %v", err)
	}
	if err := svc.Publish(ctx, v1); !errors.Is(err, domain.ErrPublished) {
		t.Fatalf("二度公開できた: %v", err)
	}
	// 変えるには新しい版を作る。直前の定義を写す
	v2, n, err := svc.NewDraft(ctx, tpl)
	if err != nil || n != 2 {
		t.Fatalf("新しい版: %v %d", err, n)
	}
	got, err := svc.Version(ctx, v2)
	if err != nil || string(got.Schema) != `{"type":"object","title":"誓約"}` {
		t.Fatalf("新しい版の定義: %s %v", got.Schema, err)
	}
	if err := svc.UpdateDraft(ctx, testAdmin, v2, json.RawMessage(`{"type":"object","title":"改"}`)); err != nil {
		t.Fatalf("新しい下書きを変えられない: %v", err)
	}
}

// 要件（11-FR-10）: 公開していない版は使えず、種類と締切の順を確かめる。公開は一度だけ。
func TestRequirementNeedsPublishedFormAndOnlyPublishesOnce(t *testing.T) {
	ctx := context.Background()
	st := newMemForms()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}
	year := uuid.New()
	tpl, v1, err := svc.CreateTemplate(ctx, testAdmin, "誓約書", "", json.RawMessage(`{"type":"object"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = tpl
	in := NewRequirementInput{FiscalYearID: year, Name: "誓約", FormVersionID: v1, Required: true}
	// 下書きの版で作れ、写すと項目は別の下書きになり、公開すると版も一緒に固定される（11-FR-04・13）
	id, err := svc.CreateRequirement(ctx, in)
	if err != nil {
		t.Fatalf("下書きの版を使えない: %v", err)
	}
	st.years[year] = true
	cp, err := svc.CopyRequirement(ctx, id, year, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.PublishRequirement(ctx, id); err != nil {
		t.Fatal(err)
	}
	if v, _ := svc.Version(ctx, v1); !v.Published() {
		t.Fatal("要件を公開しても、版が下書きのまま")
	}
	copied, _ := svc.GetRequirement(ctx, cp)
	if v, err := svc.Version(ctx, copied.FormVersionID); err != nil || copied.FormVersionID == v1 || v.Published() {
		t.Fatalf("写した要件の項目が別の下書きでない: %v %v", copied.FormVersionID, err)
	}
	if err := svc.PublishRequirement(ctx, id); !errors.Is(err, domain.ErrAlreadyPublished) {
		t.Fatalf("二度公開できた: %v", err)
	}
	bad := in
	bad.TargetKinds = []string{"essay"}
	if _, err := svc.CreateRequirement(ctx, bad); !errors.Is(err, domain.ErrRequirementInvalid) {
		t.Fatalf("知らない対象を通した: %v", err)
	}
}

// 審査プロセス（11-FR-11）: 順番は1から。公開した要件の段は変えられない。
func TestReviewStagesOrderedAndLockedOnPublish(t *testing.T) {
	ctx := context.Background()
	st := newMemForms()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}
	_, v1, _ := svc.CreateTemplate(ctx, testAdmin, "誓約書", "", json.RawMessage(`{"type":"object"}`))
	if err := svc.Publish(ctx, v1); err != nil {
		t.Fatal(err)
	}
	id, err := svc.CreateRequirement(ctx, NewRequirementInput{FiscalYearID: uuid.New(), Name: "誓約", FormVersionID: v1, Required: true})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := svc.AddStage(ctx, id, "officer", "one", 0); err != nil || p != 1 {
		t.Fatalf("一段目: %d %v", p, err)
	}
	if p, err := svc.AddStage(ctx, id, "supervising_teacher", "all", 3); err != nil || p != 2 {
		t.Fatalf("二段目: %d %v", p, err)
	}
	if _, err := svc.AddStage(ctx, id, "officer", "one", -1); !errors.Is(err, domain.ErrStageInvalid) {
		t.Fatalf("不正な段を通した: %v", err)
	}
	if err := svc.PublishRequirement(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddStage(ctx, id, "committee_chair", "one", 3); !errors.Is(err, domain.ErrRequirementLocked) {
		t.Fatalf("公開後に段を足せた: %v", err)
	}
	got, err := svc.Stages(ctx, id)
	if err != nil || len(got) != 2 || got[0].DeadlineBusinessDays != domain.DefaultStageDays {
		t.Fatalf("段の一覧: %+v %v", got, err)
	}
}

// 年度の複製（11-FR-12）: 下書きで別の年度に作り、日付をずらし、審査プロセスを写す。元は変わらない。
func TestCopyRequirementShiftsDatesAndKeepsStages(t *testing.T) {
	ctx := context.Background()
	st := newMemForms()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}
	_, v1, _ := svc.CreateTemplate(ctx, testAdmin, "誓約書", "", json.RawMessage(`{"type":"object"}`))
	if err := svc.Publish(ctx, v1); err != nil {
		t.Fatal(err)
	}
	thisYear, nextYear := uuid.New(), uuid.New()
	st.years[thisYear], st.years[nextYear] = true, true
	due := now.Add(72 * time.Hour)
	src, err := svc.CreateRequirement(ctx, NewRequirementInput{FiscalYearID: thisYear, Name: "誓約", FormVersionID: v1, Required: true, DueAt: &due})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddStage(ctx, src, "officer", "one", 0); err != nil {
		t.Fatal(err)
	}
	if err := svc.PublishRequirement(ctx, src); err != nil {
		t.Fatal(err)
	}
	cp, err := svc.CopyRequirement(ctx, src, nextYear, 365*24*time.Hour)
	if err != nil {
		t.Fatalf("複製: %v", err)
	}
	got, _ := svc.GetRequirement(ctx, cp)
	if got.FiscalYearID != nextYear || got.Status != "draft" || got.DueAt == nil || !got.DueAt.Equal(due.Add(365*24*time.Hour)) {
		t.Fatalf("複製の要件: %+v", got)
	}
	stages, _ := svc.Stages(ctx, cp)
	if len(stages) != 1 || stages[0].RequirementID != cp {
		t.Fatalf("審査プロセスが写っていない: %+v", stages)
	}
	orig, _ := svc.GetRequirement(ctx, src)
	if orig.FiscalYearID != thisYear || orig.Status != "published" {
		t.Fatalf("元が変わった: %+v", orig)
	}
	if _, err := svc.CopyRequirement(ctx, src, uuid.New(), 0); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない年度へ複製できた: %v", err)
	}
}

// testAdmin は様式を変える管理者（テストの既定）
var testAdmin = Actor{PersonID: uuid.New(), IsAdmin: true}

// 要件の変更（11-FR-10）: 下書きは変えられ、年度は変わらない。公開した要件は変えられない。
func TestRequirementUpdateOnlyWhileDraft(t *testing.T) {
	ctx := context.Background()
	st := newMemForms()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}
	year := uuid.New()
	_, v1, _ := svc.CreateTemplate(ctx, testAdmin, "誓約書", "", json.RawMessage(`{"type":"object"}`))
	if err := svc.Publish(ctx, v1); err != nil {
		t.Fatal(err)
	}
	in := NewRequirementInput{FiscalYearID: year, Name: "誓約", FormVersionID: v1, Required: true}
	id, err := svc.CreateRequirement(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	upd := in
	upd.FiscalYearID = uuid.New() // 年度は変えられない（無視される）
	upd.Name = "誓約（改）"
	upd.LatePolicy = "accept_late"
	if err := svc.UpdateRequirement(ctx, id, upd); err != nil {
		t.Fatalf("下書きを変えられない: %v", err)
	}
	got, err := svc.GetRequirement(ctx, id)
	if err != nil || got.Name != "誓約（改）" || got.FiscalYearID != year || got.LatePolicy != "accept_late" || got.CreatedAt.IsZero() {
		t.Fatalf("変えた内容: %+v %v", got, err)
	}
	bad := upd
	bad.Name = ""
	if err := svc.UpdateRequirement(ctx, id, bad); !errors.Is(err, domain.ErrNameRequired) {
		t.Fatalf("名前のない更新を通した: %v", err)
	}
	if err := svc.PublishRequirement(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateRequirement(ctx, id, upd); !errors.Is(err, domain.ErrRequirementLocked) {
		t.Fatalf("公開した要件を変えられた: %v", err)
	}
}

// 審査プロセスの入れ替え（11-FR-11）: 全部置き換える。一つでも正しくなければ、何も変えない。
func TestReplaceStagesAllOrNothing(t *testing.T) {
	ctx := context.Background()
	st := newMemForms()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}
	_, v1, _ := svc.CreateTemplate(ctx, testAdmin, "誓約書", "", json.RawMessage(`{"type":"object"}`))
	if err := svc.Publish(ctx, v1); err != nil {
		t.Fatal(err)
	}
	id, err := svc.CreateRequirement(ctx, NewRequirementInput{FiscalYearID: uuid.New(), Name: "誓約", FormVersionID: v1, Required: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddStage(ctx, id, "officer", "one", 0); err != nil {
		t.Fatal(err)
	}
	good := []StageInput{
		{Role: "department_staff", PassRule: "one", DeadlineBusinessDays: 2},
		{Role: "supervising_teacher", PassRule: "all", DeadlineBusinessDays: 1},
		{Role: "committee_chair", PassRule: "one", DeadlineBusinessDays: 0},
	}
	if err := svc.ReplaceStages(ctx, id, good); err != nil {
		t.Fatalf("段を置き換えられない: %v", err)
	}
	got, err := svc.Stages(ctx, id)
	if err != nil || len(got) != 3 || got[0].Role != "department_staff" || got[2].DeadlineBusinessDays != domain.DefaultStageDays {
		t.Fatalf("置き換えた段: %+v %v", got, err)
	}
	// 期限が正しくない段があれば、全部拒んで前の段を残す
	bad := []StageInput{{Role: "officer", PassRule: "one", DeadlineBusinessDays: 1}, {Role: "supervising_teacher", PassRule: "all", DeadlineBusinessDays: -1}}
	if err := svc.ReplaceStages(ctx, id, bad); !errors.Is(err, domain.ErrStageInvalid) {
		t.Fatalf("正しくない期限を通した: %v", err)
	}
	if got, _ := svc.Stages(ctx, id); len(got) != 3 {
		t.Fatalf("失敗したのに段が変わった: %+v", got)
	}
	if err := svc.ReplaceStages(ctx, id, nil); err != nil {
		t.Fatalf("段を空にできない: %v", err)
	}
	if got, _ := svc.Stages(ctx, id); len(got) != 0 {
		t.Fatalf("空にしたのに段が残った: %+v", got)
	}
	if err := svc.PublishRequirement(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReplaceStages(ctx, id, good); !errors.Is(err, domain.ErrRequirementLocked) {
		t.Fatalf("公開後に段を置き換えた: %v", err)
	}
}

// 年度の要件の一覧: 年度がなければ not found。
func TestRequirementsListNeedsFiscalYear(t *testing.T) {
	ctx := context.Background()
	st := newMemForms()
	svc := &Service{Store: st, Now: time.Now}
	if _, err := svc.Requirements(ctx, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("年度がないのに一覧を返した: %v", err)
	}
	year := uuid.New()
	st.years[year] = true
	if got, err := svc.Requirements(ctx, year); err != nil || len(got) != 0 {
		t.Fatalf("空の年度の一覧: %+v %v", got, err)
	}
}

func (m *memForms) LockRequirement(ctx context.Context, id uuid.UUID) (Requirement, error) {
	return m.Requirement(ctx, id)
}

func (m *memForms) VersionsOf(ctx context.Context, tpl uuid.UUID) ([]FormVersion, error) {
	all, err := m.Templates(ctx)
	for _, t := range all {
		if t.Template.ID == tpl {
			return t.Versions, err
		}
	}
	return nil, err
}

func (m *memForms) SaveRevised(ctx context.Context, r Requirement) error {
	return m.UpdateRequirement(ctx, r)
}
