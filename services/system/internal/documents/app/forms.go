// Package app は書類の様式のユースケース（SPEC-11）。
package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/domain"
	"github.com/fumikun/hr/services/system/internal/documents/printlayout"
)

// FormVersion は様式の一つの版。
type FormVersion struct {
	ID          uuid.UUID
	TemplateID  uuid.UUID
	Number      int
	Schema      json.RawMessage
	UISchema    json.RawMessage // 画面の並び・見出し（11-FR-02）。既定は {}
	PublishedAt *time.Time
}

// Published は、版を公開したかを返す。
func (v FormVersion) Published() bool { return v.PublishedAt != nil }

// Template は様式（名前を持つまとまり。版を持つ）。Kind は型（form・file・custom。11-FR-01）。
type Template struct {
	ID        uuid.UUID
	Name      string
	Kind      string
	CreatedAt time.Time
}

// Store は様式の保存先。
type Store interface {
	// CreateForm は様式と、その最初の版を作る
	CreateForm(ctx context.Context, t Template, v FormVersion) error
	// Version は版を一つ返す。なければ domain.ErrNotFound
	Version(ctx context.Context, id uuid.UUID) (FormVersion, error)
	// SetSchema は下書きの定義を書く
	SetSchema(ctx context.Context, id uuid.UUID, schema json.RawMessage) error
	// SetUISchema は下書きの UI Schema を書く
	SetUISchema(ctx context.Context, id uuid.UUID, ui json.RawMessage) error
	// Publish は版を公開する（公開の時刻を書く）
	Publish(ctx context.Context, id uuid.UUID, at time.Time) error
	// Latest は様式の最新の版（番号が一番大きいもの）。様式がなければ domain.ErrNotFound
	Latest(ctx context.Context, templateID uuid.UUID) (FormVersion, error)
	// InsertVersion は版を一つ足す
	InsertVersion(ctx context.Context, v FormVersion) error
	// Templates は様式の一覧（作った順）。版は番号の順
	Templates(ctx context.Context) ([]TemplateWithVersions, error)
	// CreateRequirement は要件を作る
	CreateRequirement(ctx context.Context, r Requirement) error
	// UpdateRequirement は下書きの要件の属性を書く（状態・作った日・年度は変えない）
	UpdateRequirement(ctx context.Context, r Requirement) error
	// Requirements は年度の要件を作った順に返す
	Requirements(ctx context.Context, fiscalYearID uuid.UUID) ([]Requirement, error)
	// Requirement は要件を一つ返す。なければ domain.ErrNotFound
	Requirement(ctx context.Context, id uuid.UUID) (Requirement, error)
	// LockRequirement は要件を行ロックして返す（公開後の編集を直列にする）。なければ domain.ErrNotFound
	LockRequirement(ctx context.Context, id uuid.UUID) (Requirement, error)
	// VersionsOf は様式の版の全部を、番号の順に返す
	VersionsOf(ctx context.Context, templateID uuid.UUID) ([]FormVersion, error)
	// SaveRevised は公開した要件の属性と様式の版を書く（公開後の編集。11-FR-82）
	SaveRevised(ctx context.Context, r Requirement) error
	// PublishRequirement は要件を公開済みにする
	PublishRequirement(ctx context.Context, id uuid.UUID) error
	// AddStage は審査プロセスを一つ足す
	AddStage(ctx context.Context, st Stage) error
	// DeleteStages は要件の審査プロセスを全部消す
	DeleteStages(ctx context.Context, requirementID uuid.UUID) error
	// Stages は要件の審査プロセスを順番に返す
	Stages(ctx context.Context, requirementID uuid.UUID) ([]Stage, error)
	// FiscalYearExists は年度があるかを返す
	FiscalYearExists(ctx context.Context, id uuid.UUID) (bool, error)
	// InTx は fn を一つのトランザクションで行う
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// TemplateWithVersions は様式と、その版の一覧（番号の順）。
type TemplateWithVersions struct {
	Template Template
	Versions []FormVersion
}

// Actor は様式を作る・変える人（認可の判定に使う）。
type Actor struct {
	PersonID uuid.UUID
	IsAdmin  bool
}

// Files は雛形のファイルの持ち主と検査の状態を返す（files の port。glue が実装する）。
type Files interface {
	// TemplateFile は、ファイルの持ち主と検査の状態を返す。ファイルがなければ found は偽
	TemplateFile(ctx context.Context, id uuid.UUID) (owner uuid.UUID, status string, found bool, err error)
}

// templateClean は、雛形のファイルが検査を通った状態（files の StatusClean）
const templateClean = "clean"

// Templates は様式の一覧を返す（管理者の画面。型は版の定義から決まる）。
func (s *Service) Templates(ctx context.Context) ([]TemplateWithVersions, error) {
	return s.Store.Templates(ctx)
}

// Service は様式のユースケース。
type Service struct {
	Store Store
	// Files は雛形のファイルを確かめる口（11-FR-06）。nil なら雛形のファイルは付けられない
	Files Files
	Now   func() time.Time
}

// CreateTemplate は様式と、その最初の下書きの版を作る。kind は空なら form（11-FR-01）。
func (s *Service) CreateTemplate(ctx context.Context, by Actor, name, kind string, schema json.RawMessage) (uuid.UUID, uuid.UUID, error) {
	if name == "" {
		return uuid.Nil, uuid.Nil, domain.ErrNameRequired
	}
	kind, err := domain.CheckFormKind(kind)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if err := domain.CheckSchema(schema); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if err := domain.CheckPrefill(schema); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if err := s.checkTemplates(ctx, by, schema); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	t := Template{ID: uuid.New(), Name: name, Kind: kind, CreatedAt: s.Now()}
	v := FormVersion{ID: uuid.New(), TemplateID: t.ID, Number: 1, Schema: schema, UISchema: json.RawMessage("{}")}
	if err := s.Store.CreateForm(ctx, t, v); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return t.ID, v.ID, nil
}

// Version は版を返す。
func (s *Service) Version(ctx context.Context, id uuid.UUID) (FormVersion, error) {
	return s.Store.Version(ctx, id)
}

// UpdateDraft は下書きの定義を変える。公開した版は変えられない（11-FR-04）。
// 雛形のファイル（templateFileId）は、検査を通ったもので、自分のもの（管理者は誰のものでも）だけ付けられる（11-FR-06）。
func (s *Service) UpdateDraft(ctx context.Context, by Actor, id uuid.UUID, schema json.RawMessage) error {
	v, err := s.Store.Version(ctx, id)
	if err != nil {
		return err
	}
	if err := domain.CheckEditable(v.Published()); err != nil {
		return err
	}
	if err := domain.CheckSchema(schema); err != nil {
		return err
	}
	if err := domain.CheckPrefill(schema); err != nil {
		return err
	}
	if err := s.checkTemplates(ctx, by, schema); err != nil {
		return err
	}
	return s.Store.SetSchema(ctx, id, schema)
}

// checkTemplates は、定義の雛形のファイル（templateFileId）を確かめる。
// ファイルがある、検査を通っている、持ち主が人（管理者は誰でも）の、すべてを満たすこと（11-FR-06）。
func (s *Service) checkTemplates(ctx context.Context, by Actor, schema json.RawMessage) error {
	refs, err := domain.TemplateFileRefs(schema)
	if err != nil {
		return err
	}
	for _, raw := range refs {
		id, err := uuid.Parse(raw)
		if err != nil || s.Files == nil {
			return domain.ErrTemplateFile
		}
		owner, status, found, err := s.Files.TemplateFile(ctx, id)
		if err != nil {
			return err
		}
		if !found || status != templateClean || (owner != by.PersonID && !by.IsAdmin) {
			return domain.ErrTemplateFile
		}
	}
	return nil
}

// TemplateReferenced は、版の定義に雛形のファイルとして書かれているかを返す（11-FR-06）。
// 参加の読む権限は、ここで確かめたあとに使う。書かれていなければ偽（ほかのファイルを配らないため）。
func (s *Service) TemplateReferenced(ctx context.Context, versionID, fileID uuid.UUID) (bool, error) {
	v, err := s.Store.Version(ctx, versionID)
	if err != nil {
		return false, err
	}
	refs, err := domain.TemplateFileRefs(v.Schema)
	if err != nil {
		return false, err
	}
	for _, raw := range refs {
		if id, err := uuid.Parse(raw); err == nil && id == fileID {
			return true, nil
		}
	}
	return false, nil
}

// UpdateUISchema は下書きの UI Schema を変える。公開した版は変えられない（11-FR-02・04）。
func (s *Service) UpdateUISchema(ctx context.Context, id uuid.UUID, ui json.RawMessage) error {
	v, err := s.Store.Version(ctx, id)
	if err != nil {
		return err
	}
	if err := domain.CheckEditable(v.Published()); err != nil {
		return err
	}
	if err := domain.CheckUISchema(ui); err != nil {
		return err
	}
	if _, err := printlayout.FromUISchema(ui); err != nil {
		return err
	}
	return s.Store.SetUISchema(ctx, id, ui)
}

// Publish は版を公開する。公開した版は、以後変えられない（11-FR-04）。
func (s *Service) Publish(ctx context.Context, id uuid.UUID) error {
	v, err := s.Store.Version(ctx, id)
	if err != nil {
		return err
	}
	if v.Published() {
		return domain.ErrPublished
	}
	return s.Store.Publish(ctx, id, s.Now())
}

// NewDraft は様式に新しい下書きの版を作る。直前の版（公開済みのもの）の定義を写す。
// 公開していない版がまだあれば作らない（先に公開する）。
func (s *Service) NewDraft(ctx context.Context, templateID uuid.UUID) (uuid.UUID, int, error) {
	latest, err := s.Store.Latest(ctx, templateID)
	if err != nil {
		return uuid.Nil, 0, err
	}
	if !latest.Published() {
		return uuid.Nil, 0, domain.ErrDraftExists
	}
	v := FormVersion{ID: uuid.New(), TemplateID: templateID, Number: latest.Number + 1, Schema: latest.Schema, UISchema: latest.UISchema}
	if err := s.Store.InsertVersion(ctx, v); err != nil {
		return uuid.Nil, 0, err
	}
	return v.ID, v.Number, nil
}

// Requirement は要件（何を・いつまでに・誰が出すか）。様式の版は、公開すると変えられなくなる（11-FR-04・10）。
type Requirement struct {
	ID            uuid.UUID
	FiscalYearID  uuid.UUID
	Name          string
	FormVersionID uuid.UUID
	TargetKinds   []string // 対象の参加の種類。空なら問わない
	// TargetConditions は対象の条件（追加項目の答えで絞る。11-FR-10）。種類がちょうど1つのときだけ
	TargetConditions []domain.TargetCondition
	Required         bool
	OpensAt          *time.Time
	DueAt            *time.Time
	Status           string // draft か published
	CreatedAt        time.Time
	// SubmitterRoles は提出できる役割（11-FR-10）。空なら既定（代表者）
	SubmitterRoles []string
	// LatePolicy は締切後の扱い（reject か accept_late）
	LatePolicy string
	// ResubmitFromReturnedStage は再提出を差し戻した段から始めるか（11-FR-24）
	ResubmitFromReturnedStage bool
	// RespondentScope は回答の単位（participation か member。11-FR-72）
	RespondentScope string
	// RespondentRoles は構成員ごとのときの対象の役割（空なら構成員全員。11-FR-72）
	RespondentRoles []string
	// ConfirmRoles は提出前に確認する役割（空なら確認なし。11-FR-81）
	ConfirmRoles []string
	// ConfirmPledges は確認する役割ごとの宣誓（11-FR-85）。宣誓のない役割は入れない
	ConfirmPledges []domain.ConfirmPledge
	// FormName と FormNumber は様式の名前と版の番号（読むときだけ入る。一覧の表示用）
	FormName   string
	FormNumber int
}

// NewRequirementInput は要件を作るときの入力。
type NewRequirementInput struct {
	FiscalYearID  uuid.UUID
	Name          string
	FormVersionID uuid.UUID
	TargetKinds   []string
	// TargetConditions は対象の条件（11-FR-10）。種類がちょうど1つのときだけ
	TargetConditions []domain.TargetCondition
	Required         bool
	OpensAt          *time.Time
	DueAt            *time.Time
	// 以下は空や零値のとき既定にする
	SubmitterRoles            []string
	LatePolicy                string
	ResubmitFromReturnedStage bool
	RespondentScope           string
	RespondentRoles           []string
	ConfirmRoles              []string
	ConfirmPledges            []domain.ConfirmPledge
}

// requirementFrom は入力から要件を組み立て、確かめる（作るときと変えるときで同じ）。様式の版は下書きでもよい。
func (s *Service) requirementFrom(ctx context.Context, id, fiscalYearID uuid.UUID, in NewRequirementInput) (Requirement, error) {
	if in.Name == "" {
		return Requirement{}, domain.ErrNameRequired
	}
	if err := domain.CheckRequirement(in.OpensAt, in.DueAt); err != nil {
		return Requirement{}, err
	}
	// 下書きの版も使える。要件の公開と同時に版も公開する（11-FR-04・13）
	if _, err := s.Store.Version(ctx, in.FormVersionID); err != nil {
		return Requirement{}, err
	}
	roles, err := domain.CheckSubmitterRoles(in.SubmitterRoles)
	if err != nil {
		return Requirement{}, err
	}
	late, err := domain.CheckLatePolicy(in.LatePolicy)
	if err != nil {
		return Requirement{}, err
	}
	scope, err := domain.CheckRespondentScope(in.RespondentScope)
	if err != nil {
		return Requirement{}, err
	}
	respRoles, err := domain.CheckRespondentRoles(in.RespondentRoles, scope)
	if err != nil {
		return Requirement{}, err
	}
	confirmRoles, err := domain.CheckConfirmRoles(in.ConfirmRoles, scope)
	if err != nil {
		return Requirement{}, err
	}
	pledges, err := domain.CheckConfirmPledges(in.ConfirmPledges, confirmRoles)
	if err != nil {
		return Requirement{}, err
	}
	kinds, err := domain.CheckTargetKinds(in.TargetKinds)
	if err != nil {
		return Requirement{}, err
	}
	conds, err := domain.CheckTargetConditions(in.TargetConditions, kinds)
	if err != nil {
		return Requirement{}, err
	}
	return Requirement{ID: id, FiscalYearID: fiscalYearID, Name: in.Name, FormVersionID: in.FormVersionID,
		TargetKinds: kinds, TargetConditions: conds, Required: in.Required, OpensAt: in.OpensAt, DueAt: in.DueAt, Status: "draft",
		SubmitterRoles: roles, LatePolicy: late, ResubmitFromReturnedStage: in.ResubmitFromReturnedStage, RespondentScope: scope,
		RespondentRoles: respRoles, ConfirmRoles: confirmRoles, ConfirmPledges: pledges}, nil
}

// CreateRequirement は要件を下書きで作る。様式の版は下書きでもよい（公開のときに固定する）。
func (s *Service) CreateRequirement(ctx context.Context, in NewRequirementInput) (uuid.UUID, error) {
	r, err := s.requirementFrom(ctx, uuid.New(), in.FiscalYearID, in)
	if err != nil {
		return uuid.Nil, err
	}
	r.CreatedAt = s.Now()
	if err := s.Store.CreateRequirement(ctx, r); err != nil {
		return uuid.Nil, err
	}
	return r.ID, nil
}

// UpdateRequirement は下書きの要件の属性を変える。公開した要件は変えられない（409）。年度は変えない。
func (s *Service) UpdateRequirement(ctx context.Context, id uuid.UUID, in NewRequirementInput) error {
	cur, err := s.Store.Requirement(ctx, id)
	if err != nil {
		return err
	}
	if cur.Status == "published" {
		return domain.ErrRequirementLocked
	}
	r, err := s.requirementFrom(ctx, id, cur.FiscalYearID, in)
	if err != nil {
		return err
	}
	r.CreatedAt = cur.CreatedAt
	return s.Store.UpdateRequirement(ctx, r)
}

// Requirements は年度の要件の一覧を返す。年度がなければ ErrNotFound。
func (s *Service) Requirements(ctx context.Context, fiscalYearID uuid.UUID) ([]Requirement, error) {
	ok, err := s.Store.FiscalYearExists(ctx, fiscalYearID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.ErrNotFound
	}
	return s.Store.Requirements(ctx, fiscalYearID)
}

// PublishRequirement は要件を公開する。項目（様式の版）が下書きなら、一緒に公開して固定する（11-FR-04・13）。
func (s *Service) PublishRequirement(ctx context.Context, id uuid.UUID) error {
	r, err := s.Store.Requirement(ctx, id)
	if err != nil {
		return err
	}
	if r.Status == "published" {
		return domain.ErrAlreadyPublished
	}
	v, err := s.Store.Version(ctx, r.FormVersionID)
	if err != nil {
		return err
	}
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		if !v.Published() {
			if err := s.Store.Publish(ctx, v.ID, s.Now()); err != nil {
				return err
			}
		}
		return s.Store.PublishRequirement(ctx, id)
	})
}

