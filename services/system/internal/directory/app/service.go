// Package app は人・団体・参加の台帳（SPEC-10）のユースケース。
package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// Organization は団体（年度をまたいで続く）。
type Organization struct {
	ID   uuid.UUID
	Name string
	Kind string
}

// Participation は参加（団体 × 年度 × 種類）。状態は domain.Participation の Transition でだけ変える。
type Participation struct {
	domain.Participation
	ID             uuid.UUID
	OrganizationID uuid.UUID
	FiscalYearID   uuid.UUID
	Kind           domain.Kind
	Name           string
	// Location は場所（10-FR-21）。空は未設定
	Location string
	// OwnerDepartmentID は所管部門（10-FR-21）。nil は未設定
	OwnerDepartmentID *uuid.UUID
	// CustomerCode は模擬店の顧客コード（10-FR-21・13-FR-30）。種類が shop のときだけ使う
	CustomerCode string
	// Extra は種類ごとの追加項目（JSON のオブジェクト。年度の定義で検証する）
	Extra json.RawMessage
	// Version は版。更新のたびに増え、If-Match と比べる（楽観的な排他）
	Version   int
	UpdatedAt time.Time
}

// Membership は所属（人 × 参加 × 役割）。
type Membership struct {
	ID              uuid.UUID
	ParticipationID uuid.UUID
	PersonID        uuid.UUID
	Role            domain.Role
	// Withdrawn は退会した人（所属の記録は残る）。代表者の人数には数えない
	Withdrawn bool
}

// PersonHit は人の検索の結果（学籍番号は含まない。10-FR-12 は学籍番号をスタッフだけに出す）。
type PersonHit struct {
	ID          uuid.UUID
	DisplayName string
	Email       string
	Affiliation string
	// StudentNo は学籍番号。管理者にだけ返す（10-FR-12）。学生でなければ空
	StudentNo string
}

// RosterRow は名簿の一行（人 × 参加 × 役割）。学籍番号は含まない（10-FR-12）。
type RosterRow struct {
	ParticipationID   uuid.UUID
	ParticipationName string
	Kind              domain.Kind
	PersonID          uuid.UUID
	DisplayName       string
	Email             string
	Role              domain.Role
}

// PriorRecord は前年の参加の記録（停止・不採択と、その理由）。10-FR-24
type PriorRecord struct {
	FiscalYearNumber int
	Kind             domain.Kind
	Name             string
	Status           domain.Status
	Reason           string
}

