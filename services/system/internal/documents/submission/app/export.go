package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 出力（SPEC-13 13-FR-20・23・24）。依頼は待ち行列に入り、ワーカーが一件ずつ作る。
// 作ったものは依頼した人だけが、終わってから24時間のあいだ取り出せる。行は7日で消す。

// 出力の種類
const (
	ExportKindExhibitorList    = "exhibitor-list"     // 出展者リスト（CSV）
	ExportKindExhibitorListPDF = "exhibitor-list-pdf" // 出展者リスト（PDF。13-FR-20）
	ExportKindNameTags         = "name-tags"          // 名札（A4 縦、10枚ずつ。13-FR-21）
	ExportKindShopSigns        = "shop-signs"         // 店札（A4 縦、2枚ずつ。13-FR-21）
	ExportKindDocumentsZip     = "documents-zip"      // 書類の ZIP（承認済みの提出）
)

// 出力の状態
const (
	ExportQueued  = "queued"
	ExportRunning = "running"
	ExportDone    = "done"
	ExportFailed  = "failed"
)

const (
	// ExportTTL は出力の行を残す期間（7日）
	ExportTTL = 7 * 24 * time.Hour
	// ExportDownloadTTL は作り終えてから取り出せる期間（13-FR-24。24時間）
	ExportDownloadTTL = 24 * time.Hour
)

var (
	// ErrExportExpired は取り出しの期限（作り終えてから24時間）を過ぎたとき
	ErrExportExpired = errors.New("submission: export link has expired")
	// ErrExportRequest は依頼の中身が決まりに合わないとき
	ErrExportRequest = errors.New("submission: export request is invalid")
	// ErrPDFNotConfigured は PDF の変換がないのに PDF の出力を作ろうとしたとき（作る前に失敗にする。フォールバックしない）
	ErrPDFNotConfigured = errors.New("the PDF service is not configured")
)

// Export は出力の一件。Data は作り終えたときの中身（取り出すときだけ読む）。
type Export struct {
	ID           uuid.UUID
	PersonID     uuid.UUID // 依頼した人
	Kind         string
	Params       ExportParams
	State        string
	Error        string
	Name         string
	ContentType  string
	Data         []byte
	CreatedAt    time.Time
	FinishedAt   *time.Time
	ExpiresAt    time.Time
	DownloadedAt *time.Time
}

// ExportParams は依頼の条件（params の JSON）。
type ExportParams struct {
	FiscalYearID      uuid.UUID  `json:"fiscalYearId"`
	RequirementID     *uuid.UUID `json:"requirementId,omitempty"`
	ParticipationKind string     `json:"participationKind,omitempty"`
}

// ExportRequest は依頼の入力。
type ExportRequest struct {
	Kind              string
	FiscalYearID      uuid.UUID
	RequirementID     *uuid.UUID
	ParticipationKind string // 参加の種類で絞る（空は絞らない）
}

// ExportStore は出力の保存先と、出力に使う材料の読み出し（pg の実装は adapter/out/pg/export.go）。
type ExportStore interface {
	// CreateExport は出力の依頼を queued で作る
	CreateExport(ctx context.Context, e Export) error
	// Export は出力を一つ返す。中身（Data）は withData のときだけ読む。なければ domain.ErrNotFound
	Export(ctx context.Context, id uuid.UUID, withData bool) (Export, error)
	// ClaimExport は queued の一件を running にして返す（同時に取らない）。なければ ok=false
	ClaimExport(ctx context.Context) (e Export, ok bool, err error)
	// FinishExport は出力の結果（状態・名前・中身・終わった時刻）を書く
	FinishExport(ctx context.Context, e Export) error
	// MarkExportDownloaded は取り出した時刻を書く
	MarkExportDownloaded(ctx context.Context, id uuid.UUID, at time.Time) error
	// DeleteExpiredExports は期限（expires_at）を過ぎた出力の行を消す
	DeleteExpiredExports(ctx context.Context, now time.Time) (int64, error)
	// RequirementName は要件の名前を返す。なければ domain.ErrNotFound
	RequirementName(ctx context.Context, requirementID uuid.UUID) (string, error)
	// FiscalYearNumber は年度の西暦を返す。なければ domain.ErrNotFound
	FiscalYearNumber(ctx context.Context, fiscalYearID uuid.UUID) (int, error)
	// ExhibitorRows は出展可の参加を団体名・種類の順に返す（種類で絞る）
	ExhibitorRows(ctx context.Context, fiscalYearID uuid.UUID, kind string) ([]ExhibitorRow, error)
	// ApprovedRevisions は要件の承認済みの提出の、最新の改訂を返す（種類で絞る）
	ApprovedRevisions(ctx context.Context, requirementID uuid.UUID, kind string) ([]ExportRevision, error)
	// FileContents は添付の名前と中身を返す（ファイルがなければ含めない）
	FileContents(ctx context.Context, fileIDs []uuid.UUID) (map[uuid.UUID]FileContent, error)
	// NameTagRows は ready の参加の役割つきの所属を返す（名札。種類で絞る）
	NameTagRows(ctx context.Context, fiscalYearID uuid.UUID, kind string) ([]NameTagRow, error)
}