// GetRequirement は要件を返す。
func (s *Service) GetRequirement(ctx context.Context, id uuid.UUID) (Requirement, error) {
	return s.Store.Requirement(ctx, id)
}

// Stage は審査プロセス（11-FR-11）。
type Stage struct {
	RequirementID        uuid.UUID
	Position             int
	Role                 string
	PassRule             string
	DeadlineBusinessDays int
}

// AddStage は要件の審査プロセスを末尾に足す。公開した要件は変えられない。順番は1から。
func (s *Service) AddStage(ctx context.Context, requirementID uuid.UUID, role, passRule string, days int) (int, error) {
	r, err := s.Store.Requirement(ctx, requirementID)
	if err != nil {
		return 0, err
	}
	if r.Status == "published" {
		return 0, domain.ErrRequirementLocked
	}
	d, err := domain.CheckStage(role, passRule, days)
	if err != nil {
		return 0, err
	}
	stages, err := s.Store.Stages(ctx, requirementID)
	if err != nil {
		return 0, err
	}
	st := Stage{RequirementID: requirementID, Position: len(stages) + 1, Role: role, PassRule: passRule, DeadlineBusinessDays: d}
	if err := s.Store.AddStage(ctx, st); err != nil {
		return 0, err
	}
	return st.Position, nil
}

