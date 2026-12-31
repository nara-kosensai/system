package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// ListShops は a が担当の店舗を返す。委員会なら全店舗（21-FR-70）。
func (s *Service) ListShops(ctx context.Context, a Actor) ([]Shop, error) {
	return s.Store.Shops(ctx, a.Person, a.Committee)
}

// GetShop は店舗を返す。
func (s *Service) GetShop(ctx context.Context, a Actor, id uuid.UUID) (*Shop, error) {
	acc, err := s.access(ctx, a, id)
	if err != nil {
		return nil, err
	}
	sh, err := s.Store.Shop(ctx, id)
	if err != nil {
		return nil, err
	}
	sh.MyRole = acc.Role
	return sh, nil
}

// NewShop は店舗の作成の入力。
type NewShop struct {
	Code            string
	Name            string
	Place           *string
	ParticipationID *uuid.UUID
}

// CreateShop は店舗を作る（委員会だけ。21-FR-75）。
func (s *Service) CreateShop(ctx context.Context, a Actor, in NewShop) (*Shop, error) {
	if !a.Committee {
		return nil, domain.ErrForbidden
	}
	code, err := domain.NormalizeCode(in.Code)
	if err != nil {
		return nil, err
	}
	name, err := domain.NormalizeName(in.Name, 40)
	if err != nil {
		return nil, err
	}
	place, err := optName(in.Place, 40)
	if err != nil {
		return nil, err
	}
	now := s.Clock.Now()
	sh := Shop{ID: s.IDs.New(), ParticipationID: in.ParticipationID, Code: code, Name: name, Place: place,
		Status: domain.ShopPreparing, Settings: DefaultSettings, Locked: domain.Locks{}, Version: 1, CreatedAt: now, UpdatedAt: now}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.InsertShop(ctx, sh); err != nil {
			return err
		}
		return s.record(ctx, a, "pos.shop.create", "pos_shop", sh.ID.String(), map[string]any{"code": code})
	})
	if err != nil {
		return nil, err
	}
	return &sh, nil
}

// ShopPatch は店舗の設定の変更。nil の項目は変えない。
type ShopPatch struct {
	Code             *string // 委員会だけ
	Name             *string
	Place            *string
	Status           *domain.ShopStatus
	MobileEnabled    *bool
	MobileQueueLimit *int // 0 は上限なし
	Settings         *Settings
	Locked           *domain.Locks // 委員会だけ（21-FR-72）
}

// UpdateShop は店舗の設定を変える（店長・委員会）。version が違えば ErrConflict。
func (s *Service) UpdateShop(ctx context.Context, a Actor, id uuid.UUID, version int, p ShopPatch) (*Shop, error) {
	var out *Shop
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		acc, err := s.need(ctx, a, id, canManage)
		if err != nil {
			return err
		}
		sh, err := s.Store.ShopForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if sh.Version != version {
			return domain.ErrConflict
		}
		changed := map[string]any{}
		if p.Code != nil {
			if !acc.Committee {
				return domain.ErrForbidden
			}
			c, err := domain.NormalizeCode(*p.Code)
			if err != nil {
				return err
			}
			sh.Code, changed["code"] = c, c
		}
		if p.Name != nil {
			n, err := domain.NormalizeName(*p.Name, 40)
			if err != nil {
				return err
			}
			sh.Name, changed["name"] = n, true
		}
		if p.Place != nil {
			pl, err := optName(p.Place, 40)
			if err != nil {
				return err
			}
			sh.Place, changed["place"] = pl, true
		}
		if p.Status != nil {
			if !p.Status.Valid() {
				return domain.ErrInvalid
			}
			sh.Status, changed["status"] = *p.Status, string(*p.Status)
		}
		if p.MobileEnabled != nil || p.MobileQueueLimit != nil {
			if err := acc.CheckLock(sh.Locked, domain.LockMobile); err != nil {
				return err
			}
		}
		if p.MobileEnabled != nil {
			sh.MobileEnabled, changed["mobileEnabled"] = *p.MobileEnabled, *p.MobileEnabled
		}
		if p.MobileQueueLimit != nil {
			switch v := *p.MobileQueueLimit; {
			case v < 0 || v > 999:
				return domain.ErrInvalid
			case v == 0:
				sh.MobileQueueLimit = nil
			default:
				sh.MobileQueueLimit = &v
			}
			changed["mobileQueueLimit"] = *p.MobileQueueLimit
		}
		if p.Settings != nil {
			sh.Settings, changed["settings"] = *p.Settings, true
		}
		if p.Locked != nil {
			if !acc.Committee {
				return domain.ErrForbidden
			}
			// 設定の固定は重い操作。直近の再認証が要る（21-FR-92）
			if !a.StepUp {
				return domain.ErrStepUp
			}
			ls := domain.Locks{}
			for _, l := range *p.Locked {
				if !domain.ValidLock(l) {
					return domain.ErrInvalid
				}
				if !ls.Has(l) {
					ls = append(ls, l)
				}
			}
			sh.Locked, changed["locked"] = ls, ls
		}
		sh.Version++
		sh.UpdatedAt = s.Clock.Now()
		if err := s.Store.UpdateShop(ctx, *sh); err != nil {
			return err
		}
		// 委員会の遠隔の操作と固定は操作履歴に残す（SPEC-21 §8）
		action := "pos.shop.update"
		if p.Locked != nil {
			action = "pos.shop.lock"
		}
		if err := s.record(ctx, a, action, "pos_shop", id.String(), withRemote(changed, acc)); err != nil {
			return err
		}
		if err := s.publishShop(ctx, sh); err != nil {
			return err
		}
		sh.MyRole = acc.Role
		out = sh
		return nil
	})
	return out, err
}