// NameTagRow は名札の一枚（一つの所属）。Role は役割の値（representative など）。
type NameTagRow struct {
	Role              string
	PersonName        string
	OrganizationName  string
	ParticipationName string
}

// ExhibitorRow は出展者リストの一行。
type ExhibitorRow struct {
	OrganizationName string
	Name             string
	Kind             string
	Location         string
	Representatives  []string
	Teachers         []string
	CustomerCode     string
}

// ExportRevision は ZIP の材料（承認済みの提出の最新の改訂）。
type ExportRevision struct {
	SubmissionID      uuid.UUID
	OrganizationName  string
	ParticipationName string
	RevisionNumber    int
	SubmittedAt       time.Time
	Data              json.RawMessage
	FileIDs           []uuid.UUID
	FormVersionID     uuid.UUID // 提出したときの様式の版（11-FR-82）
}

// FileContent は添付の名前と中身。
type FileContent struct {
	Name string
	Data []byte
	// Encrypted は要配慮の添付（封じてある）。一括の書き出しには入れない（13-FR-23）
	Encrypted bool
}

// participationKinds は参加の種類（絞り込みの値の検査）。
var participationKinds = map[string]bool{"exhibit": true, "shop": true, "stage": true}

// RequestExport は出力を依頼する（スタッフと管理者だけ。ほかは domain.ErrNotFound。13-FR-20・23）。
func (s *Service) RequestExport(ctx context.Context, v Viewer, in ExportRequest) (Export, error) {
	switch in.Kind {
	case ExportKindExhibitorList, ExportKindExhibitorListPDF, ExportKindNameTags, ExportKindShopSigns:
	case ExportKindDocumentsZip:
		if in.RequirementID == nil {
			return Export{}, ErrExportRequest
		}
	default:
		return Export{}, ErrExportRequest
	}
	// PDF でない出力（CSV・ZIP）は管理者だけ（13-FR-29）
	if !v.IsAdmin && !pdfExportKinds[in.Kind] {
		return Export{}, domain.ErrNotFound
	}
	if in.ParticipationKind != "" && !participationKinds[in.ParticipationKind] {
		return Export{}, ErrExportRequest
	}
	if in.RequirementID != nil {
		rules, err := s.Store.Rules(ctx, *in.RequirementID)
		if err != nil {
			return Export{}, err
		}
		if rules.FiscalYearID != in.FiscalYearID || !rules.Published {
			return Export{}, domain.ErrNotFound
		}
	}
	if err := s.requireStaff(ctx, v, in.FiscalYearID); err != nil {
		return Export{}, err
	}
	now := s.Now()
	e := Export{ID: uuid.New(), PersonID: v.PersonID, Kind: in.Kind,
		Params: ExportParams{FiscalYearID: in.FiscalYearID, RequirementID: in.RequirementID, ParticipationKind: in.ParticipationKind},
		State:  ExportQueued, CreatedAt: now, ExpiresAt: now.Add(ExportTTL)}
	if err := s.Exports.CreateExport(ctx, e); err != nil {
		return Export{}, err
	}
	return e, nil
}

// pdfExportKinds は PDF の出力。管理者でない人が依頼・取り出しできるのはこれだけ（13-FR-29）。
var pdfExportKinds = map[string]bool{ExportKindExhibitorListPDF: true, ExportKindNameTags: true, ExportKindShopSigns: true}