// Store は永続化（adapter/out/pg が実装）。見つからないときは domain.ErrNotFound を返す。
type Store interface {
	CreateOrganization(ctx context.Context, o Organization) error
	CreateParticipation(ctx context.Context, p Participation) error
	Participation(ctx context.Context, id uuid.UUID) (*Participation, error)
	// SaveStatus は状態と理由を書く（楽観的な比較は行わない。呼び出し側で Transition 済み）
	SaveStatus(ctx context.Context, p *Participation, now time.Time) error
	// SaveParticipationAttrs は参加の項目を書き、版を一つ進める。版が expectedVersion と違えば domain.ErrConflict
	SaveParticipationAttrs(ctx context.Context, p *Participation, expectedVersion int, now time.Time) error
	// ExtraSchema は年度・種類の追加項目の定義（項目と画面）。なければ domain.ErrNotFound
	ExtraSchema(ctx context.Context, yearID uuid.UUID, kind domain.Kind) (ExtraDefinition, error)
	// SaveExtraSchema は年度・種類の追加項目の定義を書く（上書き）
	SaveExtraSchema(ctx context.Context, yearID uuid.UUID, kind domain.Kind, def ExtraDefinition, now time.Time) error
	AddMembership(ctx context.Context, m Membership) error
	// Memberships は参加の所属の一覧
	Memberships(ctx context.Context, participationID uuid.UUID) ([]Membership, error)
	// PersonMemberships は人の、その年度の所属（参加の種類と団体を含む）
	PersonMemberships(ctx context.Context, personID, fiscalYearID uuid.UUID) ([]PersonMembership, error)
	// SavePersonTerm は人の年度ごとの学年などを書く（上書き）
	SavePersonTerm(ctx context.Context, personID, yearID uuid.UUID, t domain.Term, now time.Time) error
	// PersonTerm は人の年度ごとの学年などを読む。なければ domain.ErrNotFound
	PersonTerm(ctx context.Context, personID, yearID uuid.UUID) (domain.Term, error)
	// HeadcountRules は年度・種類の人数の規則（なければ空）。10-FR-47
	HeadcountRules(ctx context.Context, yearID uuid.UUID, kind domain.Kind) ([]domain.HeadcountRule, error)
	// SaveHeadcountRules は年度・種類の人数の規則を置き換える（空なら既定に戻る）
	SaveHeadcountRules(ctx context.Context, yearID uuid.UUID, kind domain.Kind, rules []domain.HeadcountRule) error
	// ParticipationExists は、団体・年度・種類の参加がすでにあるか（10-FR-21 の一意性）
	ParticipationExists(ctx context.Context, orgID, yearID uuid.UUID, kind domain.Kind) (bool, error)
	// SearchPeople は名前・かな・メール・学籍番号に q を含む人を返す（10-FR-12）
	SearchPeople(ctx context.Context, q string, limit int) ([]PersonHit, error)
	// SearchActiveUsers は、使っている人を名字の先頭か、氏名・メールの全部の一致で探す（10-FR-72）
	SearchActiveUsers(ctx context.Context, participationID uuid.UUID, q string, limit int) ([]MemberHit, error)
	// GrantRuleException は参加の、ルールの例外を書く（上書き）。10-FR-49
	GrantRuleException(ctx context.Context, participationID uuid.UUID, rule, reason string, by uuid.UUID, now time.Time) error
	// RuleExceptions は参加の例外になっているルールの名前
	RuleExceptions(ctx context.Context, participationID uuid.UUID) ([]string, error)
	// DeleteMembership は参加の所属を外す。ID が参加のものでなければ domain.ErrNotFound
	DeleteMembership(ctx context.Context, participationID, membershipID uuid.UUID) error
	// UpdateMembershipRole は所属の役割を変える（10-FR-51）。
	UpdateMembershipRole(ctx context.Context, participationID, membershipID uuid.UUID, role domain.Role) error
	// Roster は団体の年度の構成員（参加をまたぐ）。10-FR-70
	Roster(ctx context.Context, orgID, yearID uuid.UUID) ([]RosterRow, error)
	// MyParticipations は人が所属か担当教員の参加の一覧（1参加1行。所属は参加ごとに畳む）。10-FR-01
	MyParticipations(ctx context.Context, personID uuid.UUID) ([]MyParticipation, error)
	// ParticipationMembers は参加の構成員（氏名・メール・役割）。権限は呼ぶ側（認可の方針 membership:read）で確かめる
	ParticipationMembers(ctx context.Context, participationID uuid.UUID) ([]ParticipationMember, error)
	// AdvisorPeople は参加の担当教員の名前とメール（名前の順）。権限は呼ぶ側（membership:read）で確かめる
	AdvisorPeople(ctx context.Context, participationID uuid.UUID) ([]AdvisorPerson, error)
	// IsStudent は、人の所属が学生か（学年を登録できる人。10-FR-80）
	IsStudent(ctx context.Context, personID uuid.UUID) (bool, error)
	// IsMicrosoftStudent は、人が学校の Microsoft アカウントでログインできる学生かを返す（10-FR-73）
	IsMicrosoftStudent(ctx context.Context, personID uuid.UUID) (bool, error)
	// CanViewRoster は、人が団体の年度の名簿を見られるか（代表者。10-FR-76）
	CanViewRoster(ctx context.Context, personID, orgID, yearID uuid.UUID) (bool, error)
	// PriorRecords は同じ団体の前年の参加のうち、停止・不採択のもの（10-FR-24）
	PriorRecords(ctx context.Context, orgID, yearID uuid.UUID) ([]PriorRecord, error)
	// LockRepresentatives は、参加の代表者の増減を直列にする（トランザクションの終わりまで）。
	// 代表者が二人いて同時に抜けても、必ず一人は残るようにする（10-FR-53）
	LockRepresentatives(ctx context.Context, participationID uuid.UUID) error
	// PersonIDByEmail は、メールアドレス（小文字）で人を探す。なければ domain.ErrNotFound
	PersonIDByEmail(ctx context.Context, email string) (uuid.UUID, error)
	// ParticipationRefsOf は団体の年度の参加の一覧（取込の照合に使う）
	ParticipationRefsOf(ctx context.Context, orgID, yearID uuid.UUID) ([]ParticipationRef, error)
	// CreateImportJob は取込ジョブを待ち行列に入れる（10-FR-61）
	CreateImportJob(ctx context.Context, j ImportJob) error
	// ClaimImportJob は待っている取込を一件、実行中にして取り出す。なければ domain.ErrNotFound
	ClaimImportJob(ctx context.Context) (ImportJob, error)
	// FinishImportJob は取込ジョブを終える（結果を書き、CSV の本文を消す）
	FinishImportJob(ctx context.Context, id uuid.UUID, status string, result []ImportPreviewRow, errMsg string) error
	// ImportJobByID は取込ジョブを一件返す。なければ domain.ErrNotFound
	ImportJobByID(ctx context.Context, id uuid.UUID) (ImportJob, error)
	// MembershipRequests は参加の申請の一覧（申請の古い順）
	MembershipRequests(ctx context.Context, participationID uuid.UUID) ([]MembershipRequest, error)
	// TakeMembershipRequest は、この参加の申請を一つ取り出して消す（1つの文で行う）。
	// 申請がなければ domain.ErrNotFound。同じ申請を二度取ることはできない。
	TakeMembershipRequest(ctx context.Context, participationID, requestID uuid.UUID) (MembershipRequest, error)
	// InTx は fn を一つのトランザクションで行う。fn がエラーを返すと、中の変更はすべて戻る。
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// FiscalYearDeadline は年度の応募の締切（nil は締切なし）。年度がなければ domain.ErrNotFound
	FiscalYearDeadline(ctx context.Context, id uuid.UUID) (*time.Time, error)
	// SetFiscalYearDeadline は年度の応募の締切を書く（nil で締切をなくす）
	SetFiscalYearDeadline(ctx context.Context, id uuid.UUID, deadline *time.Time) error
	// Organizations は団体の一覧（名前順）
	Organizations(ctx context.Context) ([]Organization, error)
	// YearParticipations は年度の参加の一覧（種類・名前順）
	YearParticipations(ctx context.Context, yearID uuid.UUID) ([]ParticipationListItem, error)
	// OrganizationExists と FiscalYearExists は、参照先があるか（なければ false）
	OrganizationExists(ctx context.Context, id uuid.UUID) (bool, error)
	FiscalYearExists(ctx context.Context, id uuid.UUID) (bool, error)
	// CurrentFiscalYearID は今の年度の ID。なければ domain.ErrNotFound（10-FR-79）
	CurrentFiscalYearID(ctx context.Context) (uuid.UUID, error)
	// LockPersonParticipations は、人の自分の団体・参加の作成を直列にする（トランザクションの終わりまで。10-FR-79）
	LockPersonParticipations(ctx context.Context, personID uuid.UUID) error
	// LockParticipation は参加の行を鍵で止める（FOR UPDATE）。なければ domain.ErrNotFound（10-FR-79）
	LockParticipation(ctx context.Context, id uuid.UUID) error
	// HasPosShop は参加にレジの店があるか（pos_shop.participation_id。外部キーはない）（10-FR-79）
	HasPosShop(ctx context.Context, participationID uuid.UUID) (bool, error)
	// DeleteParticipation は参加を消す（提出・申請・コードなどは CASCADE）。なければ domain.ErrNotFound（10-FR-79）
	DeleteParticipation(ctx context.Context, id uuid.UUID) error
	// OrganizationHasParticipations は団体に、どの年度でも参加が残っているか（10-FR-79）
	OrganizationHasParticipations(ctx context.Context, orgID uuid.UUID) (bool, error)
	// DeleteOrganization は団体を消す。なければ domain.ErrNotFound（10-FR-79）
	DeleteOrganization(ctx context.Context, id uuid.UUID) error
}

