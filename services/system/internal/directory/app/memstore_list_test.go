package app

import (
	"context"

	"github.com/google/uuid"
)

// 一覧の用の店（テストの memStore は一覧を使わない）
func (m *memStore) Organizations(_ context.Context) ([]Organization, error) { return nil, nil }

func (m *memStore) YearParticipations(_ context.Context, _ uuid.UUID) ([]ParticipationListItem, error) {
	return nil, nil
}

func (m *memStore) AdvisorPeople(_ context.Context, _ uuid.UUID) ([]AdvisorPerson, error) {
	return nil, nil
}
