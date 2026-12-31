package app

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// FilterByState は審査の一覧を状態で絞る（見直し案の一覧の絞り込み）。
func FilterByState(items []ReviewItem, st domain.QueueState) []ReviewItem {
	out := make([]ReviewItem, 0, len(items))
	for _, it := range items {
		if got, ok := domain.StateOf(it.Status); ok && got == st {
			out = append(out, it)
		}
	}
	return out
}

// RevisionPair は提出の直前の改訂と今の改訂の中身。
type RevisionPair struct {
	Prev json.RawMessage
	Last json.RawMessage
}

// ChangedCounts は提出ごとに、直前の改訂から今の改訂までに変わった項目の数を返す。
// 一覧の件数分だけ問い合わせが増えないよう、提出の ID をまとめて一回で読む（改訂が一つ以下の提出は入らない）。
func (s *Service) ChangedCounts(ctx context.Context, submissionIDs []uuid.UUID) (map[uuid.UUID]int, error) {
	out := map[uuid.UUID]int{}
	if len(submissionIDs) == 0 {
		return out, nil
	}
	pairs, err := s.Store.LastTwoData(ctx, submissionIDs)
	if err != nil {
		return nil, err
	}
	for id, p := range pairs {
		changes, err := domain.Diff(p.Prev, p.Last)
		if err != nil {
			return nil, err
		}
		out[id] = len(changes)
	}
	return out, nil
}

// withChanged は一覧の行に、変わった数（ChangedCount）を入れる。問い合わせは一回だけ。
func (s *Service) withChanged(ctx context.Context, items []ReviewItem) ([]ReviewItem, error) {
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.SubmissionID)
	}
	counts, err := s.ChangedCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].ChangedCount = counts[items[i].SubmissionID]
	}
	return items, nil
}

// ChangedSinceLast は、直前の改訂から今の改訂までに変わった項目の数（再提出で変わった数）。
// 改訂が一つ以下なら 0。数えるのは、項目の差分（domain.Diff）の件数。
func (s *Service) ChangedSinceLast(ctx context.Context, submissionID uuid.UUID) (int, error) {
	revs, err := s.Store.Revisions(ctx, submissionID)
	if err != nil {
		return 0, err
	}
	if len(revs) < 2 {
		return 0, nil
	}
	changes, err := domain.Diff(revs[len(revs)-2].Data, revs[len(revs)-1].Data)
	if err != nil {
		return 0, err
	}
	return len(changes), nil
}