// CreateOrganization は団体を作る（種類は domain の値のいずれか）。
func (s *Service) CreateOrganization(ctx context.Context, name, kind string) (uuid.UUID, error) {
	if name == "" || !domain.ValidOrganizationKind(kind) {
		return uuid.Nil, &domain.RuleViolation{Rule: "invalid-organization"}
	}
	id := uuid.New()
	if err := s.Store.CreateOrganization(ctx, Organization{ID: id, Name: name, Kind: kind}); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// CreateParticipation は参加を応募中として作る（団体と年度の存在を確かめる）。
func (s *Service) CreateParticipation(ctx context.Context, orgID, yearID uuid.UUID, kind domain.Kind, name string) (uuid.UUID, error) {
	return s.createParticipation(ctx, Participation{OrganizationID: orgID, FiscalYearID: yearID, Kind: kind, Name: name})
}

// createParticipation は応募中の参加を作る。項目（場所・所管部門・追加項目）は p のものを使う。
func (s *Service) createParticipation(ctx context.Context, in Participation) (uuid.UUID, error) {
	orgID, yearID, kind, name := in.OrganizationID, in.FiscalYearID, in.Kind, in.Name
	if !domain.ValidKind(string(kind)) || name == "" {
		return uuid.Nil, &domain.RuleViolation{Rule: "invalid-participation"}
	}
	if ok, err := s.Store.OrganizationExists(ctx, orgID); err != nil {
		return uuid.Nil, err
	} else if !ok {
		return uuid.Nil, domain.ErrNotFound
	}
	if ok, err := s.Store.FiscalYearExists(ctx, yearID); err != nil {
		return uuid.Nil, err
	} else if !ok {
		return uuid.Nil, domain.ErrNotFound
	}
	// 応募の締切（10-FR-33）。締切を過ぎた応募は受け付けない（複製も同じ）
	dl, err := s.Store.FiscalYearDeadline(ctx, yearID)
	if err != nil {
		return uuid.Nil, err
	}
	if dl != nil && s.Now().After(*dl) {
		return uuid.Nil, domain.ErrDeadlinePassed
	}
	if dup, err := s.Store.ParticipationExists(ctx, orgID, yearID, kind); err != nil {
		return uuid.Nil, err
	} else if dup {
		return uuid.Nil, &domain.RuleViolation{Rule: "duplicate-participation"}
	}
	id := uuid.New()
	in.ID = id
	in.Participation = domain.Participation{Status: domain.Applied}
	in.Version = 1
	// 作成と通知の記録は一つのトランザクションにする（提出の追従。11-FR-13）
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.CreateParticipation(ctx, in); err != nil {
			return err
		}
		if s.Events == nil {
			return nil
		}
		return s.Events.Publish(ctx, TopicParticipationCreated, id, map[string]any{"participationId": id})
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// Get は参加を1つ読む。
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Participation, error) {
	return s.Store.Participation(ctx, id)
}

// Memberships は参加の所属の一覧。
func (s *Service) Memberships(ctx context.Context, id uuid.UUID) ([]Membership, error) {
	return s.Store.Memberships(ctx, id)
}

// PersonMembership は人の所属の1行（ルールの検査に使う）。
type PersonMembership struct {
	Membership
	OrganizationID uuid.UUID
	Kind           domain.Kind
}

// Service はユースケース。
type Service struct {
	Store Store
	Now   func() time.Time
	// Events は、台帳の変化を通知の元（アウトボックス）に書く（10-FR-32）。
	// nil のときは書かない（配線の試験など）。本番では outbox.Store を入れる。
	Events EventPublisher
	// Depts は部門とスタッフの所属（10-FR-02・03）。本番では Store と同じ pg の店
	Depts DeptStore
	// Years は年度の一覧・作成・状態（10-FR-01）。本番では Store と同じ pg の店
	Years YearStore
	// Advisors は参加の担当教員（10-FR-21・45）。本番では Store と同じ pg の店
	Advisors AdvisorStore
	// Exports は CSV の書き出しと団体ごとの人の一覧（10-FR-62・71）。本番では Store と同じ pg の店
	Exports ExportStore
	// Documents は参加の、まだ承認されていない必要書類（10-FR-31）。nil なら書類は見ない（テストなど）。
	// 本番では提出の仕組み（SPEC-11）を internal/app で包んで入れる。
	Documents RequiredDocuments
}

// RequiredDocuments は、参加の出展可を妨げる必要書類の ID を返す（SPEC-11 の提出が実装する）。
type RequiredDocuments interface {
	PendingRequired(ctx context.Context, participationID uuid.UUID) ([]uuid.UUID, error)
}

// EventPublisher は、トランザクションの中でイベントを書く（outbox.Store と同じ形）。
type EventPublisher interface {
	Publish(ctx context.Context, topic string, aggregateID uuid.UUID, payload any) error
}

// TopicParticipationStopped は、参加が停止・不採択になったことを表す（10-FR-32。代表者への通知の元）。
const TopicParticipationStopped = "directory.participation.stopped"

// TopicParticipationReady は、参加が出展可になったことを表す（10-FR-32。代表者への通知の元）。
const TopicParticipationReady = "directory.participation.ready"

// TopicParticipationCreated は、参加が作られたことを表す（提出の追従。SPEC-11 11-FR-13）。
const TopicParticipationCreated = "directory.participation.created"

// TopicMembershipChanged は、参加に所属が加わったことを表す（提出の追従。SPEC-11 11-FR-72）。
const TopicMembershipChanged = "directory.membership.changed"

// TopicParticipationExtraChanged は、参加の追加項目の答えが変わったことを表す（提出の追従。フォームの条件が変わりうる。SPEC-11 11-FR-13）。
const TopicParticipationExtraChanged = "directory.participation.extra_changed"

// ChangeStatus は参加の状態を変える（SPEC-10 10-FR-30・32）。
// 「出展可」にするのも戻すのも人が決める。書類・人数の変化で自動では変えない（10-FR-31）。
// 「出展可」へは、必要書類の承認（10-FR-31・SPEC-11）と人数の規則（10-FR-42）を確かめ、足りなければ理由をエラーで返す。
// 足りないと分かったうえで出展可にするときは ReadyDespiteShortage を使う。
func (s *Service) ChangeStatus(ctx context.Context, id uuid.UUID, to domain.Status, reason string) error {
	return s.changeStatus(ctx, id, to, reason, false)
}

// ReadyDespiteShortage は、必要書類や人数が足りなくても、人の判断で出展可にする（10-FR-31）。状態の遷移の決まりは守る。
func (s *Service) ReadyDespiteShortage(ctx context.Context, id uuid.UUID) error {
	return s.changeStatus(ctx, id, domain.Ready, "", true)
}

func (s *Service) changeStatus(ctx context.Context, id uuid.UUID, to domain.Status, reason string, acceptShortage bool) error {
	p, err := s.Store.Participation(ctx, id)
	if err != nil {
		return err
	}
	if err := p.Transition(to, reason); err != nil {
		return err
	}
	if to == domain.Ready && !acceptShortage {
		if err := s.checkReady(ctx, p); err != nil {
			return err
		}
	}
	// 状態の変更と、停止・不採択の通知の記録は一つのトランザクションにする（10-FR-32）
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.SaveStatus(ctx, p, s.Now()); err != nil {
			return err
		}
		if (to == domain.Suspended || to == domain.Rejected) && s.Events != nil {
			return s.Events.Publish(ctx, TopicParticipationStopped, id, map[string]any{
				"participationId": id, "organizationId": p.OrganizationID, "status": string(to), "reason": reason,
			})
		}
		if to == domain.Ready && s.Events != nil {
			return s.Events.Publish(ctx, TopicParticipationReady, id, map[string]any{"participationId": id})
		}
		return nil
	})
}

