package app

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// ParticipationExtraView は参加の追加項目の画面（10-FR-21）。定義と、今の答えと、参加の版。
type ParticipationExtraView struct {
	Participation *Participation
	Definition    ExtraDefinition
}

// ParticipationExtra は参加の追加項目の定義と答えを返す。見てよいかは呼ぶ側（participation:read）で確かめる。
func (s *Service) ParticipationExtra(ctx context.Context, id uuid.UUID) (ParticipationExtraView, error) {
	p, err := s.Store.Participation(ctx, id)
	if err != nil {
		return ParticipationExtraView{}, err
	}
	def, err := s.GetExtraSchema(ctx, p.FiscalYearID, p.Kind)
	if err != nil {
		return ParticipationExtraView{}, err
	}
	return ParticipationExtraView{Participation: p, Definition: def}, nil
}

// SaveParticipationExtra は参加の追加項目の答えを書く（10-FR-21）。答えるのは呼ぶ側（participation:answer）で確かめる。
//
//   - expectedVersion は読んだときの版。違えば domain.ErrConflict（412）
//   - 定義にない項目は捨てる。委員会だけが書ける項目（x-editableBy が reviewer）は、代表者（staffSide が偽）のときは変えられず、今の値を残す
//   - 検証は、代表者なら委員会だけの項目を required から外し、委員会なら required を全部外した定義で行う（書きかけでも保存できる）
//   - 保存と同じトランザクションで、提出の追従のイベントを出す（フォームの対象の条件が変わりうる。11-FR-13）
//
// 保存した答えのキー（定義にある項目の名前の並び）を返す。値は返さない。
func (s *Service) SaveParticipationExtra(ctx context.Context, id uuid.UUID, expectedVersion int, data json.RawMessage, staffSide bool) (*Participation, []string, error) {
	p, err := s.Store.Participation(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if p.Version != expectedVersion {
		return nil, nil, domain.ErrConflict
	}
	var in map[string]any
	if err := json.Unmarshal(data, &in); err != nil || in == nil {
		return nil, nil, domain.ErrInvalidInput
	}
	def, err := s.GetExtraSchema(ctx, p.FiscalYearID, p.Kind)
	if err != nil {
		return nil, nil, err
	}
	doc, err := schemaObject(def.Schema)
	if err != nil {
		return nil, nil, err
	}
	props, _ := doc["properties"].(map[string]any)
	reviewerOnly := map[string]bool{}
	for k, v := range props {
		if pm, ok := v.(map[string]any); ok && pm["x-editableBy"] == "reviewer" {
			reviewerOnly[k] = true
		}
	}
	cur := map[string]any{}
	if len(p.Extra) > 0 {
		if err := json.Unmarshal(p.Extra, &cur); err != nil || cur == nil {
			cur = map[string]any{}
		}
	}
	// 定義にある項目だけを残す。代表者は委員会だけの項目を変えられないので、今の値を残す
	merged := map[string]any{}
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
		if reviewerOnly[k] && !staffSide {
			if v, ok := cur[k]; ok {
				merged[k] = v
			}
			continue
		}
		if v, ok := in[k]; ok {
			merged[k] = v
		}
	}
	sort.Strings(keys)
	// 検証に使う定義。代表者は委員会だけの項目を required から外し、委員会は required を全部外す
	check := make(map[string]any, len(doc))
	for k, v := range doc {
		check[k] = v
	}
	if staffSide {
		delete(check, "required")
	} else if req, ok := check["required"].([]any); ok {
		kept := []any{}
		for _, x := range req {
			if n, isStr := x.(string); isStr && reviewerOnly[n] {
				continue
			}
			kept = append(kept, x)
		}
		check["required"] = kept
	}
	raw, err := json.Marshal(check)
	if err != nil {
		return nil, nil, err
	}
	sch, err := compileExtraSchema(raw)
	if err != nil {
		return nil, nil, err
	}
	// 代表者が直せない項目（委員会だけの項目）は、定義が変わって古い値が合わなくなっていても、代表者の保存を止めない
	target := merged
	if !staffSide {
		target = make(map[string]any, len(merged))
		for k, v := range merged {
			if !reviewerOnly[k] {
				target[k] = v
			}
		}
	}
	if err := sch.Validate(target); err != nil {
		var ve *jsonschema.ValidationError
		if !errors.As(err, &ve) {
			return nil, nil, err
		}
		ee := &ExtraError{}
		collectExtraErrors(ve, &ee.Fields)
		return nil, nil, ee
	}
	saved, err := json.Marshal(merged)
	if err != nil {
		return nil, nil, err
	}
	p.Extra = saved
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.SaveParticipationAttrs(ctx, p, expectedVersion, s.Now()); err != nil {
			return err
		}
		if s.Events == nil {
			return nil
		}
		return s.Events.Publish(ctx, TopicParticipationExtraChanged, id, map[string]any{"participationId": id})
	})
	if err != nil {
		return nil, nil, err
	}
	p.Version = expectedVersion + 1
	return p, keys, nil
}

// checkDefinition は追加項目の定義（項目と画面）を確かめる。どちらもオブジェクトで、項目は JSON Schema として正しく、
// ファイルの項目（format: file-ref）を含まないこと。合わなければ domain.ErrInvalidSchema。
func checkDefinition(def ExtraDefinition) error {
	doc, err := schemaObject(def.Schema)
	if err != nil {
		return err
	}
	if _, err := schemaObject(def.UISchema); err != nil {
		return err
	}
	if _, err := compileExtraSchema(def.Schema); err != nil {
		return err
	}
	// ファイルの項目は、提出の添付のように置き場所を参照できないので、答えとしては受けない
	if hasFileItem(doc) {
		return domain.ErrInvalidSchema
	}
	return nil
}

// schemaObject は JSON をオブジェクトとして読む。オブジェクトでなければ domain.ErrInvalidSchema。
func schemaObject(raw json.RawMessage) (map[string]any, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, domain.ErrInvalidSchema
	}
	return m, nil
}

// hasFileItem は定義のどこかに、ファイルの項目（format が file-ref）があるかを返す。
func hasFileItem(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		if f, ok := x["format"].(string); ok && f == "file-ref" {
			return true
		}
		for _, c := range x {
			if hasFileItem(c) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if hasFileItem(c) {
				return true
			}
		}
	}
	return false
}
