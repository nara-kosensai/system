package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/identity/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// dormancyListMax は応答に並べる人の数の上限（件数は全部数える）
const dormancyListMax = 500

// DormancyResult は年度末の休眠の結果（03-FR-72）。Count は対象の全部の数で、People は先頭の一部。
type DormancyResult struct {
	Count  int
	People []DormancyTarget
}

// Dormancy は、新しい年度（fy）の休眠の対象を数える（dryRun）（03-FR-72）。
//
// 休眠にするのは KOS ではなく Kosensai ID（accounts）。KOS は PushRetained で「まだ使う」人の一覧を送り、
// accounts がその一覧にない人を休眠にする。ここで dryRun でない要求は ErrDormancyByAccounts で拒む（KOS の人の状態だけが変わるのを防ぐ）。
func (s *Service) Dormancy(ctx context.Context, pr *port.Principal, fy uuid.UUID, dryRun bool, m Meta) (*DormancyResult, error) {
	if pr == nil || !pr.IsAdmin {
		return nil, domain.ErrNotAllowed
	}
	if !dryRun {
		return nil, domain.ErrDormancyByAccounts
	}
	targets, err := s.Store.DormancyTargets(ctx, fy, s.Clock.Now())
	if err != nil {
		return nil, err
	}
	return dormancyResult(targets), nil
}

// dormancyResult は、対象の一覧から応答を作る（先頭 dormancyListMax 人）。
func dormancyResult(targets []DormancyTarget) *DormancyResult {
	n := min(len(targets), dormancyListMax)
	return &DormancyResult{Count: len(targets), People: targets[:n]}
}