// ListMembers は担当者の一覧（担当なら見られる）。
func (s *Service) ListMembers(ctx context.Context, a Actor, shop uuid.UUID) ([]Member, error) {
	if _, err := s.access(ctx, a, shop); err != nil {
		return nil, err
	}
	return s.Store.Members(ctx, shop)
}

// PutMember は担当者を足す・役割を変える（店長・委員会）。台帳ができるまでは手で割り当てる（21-FR-02）。
func (s *Service) PutMember(ctx context.Context, a Actor, shop, person uuid.UUID, role domain.Role) error {
	if !role.Valid() {
		return domain.ErrInvalid
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		acc, err := s.need(ctx, a, shop, canManage)
		if err != nil {
			return err
		}
		// 店長が自分を担当に下げて、店長がいなくなるのを防ぐ（委員会が直す）
		if !acc.Committee && person == a.Person && role != domain.RoleManager {
			return domain.ErrForbidden
		}
		if err := s.Store.PutMember(ctx, shop, person, role); err != nil {
			return err
		}
		return s.record(ctx, a, "pos.member.put", "pos_shop", shop.String(),
			withRemote(map[string]any{"person": person.String(), "role": string(role)}, acc))
	})
}

// DeleteMember は担当者を外す（店長・委員会）。
func (s *Service) DeleteMember(ctx context.Context, a Actor, shop, person uuid.UUID) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		acc, err := s.need(ctx, a, shop, canManage)
		if err != nil {
			return err
		}
		if !acc.Committee && person == a.Person {
			return domain.ErrForbidden
		}
		ok, err := s.Store.DeleteMember(ctx, shop, person)
		if err != nil {
			return err
		}
		if !ok {
			// 参加の所属で決まっている人は、名簿（SPEC-10）で外す（21-FR-02）
			dr, err := s.Store.DirectoryRole(ctx, shop, person)
			if err != nil {
				return err
			}
			if dr.Valid() {
				return domain.ErrDirectoryMember
			}
			return domain.ErrNotFound
		}
		return s.record(ctx, a, "pos.member.delete", "pos_shop", shop.String(),
			withRemote(map[string]any{"person": person.String()}, acc))
	})
}

// withRemote は、委員会が担当でない店舗を操作したことを記録に足す（21-FR-71）。
func withRemote(m map[string]any, acc domain.Access) map[string]any {
	if acc.Committee && !acc.Role.Valid() {
		m["remote"] = true
	}
	return m
}

func optName(p *string, max int) (*string, error) {
	if p == nil {
		return nil, nil
	}
	if *p == "" {
		return nil, nil
	}
	n, err := domain.NormalizeName(*p, max)
	if err != nil {
		return nil, err
	}
	return &n, nil
}