// checkReady は、出展可にするのに足りないものがないかを確かめる。必要書類（Documents があるとき）と人数の規則の両方。
// 人数と必要書類は、その参加の全部の所属と提出で決まる。代表者が団体の別の参加を直すときは、
// その参加の所属も提出も見えないので、読みは RLS を迂回する。認可は呼ぶ側で済んでいて、結果の真偽だけ使う。
func (s *Service) checkReady(ctx context.Context, p *Participation) error {
	return tx.Bypass(ctx, func(ctx context.Context) error {
		if err := s.checkHeadcount(ctx, p); err != nil {
			return err
		}
		if s.Documents == nil {
			return nil
		}
		pending, err := s.Documents.PendingRequired(ctx, p.ID)
		if err != nil {
			return err
		}
		if len(pending) > 0 {
			return domain.ErrDocumentsPending
		}
		return nil
	})
}

// checkHeadcount は人数の規則（10-FR-42）を確かめる。例外のあるルールは飛ばす（10-FR-49）。
func (s *Service) checkHeadcount(ctx context.Context, p *Participation) error {
	ms, err := s.Store.Memberships(ctx, p.ID)
	if err != nil {
		return err
	}
	counts := map[domain.Role]int{}
	for _, m := range ms {
		counts[m.Role]++
	}
	rules, err := s.headcountRules(ctx, p.FiscalYearID, p.Kind)
	if err != nil {
		return err
	}
	ex, err := s.Store.RuleExceptions(ctx, p.ID)
	if err != nil {
		return err
	}
	// 例外のあるルールは飛ばし、残りのルールはすべて確かめる（10-FR-49）
	for _, r := range rules {
		if err := domain.CheckHeadcount([]domain.HeadcountRule{r}, counts); err != nil {
			var rv *domain.RuleViolation
			if !errors.As(err, &rv) || !slices.Contains(ex, rv.Rule) {
				return err
			}
		}
	}
	return nil
}

// AddMembership は所属を登録し、登録時のルールを検査する（10-FR-40・41）。
// 10-FR-40: 同じ年度・同じ種類で、1人が複数の団体に属さない。
// 10-FR-41: 同じ参加で、兼任できない役割の組を持たせない。
func (s *Service) AddMembership(ctx context.Context, participationID, personID uuid.UUID, role domain.Role) error {
	_, err := s.RegisterMembership(ctx, participationID, personID, role)
	return err
}

// RegisterMembership は AddMembership と同じで、作った所属の ID を返す。
func (s *Service) RegisterMembership(ctx context.Context, participationID, personID uuid.UUID, role domain.Role) (uuid.UUID, error) {
	if !domain.ValidRole(string(role)) {
		return uuid.Nil, &domain.RuleViolation{Rule: "invalid-role"}
	}
	p, err := s.Store.Participation(ctx, participationID)
	if err != nil {
		return uuid.Nil, err
	}
	// 10-FR-40・41 の読み。呼ぶ人は、この参加の所属とは限らない（代表者が団体の別の参加へ登録する）
	existing, others, err := s.registrationReads(ctx, participationID, personID, p.FiscalYearID)
	if err != nil {
		return uuid.Nil, err
	}
	// 10-FR-40
	for _, o := range others {
		if o.Kind == p.Kind && o.OrganizationID != p.OrganizationID {
			return uuid.Nil, &domain.RuleViolation{Rule: "one-organization-per-kind", PersonID: [16]byte(personID)}
		}
	}
	// 10-FR-41
	var roles []domain.Role
	for _, e := range existing {
		if e.PersonID == personID {
			roles = append(roles, e.Role)
		}
	}
	if err := domain.CheckRoleKind(role, p.Kind); err != nil {
		return uuid.Nil, forPerson(err, personID)
	}
	if err := domain.CheckRoles(roles, role); err != nil {
		return uuid.Nil, forPerson(err, personID)
	}
	// 10-FR-43: 学年による資格（その年度の学年。未入力は 0）
	term, err := s.Store.PersonTerm(ctx, personID, p.FiscalYearID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return uuid.Nil, err
	}
	if err := domain.CheckGrade(role, p.Kind, term.Grade); err != nil {
		return uuid.Nil, forPerson(err, personID)
	}
	id := uuid.New()
	// 所属の追加と通知の記録は一つのトランザクションにする
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.AddMembership(ctx, Membership{ID: id, ParticipationID: participationID, PersonID: personID, Role: role}); err != nil {
			return err
		}
		if s.Events == nil {
			return nil
		}
		return s.Events.Publish(ctx, TopicMembershipChanged, id, map[string]any{"participationId": participationID, "personId": personID})
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// registrationReads は、登録と取込の確かめに要る所属を読む（10-FR-40・41）。
// 一人の別の参加の所属（同じ年度）と、この参加の所属を返す。RLS を迂回するのは、
// 認可（参加を扱えるか）を呼ぶ側で済ませ、読んだ所属を判定の数にしか使わないから。何も外へ返さない。
func (s *Service) registrationReads(ctx context.Context, participationID, personID, yearID uuid.UUID) ([]Membership, []PersonMembership, error) {
	var existing []Membership
	var others []PersonMembership
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		var err error
		if others, err = s.Store.PersonMemberships(ctx, personID, yearID); err != nil {
			return err
		}
		existing, err = s.Store.Memberships(ctx, participationID)
		return err
	})
	return existing, others, err
}

