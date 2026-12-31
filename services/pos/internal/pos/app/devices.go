package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// 共用端末（SPEC-21 21-FR-03。段5）。レジ・キッチン・呼び出し表示に用途を限った端末で、ログインせずに使う。
// 端末は Cookie の秘密の値で見分け、店舗と用途の外の操作はできない（OpenAPI の x-pos-device と access で二重に確かめる）。

// DeviceRef は要求を送ってきた端末。
type DeviceRef struct {
	ID      uuid.UUID
	ShopID  uuid.UUID
	Purpose domain.Purpose
	Name    string
}

// Device は店舗の端末の一覧の1件。
type Device struct {
	ID         uuid.UUID
	ShopID     uuid.UUID
	Purpose    domain.Purpose
	Name       string
	CreatedBy  *uuid.UUID
	LastSeenAt *time.Time
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	CreatedAt  time.Time
}

// Pairing は端末の登録コード。
type Pairing struct {
	ID        uuid.UUID
	ShopID    uuid.UUID
	Purpose   domain.Purpose
	Name      string
	CodeHash  []byte
	CreatedBy uuid.UUID
	ExpiresAt time.Time
}

// DeviceStore は端末の永続化（Store に含める）。
type DeviceStore interface {
	// InsertPairing は登録コードを入れる。期限切れのコードは先に消す。同じコードが有効なら domain.ErrCodeTaken。
	InsertPairing(ctx context.Context, p Pairing, now time.Time) error
	// TakePairing は有効な登録コードを消して返す（1回限り）。なければ ErrNotFound。
	TakePairing(ctx context.Context, codeHash []byte, now time.Time) (*Pairing, error)
	InsertDevice(ctx context.Context, d Device, tokenHash []byte) error
	// DeviceByToken は有効な（取り消されず、期限内の）端末を返す。なければ ErrNotFound。
	DeviceByToken(ctx context.Context, tokenHash []byte, now time.Time) (*Device, error)
	TouchDevice(ctx context.Context, id uuid.UUID, at time.Time) error
	Devices(ctx context.Context, shop uuid.UUID) ([]Device, error)
	CountActiveDevices(ctx context.Context, shop uuid.UUID, now time.Time) (int, error)
	RevokeDevice(ctx context.Context, shop, id uuid.UUID, at time.Time) (bool, error)
}

// deviceTouchEvery は最後に使った時刻を書き直す間隔。
const deviceTouchEvery = time.Minute

// CreatePairing は端末の登録コード（6桁）を出す（店長・委員会）。
func (s *Service) CreatePairing(ctx context.Context, a Actor, shop uuid.UUID, purpose domain.Purpose, name string) (string, time.Time, error) {
	if !purpose.Valid() {
		return "", time.Time{}, domain.ErrInvalid
	}
	name, err := domain.NormalizeDeviceName(name)
	if err != nil {
		return "", time.Time{}, err
	}
	acc, err := s.need(ctx, a, shop, canManage)
	if err != nil {
		return "", time.Time{}, err
	}
	now := s.Clock.Now()
	n, err := s.Store.CountActiveDevices(ctx, shop, now)
	if err != nil {
		return "", time.Time{}, err
	}
	if n >= domain.MaxDevicesShop {
		return "", time.Time{}, domain.ErrTooManyOpen
	}
	exp := now.Add(domain.PairingTTL)
	for range 5 {
		code, err := pairingCode()
		if err != nil {
			return "", time.Time{}, err
		}
		err = s.Runner.Run(ctx, func(ctx context.Context) error {
			if err := s.Store.InsertPairing(ctx, Pairing{ID: s.IDs.New(), ShopID: shop, Purpose: purpose, Name: name,
				CodeHash: HashSecret("pair:" + code), CreatedBy: a.Person, ExpiresAt: exp}, now); err != nil {
				return err
			}
			return s.record(ctx, a, "pos.device.pairing", "pos_shop", shop.String(),
				withRemote(map[string]any{"purpose": string(purpose), "name": name}, acc))
		})
		if errors.Is(err, domain.ErrCodeTaken) {
			continue // ほかの有効なコードと重なった
		}
		return code, exp, err
	}
	return "", time.Time{}, errors.New("pos: could not create a registration code")
}

func pairingCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// Pair は登録コードで端末を登録し、端末の秘密の値を返す（Cookie に入れる）。コードは1回限り。
func (s *Service) Pair(ctx context.Context, ip, code string) (string, *Device, error) {
	now := s.Clock.Now()
	hits, err := s.Mobile.RateHit(ctx, "pos.pair.ip:"+ip, now.Truncate(domain.PairingTTL))
	if err != nil {
		return "", nil, err
	}
	if hits > domain.PairingAttempts {
		return "", nil, domain.ErrRateLimited
	}
	c, ok := domain.NormalizePairingCode(code)
	if !ok {
		return "", nil, domain.ErrNotFound
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	var dev *Device
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		p, err := s.Store.TakePairing(ctx, HashSecret("pair:"+c), now)
		if err != nil {
			return err
		}
		dev = &Device{ID: s.IDs.New(), ShopID: p.ShopID, Purpose: p.Purpose, Name: p.Name, CreatedBy: &p.CreatedBy,
			ExpiresAt: now.Add(domain.DeviceMaxAge), CreatedAt: now}
		if err := s.Store.InsertDevice(ctx, *dev, HashSecret("device:"+token)); err != nil {
			return err
		}
		return s.record(ctx, Actor{Person: p.CreatedBy, IP: ip}, "pos.device.pair", "pos_device", dev.ID.String(),
			map[string]any{"shop": p.ShopID.String(), "purpose": string(p.Purpose), "name": p.Name})
	})
	if err != nil {
		return "", nil, err
	}
	return token, dev, nil
}

// DeviceByToken は Cookie の値から端末を返す。期限切れ・取り消し済みなら ErrNotFound。
func (s *Service) DeviceByToken(ctx context.Context, token string) (*DeviceRef, error) {
	if token == "" || len(token) > 100 {
		return nil, domain.ErrNotFound
	}
	now := s.Clock.Now()
	d, err := s.Store.DeviceByToken(ctx, HashSecret("device:"+token), now)
	if err != nil {
		return nil, err
	}
	if d.LastSeenAt == nil || now.Sub(*d.LastSeenAt) > deviceTouchEvery {
		_ = s.Store.TouchDevice(ctx, d.ID, now)
	}
	return &DeviceRef{ID: d.ID, ShopID: d.ShopID, Purpose: d.Purpose, Name: d.Name}, nil
}

// ListDevices は店舗の端末の一覧（店長・委員会）。
func (s *Service) ListDevices(ctx context.Context, a Actor, shop uuid.UUID) ([]Device, error) {
	if _, err := s.need(ctx, a, shop, canManage); err != nil {
		return nil, err
	}
	return s.Store.Devices(ctx, shop)
}

// RevokeDevice は端末の登録を取り消す（店長・委員会）。次の要求から使えない。
func (s *Service) RevokeDevice(ctx context.Context, a Actor, shop, id uuid.UUID) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		acc, err := s.need(ctx, a, shop, canManage)
		if err != nil {
			return err
		}
		ok, err := s.Store.RevokeDevice(ctx, shop, id, s.Clock.Now())
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrNotFound
		}
		return s.record(ctx, a, "pos.device.revoke", "pos_device", id.String(), withRemote(map[string]any{"shop": shop.String()}, acc))
	})
}

// Unpair は端末が自分の登録を外す（端末の画面の「登録を外す」）。
func (s *Service) Unpair(ctx context.Context, d *DeviceRef) error {
	if d == nil {
		return domain.ErrNotFound
	}
	_, err := s.Store.RevokeDevice(ctx, d.ShopID, d.ID, s.Clock.Now())
	return err
}

// Board は呼び出し表示（21-FR-44）: 調理を待つ番号と、できあがりの番号（古い順）。
type Board struct {
	ShopName  string
	Preparing []int
	Ready     []int
}

// GetBoard は呼び出し表示の番号を返す（担当・端末）。
func (s *Service) GetBoard(ctx context.Context, a Actor, shop uuid.UUID) (*Board, error) {
	if _, err := s.access(ctx, a, shop); err != nil {
		return nil, err
	}
	sh, err := s.Store.Shop(ctx, shop)
	if err != nil {
		return nil, err
	}
	list, err := s.Store.Orders(ctx, shop, OrderFilter{View: ViewKitchen, Limit: 200})
	if err != nil {
		return nil, err
	}
	b := &Board{ShopName: sh.Name, Preparing: []int{}, Ready: []int{}}
	for _, o := range list {
		switch o.Kitchen {
		case domain.KitchenReceived, domain.KitchenCooking:
			b.Preparing = append(b.Preparing, o.Number)
		case domain.KitchenReady:
			b.Ready = append(b.Ready, o.Number)
		}
	}
	return b, nil
}