// StageInput は審査プロセスの入力（順番は並んだ順）。
type StageInput struct {
	Role                 string
	PassRule             string
	DeadlineBusinessDays int
}

// ReplaceStages は要件の審査プロセスを全部置き換える（11-FR-11）。公開した要件は変えられない。
// 段の決まりは domain.CheckStage。どれか一つでも正しくなければ、何も変えない。
func (s *Service) ReplaceStages(ctx context.Context, requirementID uuid.UUID, in []StageInput) error {
	r, err := s.Store.Requirement(ctx, requirementID)
	if err != nil {
		return err
	}
	if r.Status == "published" {
		return domain.ErrRequirementLocked
	}
	stages := make([]Stage, 0, len(in))
	for i, x := range in {
		d, err := domain.CheckStage(x.Role, x.PassRule, x.DeadlineBusinessDays)
		if err != nil {
			return err
		}
		stages = append(stages, Stage{RequirementID: requirementID, Position: i + 1, Role: x.Role, PassRule: x.PassRule, DeadlineBusinessDays: d})
	}
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.DeleteStages(ctx, requirementID); err != nil {
			return err
		}
		for _, st := range stages {
			if err := s.Store.AddStage(ctx, st); err != nil {
				return err
			}
		}
		return nil
	})
}

// Stages は要件の審査プロセスを順番に返す。
func (s *Service) Stages(ctx context.Context, requirementID uuid.UUID) ([]Stage, error) {
	if _, err := s.Store.Requirement(ctx, requirementID); err != nil {
		return nil, err
	}
	return s.Store.Stages(ctx, requirementID)
}