// IsRuleViolation はルール違反か。
func IsRuleViolation(err error) bool {
	var rv *domain.RuleViolation
	return errors.As(err, &rv)
}

// forPerson は、ルール違反に対象の人を入れる（10-FR-48）。
func forPerson(err error, personID uuid.UUID) error {
	var rv *domain.RuleViolation
	if errors.As(err, &rv) {
		rv.PersonID = [16]byte(personID)
	}
	return err
}

// RuleViolationOf はルール違反なら、その内容を返す（応答の詳細に使う）。
func RuleViolationOf(err error) (*domain.RuleViolation, bool) {
	var rv *domain.RuleViolation
	return rv, errors.As(err, &rv)
}

// SetPersonTerm は人の、その年度の学年・クラス・学科を書く（10-FR-11）。
func (s *Service) SetPersonTerm(ctx context.Context, personID, yearID uuid.UUID, t domain.Term) error {
	if err := t.Validate(); err != nil {
		return err
	}
	if ok, err := s.Store.FiscalYearExists(ctx, yearID); err != nil {
		return err
	} else if !ok {
		return domain.ErrNotFound
	}
	return s.Store.SavePersonTerm(ctx, personID, yearID, t, s.Now())
}

// PersonTermOf は人の、その年度の学年などを返す。
func (s *Service) PersonTermOf(ctx context.Context, personID, yearID uuid.UUID) (domain.Term, error) {
	return s.Store.PersonTerm(ctx, personID, yearID)
}

// headcountRules は年度・種類の人数の規則。年度の設定がなければ既定を使う。
func (s *Service) headcountRules(ctx context.Context, yearID uuid.UUID, kind domain.Kind) ([]domain.HeadcountRule, error) {
	rules, err := s.Store.HeadcountRules(ctx, yearID, kind)
	if err != nil {
		return nil, err
	}
	if len(rules) == 0 {
		return domain.DefaultHeadcount(kind), nil
	}
	return rules, nil
}

// HeadcountRulesOf は年度・種類の人数の規則（年度の設定。なければ既定）を返す。
func (s *Service) HeadcountRulesOf(ctx context.Context, yearID uuid.UUID, kind domain.Kind) ([]domain.HeadcountRule, error) {
	return s.headcountRules(ctx, yearID, kind)
}

// SetHeadcountRules は年度・種類の人数の規則を年度の設定として置く（10-FR-47）。
// 空の一覧を渡すと既定に戻る。
func (s *Service) SetHeadcountRules(ctx context.Context, yearID uuid.UUID, kind domain.Kind, rules []domain.HeadcountRule) error {
	if err := domain.ValidateHeadcount(rules); err != nil {
		return err
	}
	ok, err := s.Store.FiscalYearExists(ctx, yearID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	return s.Store.SaveHeadcountRules(ctx, yearID, kind, rules)
}

// CopyParticipation は前年の参加を、指定の年度に応募中として複製する（10-FR-23）。
// 名称・種類・団体・場所・所管部門・追加項目を写す。顧客コードは写さない（年度ごとに取り直す。13-FR-30）。
// 構成員の候補の複製は、所属の仕組みを作ったあとの段で入れる。
func (s *Service) CopyParticipation(ctx context.Context, srcID, yearID uuid.UUID) (uuid.UUID, error) {
	src, err := s.Store.Participation(ctx, srcID)
	if err != nil {
		return uuid.Nil, err
	}
	return s.createParticipation(ctx, Participation{OrganizationID: src.OrganizationID, FiscalYearID: yearID, Kind: src.Kind, Name: src.Name,
		Location: src.Location, OwnerDepartmentID: src.OwnerDepartmentID, Extra: src.Extra})
}

// SearchPeople は人を名前・かな・メール・学籍番号で探す。空の検索語は拒む。
// 学籍番号は、見る人が管理者のときだけ返す（10-FR-12）。
func (s *Service) SearchPeople(ctx context.Context, q string, limit int, seeStudentNo bool) ([]PersonHit, error) {
	if q == "" {
		return nil, &domain.RuleViolation{Rule: "invalid-search"}
	}
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	hits, err := s.Store.SearchPeople(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	if !seeStudentNo {
		for i := range hits {
			hits[i].StudentNo = ""
		}
	}
	return hits, nil
}

// GrantRuleException は管理者が、参加の人数のルールを理由つきで個別に認める（10-FR-49）。
// 例外にできるのは人数のルールだけ（headcount-…）。理由は必須。
func (s *Service) GrantRuleException(ctx context.Context, by uuid.UUID, participationID uuid.UUID, rule, reason string) error {
	if !strings.HasPrefix(rule, "headcount-") {
		return &domain.RuleViolation{Rule: "invalid-exception"}
	}
	if strings.TrimSpace(reason) == "" {
		return domain.ErrReasonRequired
	}
	if _, err := s.Store.Participation(ctx, participationID); err != nil {
		return err
	}
	return s.Store.GrantRuleException(ctx, participationID, rule, strings.TrimSpace(reason), by, s.Now())
}

// checkRepresentativeChange は、代表者に関わる変更（なる・やめる・外す・抜ける）を管理者だけに限る（10-FR-53）。
// roles は、変更の前と後の役割。どれかが代表者なら、管理者でなければ拒む。
func checkRepresentativeChange(isAdmin bool, roles ...domain.Role) error {
	if !isAdmin && slices.Contains(roles, domain.RoleRepresentative) {
		return &domain.RuleViolation{Rule: "representative-admin-only"}
	}
	return nil
}

// AddMembershipBy は、操作した人の権限を確かめてから所属を登録する（代表者にできるのは管理者だけ）。
func (s *Service) AddMembershipBy(ctx context.Context, isAdmin bool, participationID, personID uuid.UUID, role domain.Role) (uuid.UUID, error) {
	if err := checkRepresentativeChange(isAdmin, role); err != nil {
		return uuid.Nil, err
	}
	return s.RegisterMembership(ctx, participationID, personID, role)
}

// RemoveMembership は所属を外す（10-FR-51・53）。代表者を外せるのは管理者だけ。
// 代表者は、後任を決めるまで最後の一人を外せない（10-FR-53）。
func (s *Service) RemoveMembership(ctx context.Context, isAdmin bool, participationID, membershipID uuid.UUID) error {
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockRepresentatives(ctx, participationID); err != nil {
			return err
		}
		ms, err := s.Store.Memberships(ctx, participationID)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(ms, func(m Membership) bool { return m.ID == membershipID })
		if i < 0 {
			return domain.ErrNotFound
		}
		if err := checkRepresentativeChange(isAdmin, ms[i].Role); err != nil {
			return err
		}
		if ms[i].Role == domain.RoleRepresentative && !otherRepresentative(ms, membershipID) {
			return &domain.RuleViolation{Rule: "representative-required"}
		}
		return s.Store.DeleteMembership(ctx, participationID, membershipID)
	})
}

