package app

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/services/system/internal/accounting/domain"
)

// 財源の名前のエラー
var (
	// ErrSourceName は、任意の財源の名前が正しくないとき（空・50文字超・年度の中で重なる・既定の財源の名前と同じ）。
	// 既定の3つに名前を付けたときも、これで返す。
	ErrSourceName = errors.New("budget source name is invalid")
	// ErrSourceInUse は、動き・支出・領収書・融通の依頼が1件でもある任意の財源を消そうとしたとき。
	ErrSourceInUse = errors.New("budget source is in use")
)

// maxSourceName は任意の財源の名前の上限（文字数）
const maxSourceName = 50

// SourceInfo は財源1つの表示名。既定の3つは固定の名前、任意の財源は作ったときの名前。
type SourceInfo struct {
	Source domain.Source
	Name   string
}

// defaultSources は既定の財源と表示名（表示の順）。財源の名前はここだけに書く。
var defaultSources = []SourceInfo{
	{Source: domain.SourceCommitteeFee, Name: "委員会費"},
	{Source: domain.SourceReserve, Name: "予備費"},
	{Source: domain.SourceSponsorAid, Name: "後援会援助金"},
}

// SourceRow は年度の財源1行（既定の3つは名前が空）。
type SourceRow struct {
	Source domain.Source
	Name   string
}

// SourceList は年度の財源。既定の3つ（表示の順）に続けて、任意の財源を作った順に返す。
// 既定の財源は、まだ総額を決めていなくても出す。
func (s *Service) SourceList(ctx context.Context, fy uuid.UUID) ([]SourceInfo, error) {
	rows, err := s.Store.SourceRows(ctx, fy)
	if err != nil {
		return nil, err
	}
	out := append([]SourceInfo{}, defaultSources...)
	for _, r := range rows {
		if r.Source.Custom() {
			out = append(out, SourceInfo{Source: r.Source, Name: r.Name})
		}
	}
	return out, nil
}

// requireSource は、財源が年度の予算にあるかを確かめる（任意の財源は年度に作られていなければならない）。
// 呼ぶ人は、InTx の中で年度をロックしてから呼ぶ。
func (s *Service) requireSource(ctx context.Context, fy uuid.UUID, src domain.Source) error {
	if !src.Valid() {
		return domain.ErrInvalidSource
	}
	if !src.Custom() {
		return nil
	}
	l, err := s.Store.Ledger(ctx, fy)
	if err != nil {
		return err
	}
	return l.CheckSource(src)
}

// SourceSetting は財源1つの名前と総額（SetSources の1行）。Source が空なら、任意の財源を新しく作る。
type SourceSetting struct {
	Source domain.Source
	Name   string
	Total  int64
}

