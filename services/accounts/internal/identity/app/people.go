package app

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// PersonHit は人を探した結果の1件（管理者の画面で選ぶための、名前とメールだけ）。
type PersonHit struct {
	ID    uuid.UUID
	Name  string
	Email string
}

// searchLimit は一度に返す人の数。
const searchLimit = 20

// SearchPeople は名前かメールに q を含む人を探す（管理者だけ）。退会した人は出さない。
func (s *Service) SearchPeople(ctx context.Context, pr *port.Principal, q string) ([]PersonHit, error) {
	if pr == nil || !pr.IsAdmin {
		return nil, domain.ErrNotAllowed
	}
	q = strings.TrimSpace(q)
	if n := len([]rune(q)); n < 2 || n > 100 {
		return nil, domain.ErrSearchQuery
	}
	return s.Store.SearchPeople(ctx, q, searchLimit)
}

// personName は二者承認の申請の対象の人の名前を引く（見つからなければ空）。
func (s *Service) personName(ctx context.Context, id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	p, err := s.Store.PersonByID(ctx, id)
	if err != nil || p == nil {
		return ""
	}
	return p.DisplayName
}