// otherRepresentative は、その所属のほかに代表者がいるか。退会した人は代表者に数えない（10-FR-53）。
func otherRepresentative(ms []Membership, except uuid.UUID) bool {
	return slices.ContainsFunc(ms, func(m Membership) bool {
		return m.ID != except && m.Role == domain.RoleRepresentative && !m.Withdrawn
	})
}

// ChangeMembershipRole は所属の役割を変える（10-FR-51）。登録時と同じルール（役割の排他・学年）を、
// 変えたあとの役割で検査する。代表者にする・代表者から変えるのは管理者だけ。代表者の最後の一人を降格させるときも、後任がいなければ拒む（10-FR-53）。
func (s *Service) ChangeMembershipRole(ctx context.Context, isAdmin bool, participationID, membershipID uuid.UUID, role domain.Role) error {
	if !domain.ValidRole(string(role)) {
		return &domain.RuleViolation{Rule: "invalid-role"}
	}
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		return s.changeRole(ctx, isAdmin, participationID, membershipID, role)
	})
}

// changeRole は ChangeMembershipRole の中身（トランザクションの中で呼ぶ）。
func (s *Service) changeRole(ctx context.Context, isAdmin bool, participationID, membershipID uuid.UUID, role domain.Role) error {
	if err := s.Store.LockRepresentatives(ctx, participationID); err != nil {
		return err
	}
	p, err := s.Store.Participation(ctx, participationID)
	if err != nil {
		return err
	}
	ms, err := s.Store.Memberships(ctx, participationID)
	if err != nil {
		return err
	}
	var target *Membership
	var others []Membership
	for i := range ms {
		if ms[i].ID == membershipID {
			target = &ms[i]
			continue
		}
		others = append(others, ms[i])
	}
	if target == nil {
		return domain.ErrNotFound
	}
	if err := checkRepresentativeChange(isAdmin, target.Role, role); err != nil {
		return err
	}
	if target.Role == domain.RoleRepresentative && role != domain.RoleRepresentative && !otherRepresentative(ms, membershipID) {
		return &domain.RuleViolation{Rule: "representative-required"}
	}
	var roles []domain.Role
	for _, o := range others {
		if o.PersonID == target.PersonID {
			roles = append(roles, o.Role)
		}
	}
	if err := domain.CheckRoleKind(role, p.Kind); err != nil {
		return forPerson(err, target.PersonID)
	}
	if err := domain.CheckRoles(roles, role); err != nil {
		return forPerson(err, target.PersonID)
	}
	term, err := s.Store.PersonTerm(ctx, target.PersonID, p.FiscalYearID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	if err := domain.CheckGrade(role, p.Kind, term.Grade); err != nil {
		return forPerson(err, target.PersonID)
	}
	return s.Store.UpdateMembershipRole(ctx, participationID, membershipID, role)
}

// Roster は団体の年度の名簿を返す（参加ごとに並べる）。団体がなければ domain.ErrNotFound。
func (s *Service) Roster(ctx context.Context, orgID, yearID uuid.UUID) ([]RosterRow, error) {
	ok, err := s.Store.OrganizationExists(ctx, orgID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.ErrNotFound
	}
	return s.Store.Roster(ctx, orgID, yearID)
}

// RosterFor は、見る人の権限に応じて名簿を返す（10-FR-76）。
// 管理者は見られる。ほかの人は、その団体の今の年度の代表者だけ見られる。
// 担当教員・所管部門のスタッフは、まだ所属に持たないので、今は含まない。
func (s *Service) RosterFor(ctx context.Context, personID uuid.UUID, isAdmin bool, orgID, yearID uuid.UUID) ([]RosterRow, error) {
	if !isAdmin {
		ok, err := s.Store.CanViewRoster(ctx, personID, orgID, yearID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, domain.ErrForbidden
		}
	}
	// 名簿は団体の全部の参加の所属を並べる（10-FR-76）。代表者の見えない参加の所属も出すので、読みは RLS を迂回する。
	// 認可は上で済ませた（管理者か、団体の代表者）。返すのは、この団体と年度の名簿だけ。
	var rows []RosterRow
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		var err error
		rows, err = s.Roster(ctx, orgID, yearID)
		return err
	})
	return rows, err
}

// PriorRecords は、参加の前年に同じ団体が受けた停止・不採択の記録を返す（10-FR-24）。
func (s *Service) PriorRecords(ctx context.Context, participationID uuid.UUID) ([]PriorRecord, error) {
	p, err := s.Store.Participation(ctx, participationID)
	if err != nil {
		return nil, err
	}
	return s.Store.PriorRecords(ctx, p.OrganizationID, p.FiscalYearID)
}

// requireManage は、参加があり、人がその参加を扱える（管理者か代表者）ことを確かめる。
func (s *Service) requireManage(ctx context.Context, actorID uuid.UUID, isAdmin bool, participationID uuid.UUID) error {
	if _, err := s.Store.Participation(ctx, participationID); err != nil {
		return err
	}
	ok, err := s.canManage(ctx, actorID, isAdmin, participationID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrForbidden
	}
	return nil
}

