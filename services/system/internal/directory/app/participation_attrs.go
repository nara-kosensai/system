package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// ParticipationPatch は参加の一部だけの変更。nil の項目は変えない（10-FR-21）。
// Extra は入れたときに全体を置き換える。
type ParticipationPatch struct {
	Name              *string
	Location          *string
	OwnerDepartmentID *uuid.UUID
	CustomerCode      *string
	Extra             json.RawMessage
}

// ExtraFieldError は追加項目の、合わない項目（JSON Pointer と理由）
type ExtraFieldError struct {
	Pointer string `json:"pointer"`
	Message string `json:"message"`
}

// ExtraError は追加項目が年度の定義に合わないとき（10-FR-21）。項目ごとのエラーを持つ。
type ExtraError struct {
	Fields []ExtraFieldError
}

func (e *ExtraError) Error() string { return "directory: the extra fields do not match the schema" }

// ExtraErrorOf は err が追加項目の検証のエラーなら、それを返す。
func ExtraErrorOf(err error) (*ExtraError, bool) {
	var ee *ExtraError
	if errors.As(err, &ee) {
		return ee, true
	}
	return nil, false
}

// UpdateParticipation は参加の項目を変える（管理者。10-FR-21）。
// expectedVersion は読んだときの版。違えば domain.ErrConflict（412 に対応させる）。
// 更新したら版を一つ進めた参加を返す。
func (s *Service) UpdateParticipation(ctx context.Context, id uuid.UUID, expectedVersion int, patch ParticipationPatch) (*Participation, error) {
	p, err := s.Store.Participation(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Version != expectedVersion {
		return nil, domain.ErrConflict
	}
	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" {
			return nil, domain.ErrInvalidInput
		}
		p.Name = name
	}
	if patch.Location != nil {
		p.Location = strings.TrimSpace(*patch.Location)
	}
	if patch.OwnerDepartmentID != nil {
		// 部門がないときは、所管にできない
		if s.Depts != nil {
			if _, err := s.Depts.Department(ctx, *patch.OwnerDepartmentID); err != nil {
				if errors.Is(err, domain.ErrNotFound) {
					return nil, domain.ErrInvalidInput
				}
				return nil, err
			}
		}
		dept := *patch.OwnerDepartmentID
		p.OwnerDepartmentID = &dept
	}
	if patch.CustomerCode != nil {
		code := strings.TrimSpace(*patch.CustomerCode)
		// 顧客コードは模擬店だけ（13-FR-30）。空にするのはどの種類でもよい
		if code != "" && p.Kind != domain.KindShop {
			return nil, domain.ErrInvalidInput
		}
		p.CustomerCode = code
	}
	if patch.Extra != nil {
		if err := s.checkExtra(ctx, p.FiscalYearID, p.Kind, patch.Extra); err != nil {
			return nil, err
		}
		p.Extra = patch.Extra
	}
	// 追加項目を変えたときは、保存と同じトランザクションで提出の追従を出す（フォームの条件が変わりうる。11-FR-13）
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.SaveParticipationAttrs(ctx, p, expectedVersion, s.Now()); err != nil {
			return err
		}
		if patch.Extra == nil || s.Events == nil {
			return nil
		}
		return s.Events.Publish(ctx, TopicParticipationExtraChanged, id, map[string]any{"participationId": id})
	})
	if err != nil {
		return nil, err
	}
	p.Version = expectedVersion + 1
	return p, nil
}

// checkExtra は追加項目が、年度・種類の定義に合うかを見る。定義がなければ、オブジェクトであることだけ確かめる。
func (s *Service) checkExtra(ctx context.Context, yearID uuid.UUID, kind domain.Kind, raw json.RawMessage) error {
	var inst any
	if err := json.Unmarshal(raw, &inst); err != nil {
		return domain.ErrInvalidInput
	}
	if _, ok := inst.(map[string]any); !ok {
		return domain.ErrInvalidInput
	}
	def, err := s.Store.ExtraSchema(ctx, yearID, kind)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	sch, err := compileExtraSchema(def.Schema)
	if err != nil {
		return err
	}
	err = sch.Validate(inst)
	if err == nil {
		return nil
	}
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return err
	}
	ee := &ExtraError{}
	collectExtraErrors(ve, &ee.Fields)
	return ee
}

// ExtraDefinition は年度・種類の追加項目の定義。Schema は JSON Schema 2020-12、UISchema は画面の定義（フォームの uiSchema と同じ形）。
type ExtraDefinition struct {
	Schema   json.RawMessage
	UISchema json.RawMessage
}

// SetExtraSchema は年度・種類の追加項目の定義を置き換える（管理者。10-FR-21）。
// 定義は JSON Schema 2020-12 として正しいものだけ受ける。正しくなければ domain.ErrInvalidSchema。
// ファイルの項目（format: file-ref）は、置き場所の参照の仕組みがないので受けない（ErrInvalidSchema）。
func (s *Service) SetExtraSchema(ctx context.Context, yearID uuid.UUID, kind domain.Kind, def ExtraDefinition) error {
	if !domain.ValidKind(string(kind)) {
		return domain.ErrInvalidInput
	}
	if ok, err := s.Store.FiscalYearExists(ctx, yearID); err != nil {
		return err
	} else if !ok {
		return domain.ErrNotFound
	}
	if err := checkDefinition(def); err != nil {
		return err
	}
	return s.Store.SaveExtraSchema(ctx, yearID, kind, def, s.Now())
}

// GetExtraSchema は年度・種類の追加項目の定義を返す。設定がなければ、項目も画面も {}（何でも受ける）。
func (s *Service) GetExtraSchema(ctx context.Context, yearID uuid.UUID, kind domain.Kind) (ExtraDefinition, error) {
	def, err := s.Store.ExtraSchema(ctx, yearID, kind)
	if errors.Is(err, domain.ErrNotFound) {
		return ExtraDefinition{Schema: json.RawMessage("{}"), UISchema: json.RawMessage("{}")}, nil
	}
	return def, err
}

// compileExtraSchema は定義を JSON Schema として読む。正しくなければ domain.ErrInvalidSchema を含むエラー。
func compileExtraSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrInvalidSchema, err)
	}
	if _, ok := doc.(map[string]any); !ok {
		return nil, domain.ErrInvalidSchema
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("extra.json", doc); err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrInvalidSchema, err)
	}
	sch, err := c.Compile("extra.json")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrInvalidSchema, err)
	}
	return sch, nil
}

// collectExtraErrors は入れ子のエラーの葉を、項目ごとのエラーに集める。
func collectExtraErrors(ve *jsonschema.ValidationError, out *[]ExtraFieldError) {
	if len(ve.Causes) == 0 {
		*out = append(*out, ExtraFieldError{
			Pointer: extraPointer(ve.InstanceLocation),
			Message: "does not satisfy " + strings.Join(ve.ErrorKind.KeywordPath(), "/"),
		})
		return
	}
	for _, c := range ve.Causes {
		collectExtraErrors(c, out)
	}
}

// extraPointer は項目の場所（トークンの列）を JSON Pointer（RFC 6901）にする。
func extraPointer(tokens []string) string {
	var sb strings.Builder
	for _, t := range tokens {
		sb.WriteByte('/')
		sb.WriteString(strings.NewReplacer("~", "~0", "/", "~1").Replace(t))
	}
	return sb.String()
}