// removedExportKinds は廃止した出力の種類。既にある行は取り出せず、待ちの行は作られず failed になる（13 の廃止の決定）。
var removedExportKinds = map[string]bool{"health-roster": true}

// ExportOf は出力を一つ返す。依頼した人だけ（ほかは domain.ErrNotFound。13-FR-24）。
func (s *Service) ExportOf(ctx context.Context, v Viewer, id uuid.UUID) (Export, error) {
	e, err := s.Exports.Export(ctx, id, false)
	if err != nil {
		return Export{}, err
	}
	if e.PersonID != v.PersonID {
		return Export{}, domain.ErrNotFound
	}
	return e, nil
}

// ExportContent は作り終えた出力の中身を返し、取り出した時刻を残す。
// 依頼した人だけ。作り終えてから24時間を過ぎていれば ErrExportExpired。まだ作り終えていなければ domain.ErrNotFound。
func (s *Service) ExportContent(ctx context.Context, v Viewer, id uuid.UUID) (Export, error) {
	e, err := s.Exports.Export(ctx, id, true)
	if err != nil {
		return Export{}, err
	}
	if e.PersonID != v.PersonID || e.State != ExportDone {
		return Export{}, domain.ErrNotFound
	}
	if removedExportKinds[e.Kind] {
		// 廃止した出力（保健所向けの名簿）の行は、取り出せない（13 の廃止の決定）
		return Export{}, ErrExportExpired
	}
	if !v.IsAdmin && !pdfExportKinds[e.Kind] {
		return Export{}, domain.ErrNotFound // 管理者を外れた人が、前に作った CSV・ZIP を取り出すのを防ぐ
	}
	now := s.Now()
	if e.FinishedAt == nil || now.After(e.FinishedAt.Add(ExportDownloadTTL)) {
		return Export{}, ErrExportExpired
	}
	if err := s.Exports.MarkExportDownloaded(ctx, id, now); err != nil {
		return Export{}, err
	}
	return e, nil
}

// WorkExport は待ちの出力を一件作る。作ったら true を返す（終わった出力を呼び出し側が通知する）。
// 作れなかったときは状態を failed にし、理由は返すエラーに入る（Error には一般的な文だけ残す）。
func (s *Service) WorkExport(ctx context.Context) (Export, bool, error) {
	e, ok, err := s.Exports.ClaimExport(ctx)
	if err != nil || !ok {
		return Export{}, false, err
	}
	name, ctype, data, buildErr := s.buildExport(ctx, e)
	done := s.Now()
	e.FinishedAt = &done
	if buildErr != nil {
		e.State, e.Error, e.Data = ExportFailed, "the export could not be built", nil
		// PDF の変換がない設定の誤りは、利用者にも分かる文で残す（中身の詳細は残さない）
		if errors.Is(buildErr, ErrPDFNotConfigured) {
			e.Error = ErrPDFNotConfigured.Error()
		}
	} else {
		e.State, e.Name, e.ContentType, e.Data, e.Error = ExportDone, name, ctype, data, ""
	}
	if err := s.Exports.FinishExport(ctx, e); err != nil {
		return Export{}, true, err
	}
	return e, true, buildErr
}

// CleanupExports は期限を過ぎた出力の行を消す（7日）。
func (s *Service) CleanupExports(ctx context.Context) (int64, error) {
	return s.Exports.DeleteExpiredExports(ctx, s.Now())
}

// buildExport は出力の種類で作り方を選ぶ。
func (s *Service) buildExport(ctx context.Context, e Export) (name, ctype string, data []byte, err error) {
	switch e.Kind {
	case ExportKindExhibitorList:
		return s.buildExhibitorList(ctx, e.Params)
	case ExportKindExhibitorListPDF:
		return s.buildExhibitorListPDF(ctx, e.Params)
	case ExportKindNameTags:
		return s.buildNameTags(ctx, e.Params)
	case ExportKindShopSigns:
		return s.buildShopSigns(ctx, e.Params)
	case ExportKindDocumentsZip:
		return s.buildDocumentsZip(ctx, e.Params)
	}
	return "", "", nil, fmt.Errorf("submission: unknown export kind %q", e.Kind)
}
