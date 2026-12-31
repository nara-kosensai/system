package authz

import (
	"context"

	"github.com/google/uuid"
)

// Resolver は、一人の人と一つの資源の関係を答える（SPEC-09 §3。導くのは adapter/out/pg）。
// 資源がなければ空の関係を返す（Check が存在を隠す）。管理者の関係は isAdmin から入れる。
type Resolver interface {
	Resolve(ctx context.Context, personID uuid.UUID, res Resource, isAdmin bool) (Relations, error)
}

type cacheKey struct {
	personID uuid.UUID
	res      Resource
	isAdmin  bool
}

type cacheCtxKey struct{}

// WithRequestCache は、一つの要求の中で関係を一度だけ引くための入れ物を ctx に入れる（09-FR-07）。
func WithRequestCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, cacheCtxKey{}, map[cacheKey]Relations{})
}

// CachedResolver は、WithRequestCache で入れた入れ物があれば、同じ人と資源の関係を一度だけ引く。
// 入れ物がなければ、そのまま Next に任せる。
type CachedResolver struct{ Next Resolver }

// Resolve は関係を返す（入れ物があればそこから）。
func (c CachedResolver) Resolve(ctx context.Context, personID uuid.UUID, res Resource, isAdmin bool) (Relations, error) {
	m, _ := ctx.Value(cacheCtxKey{}).(map[cacheKey]Relations)
	k := cacheKey{personID, res, isAdmin}
	if m != nil {
		if rels, ok := m[k]; ok {
			return rels, nil
		}
	}
	rels, err := c.Next.Resolve(ctx, personID, res, isAdmin)
	if err != nil {
		return nil, err
	}
	if m != nil {
		m[k] = rels
	}
	return rels, nil
}
