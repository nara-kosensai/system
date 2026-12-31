package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
	"github.com/fumikun/hr/services/accounts/internal/saml/port"
)

// SPInput は SP の登録の内容（作成・変更）。二者承認の申請の中身にも使うので、JSON の名前を持つ。
type SPInput struct {
	Name          string `json:"name"`
	EntityID      string `json:"entityId"`
	ACSURL        string `json:"acsUrl"`
	NameIDFormat  string `json:"nameIdFormat"`
	SignResponse  bool   `json:"signResponse"`
	SignAssertion bool   `json:"signAssertion"`
	SPCertPEM     string `json:"spCertPem,omitempty"`
	Disabled      bool   `json:"disabled"`
}

// spRequest は SP の申請の中身（二者承認の data）。変更のときは SPID を入れる。
type spRequest struct {
	SPID *uuid.UUID `json:"spId,omitempty"`
	SPInput
}

// ListSPs は SP の一覧。
func (s *Service) ListSPs(ctx context.Context) ([]SP, error) {
	return s.Store.SPs(ctx)
}

// GetSP は SP を1件返す。
func (s *Service) GetSP(ctx context.Context, id uuid.UUID) (SP, error) {
	sp, err := s.Store.SP(ctx, id)
	if err != nil {
		return SP{}, err
	}
	if sp == nil {
		return SP{}, ErrNotFound
	}
	return *sp, nil
}

// RequestCreateSP は SP の登録を申請する（08-FR-42）。内容は申請のときに確かめ、承認したら登録する。
// 承認は申請した人以外の管理者が行う（identity の二者承認）。
func (s *Service) RequestCreateSP(ctx context.Context, c port.Caller, in SPInput) (port.DualRequest, error) {
	now := s.now()
	sp := spFrom(s.newID(), in, now, now)
	if err := sp.Validate(); err != nil {
		return port.DualRequest{}, err
	}
	dup, err := s.Store.SPByEntityID(ctx, sp.EntityID)
	if err != nil {
		return port.DualRequest{}, err
	}
	if dup != nil {
		return port.DualRequest{}, ErrConflict
	}
	data, err := json.Marshal(spRequest{SPInput: in})
	if err != nil {
		return port.DualRequest{}, err
	}
	return s.Dual.Request(ctx, c, domain.ActionSPCreate, data)
}

// RequestUpdateSP は SP の内容の変更（無効化を含む）を申請する（08-FR-42）。
func (s *Service) RequestUpdateSP(ctx context.Context, c port.Caller, id uuid.UUID, in SPInput) (port.DualRequest, error) {
	cur, err := s.Store.SP(ctx, id)
	if err != nil {
		return port.DualRequest{}, err
	}
	if cur == nil {
		return port.DualRequest{}, ErrNotFound
	}
	next := spFrom(id, in, cur.CreatedAt, s.now())
	if err := next.Validate(); err != nil {
		return port.DualRequest{}, err
	}
	if err := s.checkEntityFree(ctx, cur, next); err != nil {
		return port.DualRequest{}, err
	}
	data, err := json.Marshal(spRequest{SPID: &id, SPInput: in})
	if err != nil {
		return port.DualRequest{}, err
	}
	return s.Dual.Request(ctx, c, domain.ActionSPUpdate, data)
}

// checkEntityFree は、entity_id を変えるときに、ほかの SP が同じ ID を使っていないかを見る。
func (s *Service) checkEntityFree(ctx context.Context, cur *SP, next SP) error {
	if next.EntityID == cur.EntityID {
		return nil
	}
	dup, err := s.Store.SPByEntityID(ctx, next.EntityID)
	if err != nil {
		return err
	}
	if dup != nil {
		return ErrConflict
	}
	return nil
}

// createSP は承認された SP の登録を行う（二者承認の操作。dual は承認の記録の番号）。
func (s *Service) createSP(ctx context.Context, c port.Caller, in SPInput, dual uuid.UUID) error {
	now := s.now()
	sp := spFrom(s.newID(), in, now, now)
	if err := sp.Validate(); err != nil {
		return err
	}
	if dup, err := s.Store.SPByEntityID(ctx, sp.EntityID); err != nil {
		return err
	} else if dup != nil {
		return ErrConflict
	}
	if err := s.Store.InsertSP(ctx, sp); err != nil {
		return err
	}
	return s.record(ctx, c, actSPCreate, "success", "", "saml_sp", sp.ID.String(), spChangesDual(sp, dual))
}

// updateSP は承認された SP の変更を行う（二者承認の操作）。
func (s *Service) updateSP(ctx context.Context, c port.Caller, id uuid.UUID, in SPInput, dual uuid.UUID) error {
	cur, err := s.Store.SP(ctx, id)
	if err != nil {
		return err
	}
	if cur == nil {
		return ErrNotFound
	}
	next := spFrom(id, in, cur.CreatedAt, s.now())
	if err := next.Validate(); err != nil {
		return err
	}
	if err := s.checkEntityFree(ctx, cur, next); err != nil {
		return err
	}
	// 無効化の時刻は、無効のままなら残す
	if next.DisabledAt != nil && cur.DisabledAt != nil {
		next.DisabledAt = cur.DisabledAt
	}
	if err := s.Store.UpdateSP(ctx, next); err != nil {
		return err
	}
	return s.record(ctx, c, actSPUpdate, "success", "", "saml_sp", id.String(), spChangesDual(next, dual))
}

// spFrom は入力から SP を作る（無効化の時刻は今）。
func spFrom(id uuid.UUID, in SPInput, created, now time.Time) SP {
	sp := SP{
		ID: id, Name: in.Name, EntityID: in.EntityID, ACSURL: in.ACSURL, NameIDFormat: in.NameIDFormat,
		SignResponse: in.SignResponse, SignAssertion: in.SignAssertion, SPCertPEM: in.SPCertPEM,
		CreatedAt: created, UpdatedAt: now,
	}
	if in.Disabled {
		t := now
		sp.DisabledAt = &t
	}
	return sp
}

// spChanges は操作履歴に残す要約（個人情報を含まない）。
func spChanges(sp SP) map[string]any {
	return map[string]any{"entity_id": sp.EntityID, "acs_url": sp.ACSURL, "sign_response": sp.SignResponse,
		"sign_assertion": sp.SignAssertion, "has_cert": sp.SPCertPEM != "", "disabled": !sp.Enabled()}
}

// spChangesDual は spChanges に、承認した申請の番号を足す。
func spChangesDual(sp SP, dual uuid.UUID) map[string]any {
	m := spChanges(sp)
	m["dual_control"] = dual.String()
	return m
}
