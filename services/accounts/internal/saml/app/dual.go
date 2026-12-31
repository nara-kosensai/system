package app

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
	"github.com/fumikun/hr/services/accounts/internal/saml/port"
)

// DualAction は承認された申請（identity の二者承認）。承認の操作は ApplyDual で行う。
type DualAction struct {
	ID          uuid.UUID
	Action      string
	Data        []byte
	RequestedBy uuid.UUID
}

// keyActivateRequest は鍵の切り替えの申請の中身。承認の時点で、申請したときの準備中の鍵と同じかを確かめる。
type keyActivateRequest struct {
	KeyID uuid.UUID `json:"keyId"`
}

// ApplyDual は承認された申請の操作を行う（承認と同じトランザクション。08-FR-42）。
// 申請した人と承認した人は別（identity が確かめる）。操作の記録には承認の番号（dual）を残す。
func (s *Service) ApplyDual(ctx context.Context, c port.Caller, d DualAction) error {
	switch d.Action {
	case domain.ActionSPCreate:
		var r spRequest
		if err := json.Unmarshal(d.Data, &r); err != nil {
			return fmt.Errorf("saml: bad sp request: %w", err)
		}
		return s.createSP(ctx, c, r.SPInput, d.ID)
	case domain.ActionSPUpdate:
		var r spRequest
		if err := json.Unmarshal(d.Data, &r); err != nil {
			return fmt.Errorf("saml: bad sp request: %w", err)
		}
		if r.SPID == nil {
			return bad("sp update without spId", nil)
		}
		return s.updateSP(ctx, c, *r.SPID, r.SPInput, d.ID)
	case domain.ActionKeyActivate:
		var r keyActivateRequest
		if err := json.Unmarshal(d.Data, &r); err != nil {
			return fmt.Errorf("saml: bad key request: %w", err)
		}
		return s.activateKey(ctx, c, r.KeyID, d.ID)
	}
	return fmt.Errorf("%w: unknown action %s", ErrBadRequest, d.Action)
}
