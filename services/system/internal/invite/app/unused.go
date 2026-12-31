package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	"github.com/fumikun/hr/services/system/internal/invite/domain"
)

// 招待コードを一度も使っていない人の一括削除（10-FR-54）。システムの管理者だけ。
// 使ったことがあるかは person.invite_code_used_at で見る（招待コード・廃止した参加コードと、以前の招待URL・招待メール）。

var (
	// ErrNotUnused は、対象でない人（コードを使った・管理者・退会した・いない）。一覧を開いたあとに変わったときも、これになる。
	ErrNotUnused = errors.New("invite: the person is not in the unused list")
	// ErrSoleRepresentative は、団体のただ一人の代表者。先に別の代表者を決める（10-FR-53）。
	ErrSoleRepresentative = errors.New("invite: the person is the only representative")
	// ErrHasRecords は、提出・審査などの記録があって消せない人。
	ErrHasRecords = errors.New("invite: the person has records that must be kept")
)

// MaxDeleteUnused は一度に消せる人数。
const MaxDeleteUnused = 500

// UnusedPerson は、一度もコードを使っていない人。
type UnusedPerson struct {
	ID          uuid.UUID
	DisplayName string // PII
	Email       string // PII
	Affiliation string
	// Belongs は今の年度の部門と団体の名前（消してよい人かを見分けるため）
	Belongs []string
	// SoleRepresentative は、ほかに代表者のいない団体の代表者か（消せない）
	SoleRepresentative bool
}

// SkippedPerson は消さなかった人と理由（not-unused・representative-required・has-records）。
type SkippedPerson struct {
	ID     uuid.UUID
	Reason string
}

// ListUnused は、招待コードを一度も使っていない人の一覧。自分と管理者は入れない。
func (s *Service) ListUnused(ctx context.Context, pr *port.Principal) ([]UnusedPerson, error) {
	if pr == nil || !pr.IsAdmin {
		return nil, domain.ErrNotAllowed
	}
	return s.Store.Unused(ctx, uuid.UUID(pr.PersonID))
}

// DeleteUnused は選んだ人を消す。1人ずつ別の取引で行い、消せない人は飛ばして理由を返す。
func (s *Service) DeleteUnused(ctx context.Context, pr *port.Principal, ids []uuid.UUID, m port.Meta) (deleted int, skipped []SkippedPerson, err error) {
	if pr == nil || !pr.IsAdmin {
		return 0, nil, domain.ErrNotAllowed
	}
	if len(ids) == 0 || len(ids) > MaxDeleteUnused {
		return 0, nil, domain.ErrInvalid
	}
	for _, id := range ids {
		err := s.deleteUnused(ctx, pr, id, m)
		switch {
		case err == nil:
			deleted++
		case errors.Is(err, ErrNotUnused):
			skipped = append(skipped, SkippedPerson{ID: id, Reason: "not-unused"})
		case errors.Is(err, ErrSoleRepresentative):
			skipped = append(skipped, SkippedPerson{ID: id, Reason: "representative-required"})
		case errors.Is(err, ErrHasRecords):
			skipped = append(skipped, SkippedPerson{ID: id, Reason: "has-records"})
		default:
			return deleted, skipped, err
		}
	}
	return deleted, skipped, nil
}

func (s *Service) deleteUnused(ctx context.Context, pr *port.Principal, id uuid.UUID, m port.Meta) error {
	if id == uuid.UUID(pr.PersonID) {
		return ErrNotUnused
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		p, err := s.Store.DeleteUnused(ctx, id)
		if err != nil {
			return err
		}
		if s.Audit == nil {
			return nil
		}
		return s.Audit.Record(ctx, auditport.Event{Action: "user.delete", ResourceKind: "person", ResourceID: id.String(), Result: "success",
			ActorPersonID: uuid.UUID(pr.PersonID), RequestID: m.RequestID, IP: m.IP,
			Changes: map[string]any{"reason": "invite-code-unused", "before": map[string]any{"name": p.DisplayName, "email": p.Email}, "after": nil}})
	})
}
