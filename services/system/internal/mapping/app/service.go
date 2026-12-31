// Package app はマップの印のユースケース（旧 Hono の map の routes.ts と store.ts の写し）。
// 規則は domain、保存は adapter/out/pg。持ち場の存在・操作履歴・変更の通知はここで行う。
package app

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/mapping/domain"
)

// ErrNotFound は印がない。
var ErrNotFound = errors.New("mapping: marker not found")

// ErrUnknownPost は持ち場がない。
var ErrUnknownPost = errors.New("mapping: unknown post")

// Actor は操作している人（操作履歴と updated_by 用）。
type Actor struct {
	LegacyID  int
	Person    uuid.UUID
	Session   uuid.UUID
	RequestID string
}

// Store は印の保存（port）。Notify は変更を全台に知らせる（同じトランザクションで NOTIFY する）。
type Store interface {
	List(ctx context.Context) ([]domain.Marker, error)
	Get(ctx context.Context, id int) (domain.Marker, bool, error)
	Insert(ctx context.Context, in domain.Input, by int) (domain.Marker, error)
	Update(ctx context.Context, id int, in domain.Input, by int) (domain.Marker, error)
	Delete(ctx context.Context, id int) error
	PostExists(ctx context.Context, id int) (bool, error)
	Notify(ctx context.Context, op string, id int) error
}

// Service は印のユースケース。
type Service struct {
	Store  Store
	Runner tx.Runner
	Audit  auditport.Recorder
}

// List は印の一覧（id の順）。
func (s *Service) List(ctx context.Context) ([]domain.Marker, error) {
	return s.Store.List(ctx)
}

// Create は印を追加する。持ち場がなければ ErrUnknownPost。
func (s *Service) Create(ctx context.Context, actor Actor, in domain.Input) (domain.Marker, error) {
	in, err := domain.Normalize(in)
	if err != nil {
		return domain.Marker{}, err
	}
	var out domain.Marker
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.checkPost(ctx, in.PostID); err != nil {
			return err
		}
		m, err := s.Store.Insert(ctx, in, actor.LegacyID)
		if err != nil {
			return err
		}
		out = m
		if err := s.record(ctx, actor, "map.marker.create", m.ID, nil, &m); err != nil {
			return err
		}
		return s.Store.Notify(ctx, "create", m.ID)
	})
	return out, err
}

// Update は印を変える。持ち場の検査を先にし（旧 Hono と同じ順）、なければ ErrNotFound。
func (s *Service) Update(ctx context.Context, actor Actor, id int, in domain.Input) (domain.Marker, error) {
	in, err := domain.Normalize(in)
	if err != nil {
		return domain.Marker{}, err
	}
	var out domain.Marker
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.checkPost(ctx, in.PostID); err != nil {
			return err
		}
		before, ok, err := s.Store.Get(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		m, err := s.Store.Update(ctx, id, in, actor.LegacyID)
		if err != nil {
			return err
		}
		out = m
		if err := s.record(ctx, actor, "map.marker.update", id, &before, &m); err != nil {
			return err
		}
		return s.Store.Notify(ctx, "update", id)
	})
	return out, err
}

// Delete は印を消す。なければ ErrNotFound。
func (s *Service) Delete(ctx context.Context, actor Actor, id int) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		before, ok, err := s.Store.Get(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		if err := s.Store.Delete(ctx, id); err != nil {
			return err
		}
		if err := s.record(ctx, actor, "map.marker.delete", id, &before, nil); err != nil {
			return err
		}
		return s.Store.Notify(ctx, "delete", id)
	})
}

func (s *Service) checkPost(ctx context.Context, postID *int) error {
	if postID == nil {
		return nil
	}
	ok, err := s.Store.PostExists(ctx, *postID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrUnknownPost
	}
	return nil
}

// record は操作履歴を書く。before・after は旧 audit_logs と同じ形で入れる（nil は null）。
func (s *Service) record(ctx context.Context, actor Actor, action string, id int, before, after *domain.Marker) error {
	changes := map[string]any{"before": nil, "after": nil}
	if before != nil {
		changes["before"] = markerMap(*before)
	}
	if after != nil {
		changes["after"] = markerMap(*after)
	}
	return s.Audit.Record(ctx, auditport.Event{
		ActorPersonID:  actor.Person,
		ActorSessionID: actor.Session,
		Action:         action,
		ResourceKind:   "marker",
		ResourceID:     strconv.Itoa(id),
		Result:         "success",
		RequestID:      actor.RequestID,
		Changes:        changes,
	})
}

// markerMap は操作履歴に残す印の形（旧 toMarker と同じキー）。
func markerMap(m domain.Marker) map[string]any {
	return map[string]any{"id": m.ID, "kind": m.Input.Kind, "label": m.Input.Label, "lng": m.Input.Lng, "lat": m.Input.Lat,
		"buildingId": m.Input.BuildingID, "level": m.Input.Level, "color": m.Input.Color, "postId": m.Input.PostID,
		"updatedAt": m.UpdatedAt}
}
