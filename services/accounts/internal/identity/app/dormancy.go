package app

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// dormancyListMax は応答に並べる人の数の上限（件数は全部数える）
const dormancyListMax = 500

// DormancyResult は年度末の休眠の結果（03-FR-72）。Count は対象の全部の数で、People は先頭の一部。
type DormancyResult struct {
	Count  int
	People []DormancyTarget
}

// PutRetained は KOS が送った「次の年度もまだ使う」人の一覧を、全体で置き換える（03-FR-72）。
//
// Kosensai ID は所属（年度のスタッフ・参加の所属）を持たないので、その判断は KOS がして、一覧で渡す。
// 空の一覧は受けない（全員が休眠の対象になるため）。作られた時刻が今の一覧より古ければ、置き換えない（ErrRetainedOlder）。
func (s *Service) PutRetained(ctx context.Context, client string, generatedAt time.Time, ids []uuid.UUID, m Meta) error {
	now := s.Clock.Now()
	if len(ids) == 0 || generatedAt.IsZero() || generatedAt.After(now.Add(domain.RetainedFutureSkew)) {
		return domain.ErrRetainedInvalid
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	uniq := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
		}
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		cur, ok, err := s.Store.RetainedGeneratedAt(ctx)
		if err != nil {
			return err
		}
		if ok && generatedAt.Before(cur) {
			return domain.ErrRetainedOlder
		}
		if err := s.Store.ReplaceRetained(ctx, uniq, generatedAt, now); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.retained.replace", "retained", "", "success", "",
			map[string]any{"client": client, "count": len(uniq)})
	})
}

// Dormancy は、年度（year）の休眠の対象を決めて、dryRun でなければ休眠にする（03-FR-72）。
//
// 対象は、有効な・管理者でない・招待を待っていない人のうち、KOS が送った今の一覧にない人。
// 今の一覧がない、または RetainedMaxAge より古いときは、何も変えずに ErrRetainedStale を返す（古い一覧で休眠にしない）。
// 休眠にした人のセッションは失効させる。dryRun のときは何も書かない（操作の記録も残さない）。
// 休眠の後に戻っても、自動では有効にしない（有効にするのは管理者の操作だけ）。
func (s *Service) Dormancy(ctx context.Context, pr *port.Principal, year int, dryRun bool, m Meta) (*DormancyResult, error) {
	if pr == nil || !pr.IsAdmin {
		return nil, domain.ErrNotAllowed
	}
	if year < 2000 || year > 9999 {
		return nil, domain.ErrInvalid
	}
	now := s.Clock.Now()
	if dryRun {
		if err := s.checkRetained(ctx, now); err != nil {
			return nil, err
		}
		targets, err := s.Store.DormancyTargets(ctx, now)
		if err != nil {
			return nil, err
		}
		return dormancyResult(targets), nil
	}
	var out *DormancyResult
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		// 一覧の鮮度は、ここで決める（一覧を置き換える PUT とは、行の錠で順番が決まる）
		if err := s.checkRetained(ctx, now); err != nil {
			return err
		}
		// 名前を出すために、先に対象を読む。休眠にするのは、同じ条件でもう一度決めた人（MarkDormant）
		targets, err := s.Store.DormancyTargets(ctx, now)
		if err != nil {
			return err
		}
		ids, err := s.Store.MarkDormant(ctx, now)
		if err != nil {
			return err
		}
		marked := make(map[uuid.UUID]bool, len(ids))
		for _, id := range ids {
			marked[id] = true
			if err := s.publishLifecycle(ctx, id, "dormant"); err != nil {
				return err
			}
			if _, err := s.Store.RevokeAllSessions(ctx, id, now); err != nil {
				return err
			}
			if err := s.publishEnded(ctx, id, nil, "dormant"); err != nil {
				return err
			}
		}
		var done []DormancyTarget
		for _, t := range targets {
			if marked[t.PersonID] {
				done = append(done, t)
			}
		}
		if err := s.audit(ctx, pr, m, "identity.person.dormancy", "dormancy", strconv.Itoa(year), "success", "",
			map[string]any{"count": len(ids)}); err != nil {
			return err
		}
		out = dormancyResult(done)
		out.Count = len(ids)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// checkRetained は、休眠に使う一覧が新しいかを確かめる。古いか、なければ警告を残して ErrRetainedStale を返す。
func (s *Service) checkRetained(ctx context.Context, now time.Time) error {
	at, ok, err := s.Store.RetainedGeneratedAt(ctx)
	if err != nil {
		return err
	}
	if ok && now.Sub(at) <= domain.RetainedMaxAge {
		return nil
	}
	if s.Log != nil {
		s.Log.WarnContext(ctx, "identity: 休眠を行わない（KOS の一覧がない、または古い）", "present", ok,
			"generated_at", at, "max_age", domain.RetainedMaxAge.String())
	}
	return domain.ErrRetainedStale
}

// dormancyResult は、対象の一覧から応答を作る（先頭 dormancyListMax 人）。
func dormancyResult(targets []DormancyTarget) *DormancyResult {
	n := min(len(targets), dormancyListMax)
	return &DormancyResult{Count: len(targets), People: targets[:n]}
}