// MembershipRequest は、参加への所属の申請。代表者が承認または断る。
// 申請を作る口（参加コード）は 2026-12-29 に廃止した。それまでに届いた申請を処理するために残している。
type MembershipRequest struct {
	ID              uuid.UUID
	ParticipationID uuid.UUID
	PersonID        uuid.UUID
	DisplayName     string // PII
	Email           string // PII
	RequestedAt     time.Time
}

// canManage は、人がその参加を扱えるか（管理者か、その参加の代表者）を返す。
func (s *Service) canManage(ctx context.Context, personID uuid.UUID, isAdmin bool, participationID uuid.UUID) (bool, error) {
	if isAdmin {
		return true, nil
	}
	ms, err := s.Store.Memberships(ctx, participationID)
	if err != nil {
		return false, err
	}
	for _, m := range ms {
		if m.PersonID == personID && m.Role == domain.RoleRepresentative {
			return true, nil
		}
	}
	return false, nil
}

// ListMembershipRequests は、参加の所属の申請を返す。代表者と管理者だけ見られる（10-FR-73）。
func (s *Service) ListMembershipRequests(ctx context.Context, personID uuid.UUID, isAdmin bool, participationID uuid.UUID) ([]MembershipRequest, error) {
	ok, err := s.canManage(ctx, personID, isAdmin, participationID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.ErrForbidden
	}
	return s.Store.MembershipRequests(ctx, participationID)
}