// CopyRequirement は要件を別の年度へ複製する（11-FR-12）。下書きで作り、審査プロセスも写す。
// 日付は shift だけずらす（年度の開始日を持たないため、ずらす量は呼ぶ側が決める）。様式は同じ公開した版を使う。
func (s *Service) CopyRequirement(ctx context.Context, srcID, toYear uuid.UUID, shift time.Duration) (uuid.UUID, error) {
	src, err := s.Store.Requirement(ctx, srcID)
	if err != nil {
		return uuid.Nil, err
	}
	ok, err := s.Store.FiscalYearExists(ctx, toYear)
	if err != nil {
		return uuid.Nil, err
	}
	if !ok {
		return uuid.Nil, domain.ErrNotFound
	}
	stages, err := s.Store.Stages(ctx, srcID)
	if err != nil {
		return uuid.Nil, err
	}
	shifted := func(t *time.Time) *time.Time {
		if t == nil {
			return nil
		}
		x := t.Add(shift)
		return &x
	}
	r := src
	r.ID, r.FiscalYearID, r.Status, r.CreatedAt = uuid.New(), toYear, "draft", s.Now()
	r.OpensAt, r.DueAt = shifted(src.OpensAt), shifted(src.DueAt)
	if err := domain.CheckRequirement(r.OpensAt, r.DueAt); err != nil {
		return uuid.Nil, err
	}
	form, err := s.Store.Version(ctx, src.FormVersionID)
	if err != nil {
		return uuid.Nil, err
	}
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if !form.Published() {
			// 下書きの項目は写す（同じ版を指すと、片方の編集がもう片方にも効いてしまう）
			if r.FormVersionID, err = s.cloneForm(ctx, form, src.Name); err != nil {
				return err
			}
		}
		if err := s.Store.CreateRequirement(ctx, r); err != nil {
			return err
		}
		for _, st := range stages {
			st.RequirementID = r.ID
			if err := s.Store.AddStage(ctx, st); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return r.ID, nil
}

// cloneForm は版の定義を、新しい様式の下書きとして写す。型は元の様式と同じ。
func (s *Service) cloneForm(ctx context.Context, src FormVersion, name string) (uuid.UUID, error) {
	all, err := s.Store.Templates(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	kind := "form"
	for _, t := range all {
		if t.Template.ID == src.TemplateID {
			kind = t.Template.Kind
		}
	}
	t := Template{ID: uuid.New(), Name: name, Kind: kind, CreatedAt: s.Now()}
	v := FormVersion{ID: uuid.New(), TemplateID: t.ID, Number: 1, Schema: src.Schema, UISchema: src.UISchema}
	return v.ID, s.Store.CreateForm(ctx, t, v)
}
