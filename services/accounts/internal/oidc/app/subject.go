package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// Subject は、クライアントに出す sub を決める（06-FR-11）。
// 内部のアプリ（first_party で public）は人の UUID。それ以外は、セクター（部門）ごとの仮名:
// base64url(HMAC-SHA256(key, sector_id || 人の UUID))。同じ人でも、セクターが違えば sub は違う。
func (s *Service) Subject(ctx context.Context, cl domain.Client, person uuid.UUID) (string, error) {
	if cl.PublicSubject() {
		return person.String(), nil
	}
	key, err := s.pairwiseKey(ctx)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(cl.SectorID))
	m.Write([]byte(person.String()))
	return b64(m.Sum(nil)), nil
}

// pairwiseKey は sub の HMAC の鍵を開く。なければ一度だけ作って封じて置く（ENC_KEYS_OIDC。PurposeOIDC）。
// 鍵は回さない: 回すと、すべての仮名の sub が変わってしまう（06-FR-11）。
func (s *Service) pairwiseKey(ctx context.Context) ([]byte, error) {
	if !s.Ready() {
		return nil, ErrUnavailable
	}
	sealed, err := s.Store.PairwiseKey(ctx)
	if IsNotFound(err) {
		raw := make([]byte, 32)
		if _, err = rand.Read(raw); err != nil {
			return nil, err
		}
		var enc []byte
		if enc, err = s.Env.Seal(ctx, crypto.PurposeOIDC, raw); err != nil {
			return nil, err
		}
		// 同時に作られたときは、先に入ったものを使う（InsertPairwiseKey は既にあれば何もしない）
		if err = s.Store.InsertPairwiseKey(ctx, enc, s.now()); err != nil {
			return nil, err
		}
		sealed, err = s.Store.PairwiseKey(ctx)
	}
	if err != nil {
		return nil, err
	}
	return s.Env.Open(ctx, crypto.PurposeOIDC, sealed)
}