// ApproveMembershipRequest は申請を承認し、与えた役割で所属にする。登録と同じルールを検査する（10-FR-40〜43）。
// 承認できたら申請を消す。代表者と管理者だけ承認できる。
func (s *Service) ApproveMembershipRequest(ctx context.Context, personID uuid.UUID, isAdmin bool, participationID, requestID uuid.UUID, role domain.Role) (uuid.UUID, error) {
	ok, err := s.canManage(ctx, personID, isAdmin, participationID)
	if err != nil {
		return uuid.Nil, err
	}
	if !ok {
		return uuid.Nil, domain.ErrForbidden
	}
	if err := checkRepresentativeChange(isAdmin, role); err != nil {
		return uuid.Nil, err
	}
	// 申請を取り出す（消す）のと所属の登録を一つのトランザクションにする。登録が失敗すると、申請は消えないまま戻る。
	// 申請を取り出すのは、同じ申請の二重の承認を防ぐため（二つ目は ErrNotFound になる）。
	var id uuid.UUID
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		req, err := s.Store.TakeMembershipRequest(ctx, participationID, requestID)
		if err != nil {
			return err
		}
		id, err = s.RegisterMembership(ctx, participationID, req.PersonID, role)
		return err
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// RejectMembershipRequest は申請を断って消す。代表者と管理者だけ断れる。
func (s *Service) RejectMembershipRequest(ctx context.Context, personID uuid.UUID, isAdmin bool, participationID, requestID uuid.UUID) error {
	ok, err := s.canManage(ctx, personID, isAdmin, participationID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrForbidden
	}
	_, err = s.Store.TakeMembershipRequest(ctx, participationID, requestID)
	return err
}

// ParticipationRef は、取込の照合に使う参加の要約。
type ParticipationRef struct {
	ID   uuid.UUID
	Kind domain.Kind
	Name string
}

// ImportPreviewRow は取込の確認の一行（10-FR-60。追加・更新・衝突・ルール違反）。
// Action は add（追加できる）・unchanged（もう同じ役割で入っている）・conflict（照合できない・重複・別の役割で入っている）・
// rule-violation（登録のルールに合わない）・unknown-person（メールの人がいない）のどれか。
type ImportPreviewRow struct {
	Line          int
	Email         string
	Participation string
	Role          string
	Action        string
	Reason        string
}

// importKey は、取込の一行が指す「人と参加」（同じ組が二行あれば重複）。
type importKey struct {
	person uuid.UUID
	part   uuid.UUID
}

// importTarget は、取込の行が指す人と参加（確認で決まったもの）。
type importTarget struct {
	person uuid.UUID
	part   uuid.UUID
}

// PreviewImport は取込の CSV の行を、書き込まずに確かめる（10-FR-60）。
// 取込は、団体のいずれかの参加の代表者か管理者だけ。書き込みは次の段（ジョブ）で行う。
func (s *Service) PreviewImport(ctx context.Context, isAdmin bool, orgID, yearID uuid.UUID, rows []ImportRow) ([]ImportPreviewRow, error) {
	prev, _, err := s.previewWithTargets(ctx, isAdmin, orgID, yearID, rows)
	return prev, err
}

// previewWithTargets は PreviewImport と同じで、行ごとに決まった人と参加も返す。
func (s *Service) previewWithTargets(ctx context.Context, isAdmin bool, orgID, yearID uuid.UUID, rows []ImportRow) ([]ImportPreviewRow, []importTarget, error) {
	// 名簿の取込は管理者だけ（10-FR-60）
	if !isAdmin {
		return nil, nil, domain.ErrForbidden
	}
	refs, err := s.Store.ParticipationRefsOf(ctx, orgID, yearID)
	if err != nil {
		return nil, nil, err
	}
	byName := map[string][]ParticipationRef{}
	for _, r := range refs {
		byName[r.Name] = append(byName[r.Name], r)
	}
	seen := map[importKey]bool{}
	out := make([]ImportPreviewRow, 0, len(rows))
	targets := make([]importTarget, len(rows))
	for i, row := range rows {
		out = append(out, s.previewRow(ctx, isAdmin, orgID, yearID, byName, seen, row, &targets[i]))
	}
	return out, targets, nil
}

// previewRow は取込の一行を確かめる。書き込みはしない。
func (s *Service) previewRow(ctx context.Context, isAdmin bool, orgID, yearID uuid.UUID, byName map[string][]ParticipationRef, seen map[importKey]bool, row ImportRow, t *importTarget) ImportPreviewRow {
	pr := ImportPreviewRow{Line: row.Line, Email: row.Email, Participation: row.Participation, Role: row.Role}
	done := func(action, reason string) ImportPreviewRow {
		pr.Action, pr.Reason = action, reason
		return pr
	}
	failed := func(err error) ImportPreviewRow { return done("conflict", err.Error()) }

	cands := byName[row.Participation]
	if len(cands) != 1 {
		return done("conflict", "participation-not-matched")
	}
	part := cands[0]
	if !domain.ValidRole(row.Role) {
		return done("conflict", "invalid-role")
	}
	role := domain.Role(row.Role)
	person, err := s.Store.PersonIDByEmail(ctx, row.Email)
	if errors.Is(err, domain.ErrNotFound) {
		return done("unknown-person", "email-not-registered")
	}
	if err != nil {
		return failed(err)
	}
	t.person, t.part = person, part.ID
	k := importKey{person: person, part: part.ID}
	if seen[k] {
		return done("conflict", "duplicate-in-file")
	}
	seen[k] = true

	// 同じ参加にすでに入っているか。確かめるのは、この参加の所属（呼ぶ人は団体の代表者で、どの参加の所属とも限らない）
	ms, others, err := s.registrationReads(ctx, part.ID, person, yearID)
	if err != nil {
		return failed(err)
	}
	var roles []domain.Role
	for _, m := range ms {
		if m.PersonID == person {
			roles = append(roles, m.Role)
		}
	}
	if len(roles) == 1 && roles[0] == role {
		return done("unchanged", "")
	}
	if len(roles) > 0 {
		return done("conflict", "already-member-other-role")
	}

	if err := checkRepresentativeChange(isAdmin, role); err != nil {
		return done("rule-violation", importRuleName(err))
	}
	// 登録と同じルールを、書き込まずに確かめる（10-FR-40・41・43）
	for _, o := range others {
		if o.Kind == part.Kind && o.OrganizationID != orgID {
			return done("rule-violation", "one-organization-per-kind")
		}
	}
	if err := domain.CheckRoleKind(role, part.Kind); err != nil {
		return done("rule-violation", importRuleName(err))
	}
	if err := domain.CheckRoles(nil, role); err != nil {
		return done("rule-violation", importRuleName(err))
	}
	term, err := s.Store.PersonTerm(ctx, person, yearID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return failed(err)
	}
	if err := domain.CheckGrade(role, part.Kind, term.Grade); err != nil {
		return done("rule-violation", importRuleName(err))
	}
	return done("add", "")
}

// importRuleName は違反したルールの名前を返す（なければエラーの文）。
func importRuleName(err error) string {
	var rv *domain.RuleViolation
	if errors.As(err, &rv) {
		return rv.Rule
	}
	return err.Error()
}

// ApplyImport は取込を書き込む（10-FR-60）。確認で一行でも「追加」「変わらない」以外なら、何も書かず applied=false を返す。
// 書き込みは一つのトランザクションで、登録と同じルールを行ごとに検査する。
func (s *Service) ApplyImport(ctx context.Context, isAdmin bool, orgID, yearID uuid.UUID, rows []ImportRow) ([]ImportPreviewRow, bool, error) {
	prev, targets, err := s.previewWithTargets(ctx, isAdmin, orgID, yearID, rows)
	if err != nil {
		return nil, false, err
	}
	for _, p := range prev {
		if p.Action != "add" && p.Action != "unchanged" {
			return prev, false, nil
		}
	}
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		for i, p := range prev {
			if p.Action != "add" {
				continue
			}
			if _, err := s.RegisterMembership(ctx, targets[i].part, targets[i].person, domain.Role(p.Role)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return prev, false, err
	}
	return prev, true, nil
}

// SetApplicationDeadline は年度の応募の締切を決める（10-FR-33。nil で締切をなくす）。管理者だけが呼ぶ（HTTP の権限で確かめる）。
func (s *Service) SetApplicationDeadline(ctx context.Context, yearID uuid.UUID, deadline *time.Time) error {
	ok, err := s.Store.FiscalYearExists(ctx, yearID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	return s.Store.SetFiscalYearDeadline(ctx, yearID, deadline)
}

// CheckInviteRole は、招待コードの役割が参加の種類に合うかを確かめる（10-FR-51・81）。管理者のコードも同じ。
func (s *Service) CheckInviteRole(ctx context.Context, participationID uuid.UUID, role string) error {
	p, err := s.Store.Participation(ctx, participationID)
	if err != nil {
		return err
	}
	return domain.CheckRoleKind(domain.Role(role), p.Kind)
}

// CanInviteTo は、その参加へ招待を出せるか（代表者と管理者。10-FR-50・51）。identity が使う。
func (s *Service) CanInviteTo(ctx context.Context, personID uuid.UUID, isAdmin bool, participationID uuid.UUID) (bool, error) {
	return s.canManage(ctx, personID, isAdmin, participationID)
}

// GrantFromInvitation は、参加への招待を受けた人を、その参加の役割の所属にする（10-FR-50）。
// identity が、招待を受けるトランザクションの中で呼ぶ。もう同じ役割で入っていれば、何もしない（冪等）。
// 役割と登録のルール（10-FR-40・41・43）は登録と同じく検査し、違反なら受けたこと全体を取り消す。
func (s *Service) GrantFromInvitation(ctx context.Context, participationID, personID uuid.UUID, role string) error {
	r := domain.Role(role)
	if !domain.ValidRole(role) {
		return &domain.RuleViolation{Rule: "invalid-role"}
	}
	ms, err := s.Store.Memberships(ctx, participationID)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if m.PersonID == personID && m.Role == r {
			return nil
		}
	}
	_, err = s.RegisterMembership(ctx, participationID, personID, r)
	return err
}

// LeaveMembership は、構成員が自分の所属から抜ける（10-FR-53）。
// 自分の所属だけ抜けられる。代表者は抜けられない（管理者に変えてもらう。RemoveMembership と同じ規則）。
func (s *Service) LeaveMembership(ctx context.Context, isAdmin bool, personID, participationID, membershipID uuid.UUID) error {
	ms, err := s.Store.Memberships(ctx, participationID)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if m.ID == membershipID {
			if m.PersonID != personID {
				return domain.ErrNotFound
			}
			return s.RemoveMembership(ctx, isAdmin, participationID, membershipID)
		}
	}
	return domain.ErrNotFound
}
