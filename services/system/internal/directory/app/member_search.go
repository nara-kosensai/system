package app

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// MaxMemberHits は、構成員に足す人の検索で一度に返す人数。
const MaxMemberHits = 20

// MemberHit は、構成員に足す人の検索の結果（10-FR-72）。代表者に見せるので、名字だけを持つ。
type MemberHit struct {
	PersonID      uuid.UUID
	Surname       string
	AlreadyMember bool
}

// SearchMembers は、システムを使っている人から、構成員に足す人を探す（10-FR-72。認可は membership:manage）。
// 名字の先頭か、氏名・メールの全部が一致する人だけを返す。名の一部やメールの一部では探せない（見せない項目を探り当てられるため）。
func (s *Service) SearchMembers(ctx context.Context, participationID uuid.UUID, q string) ([]MemberHit, error) {
	q = strings.Join(strings.Fields(q), "")
	if q == "" || utf8.RuneCountInString(q) > 100 {
		return nil, domain.ErrInvalidInput
	}
	hits, err := s.Store.SearchActiveUsers(ctx, participationID, q, MaxMemberHits)
	if err != nil {
		return nil, err
	}
	for i := range hits {
		hits[i].Surname = domain.Surname(hits[i].Surname)
	}
	return hits, nil
}