// SetSources は財源の名前と総額をまとめて決め、任意の財源を消す。1つの取引の中で行い、どれか1つでも失敗したら全部戻す。
// 既定の3つは名前を持てない。任意の財源の名前は、作るときは必要で、空・50文字超・年度の中で重なる・既定の財源の名前と同じはだめ。
// 作ったあとは、名前を省くと今の名前のまま。
// どの財源も、配った額を下回る総額は決められない。消せるのは任意の財源で、動き・支出・領収書・融通の依頼が1件もないものだけ。
func (s *Service) SetSources(ctx context.Context, a Actor, fy uuid.UUID, items []SourceSetting, remove []domain.Source) error {
	if err := s.manage(ctx, a, fy); err != nil {
		return err
	}
	// 形は、読む前に確かめる
	seen := map[domain.Source]bool{}
	for i := range items {
		it := &items[i]
		it.Name = strings.TrimSpace(it.Name)
		if it.Total < 0 {
			return domain.ErrInvalidAmount
		}
		if it.Source == "" { // 新しい任意の財源
			if it.Name == "" {
				return ErrSourceName
			}
		} else {
			if !it.Source.Valid() {
				return domain.ErrInvalidSource
			}
			if seen[it.Source] {
				return domain.ErrInvalidMovement
			}
			seen[it.Source] = true
			if !it.Source.Custom() && it.Name != "" {
				return ErrSourceName // 既定の3つに名前は付けられない
			}
		}
		if it.Name != "" && (len([]rune(it.Name)) > maxSourceName || isDefaultName(it.Name)) {
			return ErrSourceName
		}
	}
	removed := map[domain.Source]bool{}
	for _, r := range remove {
		if !r.Custom() {
			return domain.ErrInvalidSource // 既定の3つは消せない
		}
		if seen[r] || removed[r] {
			return domain.ErrInvalidMovement
		}
		removed[r] = true
	}

	var audit []map[string]any
	err := s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockYear(ctx, fy); err != nil {
			return err
		}
		rows, err := s.Store.SourceRows(ctx, fy)
		if err != nil {
			return err
		}
		have := map[domain.Source]string{}
		for _, r := range rows {
			if r.Source.Custom() {
				have[r.Source] = r.Name
			}
		}
		l, err := s.Store.Ledger(ctx, fy)
		if err != nil {
			return err
		}
		// 名前の重なりを、消すものを除いた今の名前と合わせて確かめる
		names := map[string]bool{}
		for src, name := range have {
			if !removed[src] {
				names[name] = true
			}
		}
		for _, it := range items {
			if it.Source.Custom() {
				if _, ok := have[it.Source]; !ok {
					return domain.ErrInvalidSource
				}
				delete(names, have[it.Source]) // 名前を変えるとき、古い名前は空く
			}
		}
		type write struct {
			src   domain.Source
			name  string
			total int64
		}
		var writes []write
		for _, it := range items {
			src := it.Source
			if src == "" {
				src = s.newSourceID()
			}
			name := ""
			if src.Custom() {
				name = it.Name
				if name == "" { // 名前を省いたら、今の名前のまま
					name = have[src]
				}
				if names[name] {
					return ErrSourceName
				}
				names[name] = true
			}
			l.Total[src] = it.Total
			writes = append(writes, write{src, name, it.Total})
		}
		for _, src := range remove {
			if _, ok := have[src]; !ok {
				return domain.ErrInvalidSource
			}
			used, err := s.Store.SourceUsed(ctx, fy, src)
			if err != nil {
				return err
			}
			if used {
				return ErrSourceInUse
			}
		}
		// 総額が配った額を下回らないか（変えた財源すべて）
		for _, w := range writes {
			if l.Balance(w.src, domain.UnallocatedDept) < 0 {
				return domain.ErrInsufficient
			}
		}
		// 先に消す（消した財源と同じ名前を、同じ保存で作れるように）
		for _, src := range remove {
			if err := s.Store.DeleteSource(ctx, fy, src); err != nil {
				return err
			}
		}
		now := s.now()
		for _, w := range writes {
			if err := s.Store.UpsertSource(ctx, fy, w.src, w.name, w.total, now); err != nil {
				return err
			}
			audit = append(audit, map[string]any{"source": string(w.src), "name": w.name, "totalYen": w.total})
		}
		return nil
	})
	if err != nil {
		return err
	}
	if s.Audit != nil {
		removedIDs := make([]string, 0, len(remove))
		for _, r := range remove {
			removedIDs = append(removedIDs, string(r))
		}
		return s.Audit.Record(ctx, auditport.Event{
			ActorPersonID: a.PersonID,
			Action:        "accounting.budget.sources.set",
			ResourceKind:  "accounting_source",
			ResourceID:    fy.String(),
			Result:        "success",
			Changes:       map[string]any{"fiscalYearId": fy.String(), "sources": audit, "removed": removedIDs},
		})
	}
	return nil
}

// isDefaultName は、名前が既定の財源の表示名と同じかを返す（同じ名前の任意の財源は作らせない）。
func isDefaultName(name string) bool {
	for _, d := range defaultSources {
		if d.Name == name {
			return true
		}
	}
	return false
}

// newSourceID は任意の財源の新しい id（other_ と UUID の16進数32桁）
func (s *Service) newSourceID() domain.Source {
	return domain.Source("other_" + strings.ReplaceAll(s.newID().String(), "-", ""))
}
