package app

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// SalesNotice は販売届（SPEC-11）の承認済みの本文を読む port（21-FR-76）。
// 販売届の様式は決まっていないので、本文の中の配列を、要求で指定したパスとキーで読む。
// 承認済みの提出がなければ domain.ErrNotFound を返す。
type SalesNotice interface {
	ApprovedData(ctx context.Context, participation, requirement uuid.UUID) (json.RawMessage, error)
	// ApprovedForms は参加の承認済みの販売届の要件（名前と様式の項目）を返す（21-FR-76。一覧で選ぶため）
	ApprovedForms(ctx context.Context, participation uuid.UUID) ([]NoticeForm, error)
}

// NoticeImport は販売届から商品を取り込む要求。Field は本文の中の配列へのパス（. で区切る。例: products・form.items）。
// NameKey と PriceKey は配列の1件の中の商品名と価格のキー。
type NoticeImport struct {
	RequirementID uuid.UUID
	Field         string
	NameKey       string
	PriceKey      string
}

// NoticeSkip は取り込まなかった1件と理由。
type NoticeSkip struct {
	Name   string
	Reason string
}

// NoticeImportResult は取り込みの結果。
type NoticeImportResult struct {
	Created []Product
	Skipped []NoticeSkip
}

// maxNoticeItems は1回に読む品目の上限。
const maxNoticeItems = 200

// noticeRow は販売届の1件。err が空でなければ取り込まない。
type noticeRow struct {
	name  string
	price int
	err   string
}

// ImportSalesNotice は承認済みの販売届の商品と価格を、店舗の商品として取り込む（店長・委員会。21-FR-76）。
// 同じ名前の商品が既にあるもの、同じ名前が届けの中で二度出るものは取り込まず、理由を返す。
// 価格の固定（LockPrices）は既存の商品の価格を守るためのもの。取り込みは新しい商品だけを足すので、
// 固定があっても届けの価格はそのまま使う（承認された価格）。商品の追加の固定（LockProducts）は CreateProduct と同じく守る。
func (s *Service) ImportSalesNotice(ctx context.Context, a Actor, shop uuid.UUID, in NoticeImport) (*NoticeImportResult, error) {
	if in.RequirementID == uuid.Nil || in.Field == "" || in.NameKey == "" || in.PriceKey == "" || s.Notice == nil {
		return nil, domain.ErrInvalid
	}
	var out *NoticeImportResult
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		acc, err := s.lockedShop(ctx, a, shop, domain.LockProducts)
		if err != nil {
			return err
		}
		sh, err := s.Store.Shop(ctx, shop)
		if err != nil {
			return err
		}
		if sh.ParticipationID == nil {
			return domain.ErrInvalid // 参加に結びついていない店舗には販売届がない
		}
		data, err := s.Notice.ApprovedData(ctx, *sh.ParticipationID, in.RequirementID)
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrNoNotice
		}
		if err != nil {
			return err
		}
		rows, err := noticeRows(data, in.Field, in.NameKey, in.PriceKey)
		if err != nil {
			return err
		}
		existing, err := s.Store.Products(ctx, shop)
		if err != nil {
			return err
		}
		taken := map[string]bool{}
		sort := nextSort(existing)
		for _, p := range existing {
			taken[p.Name] = true
		}
		now := s.Clock.Now()
		res := &NoticeImportResult{Created: []Product{}, Skipped: []NoticeSkip{}}
		for i, r := range rows {
			if r.err != "" {
				res.Skipped = append(res.Skipped, NoticeSkip{Name: r.name, Reason: r.err})
				continue
			}
			if taken[r.name] {
				res.Skipped = append(res.Skipped, NoticeSkip{Name: r.name, Reason: "a product with this name already exists"})
				continue
			}
			taken[r.name] = true
			p := Product{ID: s.IDs.New(), ShopID: shop, Name: r.name, Price: r.price, Sort: sort + i,
				NeedsKitchen: true, Mobile: true, Visible: true, Version: 1, UpdatedAt: now}
			if err := s.Store.InsertProduct(ctx, p); err != nil {
				return err
			}
			res.Created = append(res.Created, p)
		}
		// 操作履歴には取り込みの要約を残す。価格の固定の有無も残す（固定の中でも届けの価格は使う）
		changes := withRemote(map[string]any{"requirement": in.RequirementID.String(), "created": len(res.Created),
			"skipped": len(res.Skipped), "pricesLocked": sh.Locked.Has(domain.LockPrices)}, acc)
		if err := s.record(ctx, a, "pos.product.import", "pos_shop", shop.String(), changes); err != nil {
			return err
		}
		if len(res.Created) > 0 {
			if err := s.publish(ctx, shop, "catalog", nil); err != nil {
				return err
			}
		}
		out = res
		return nil
	})
	return out, err
}

// noticeRows は届けの本文から、path の配列の各件の商品名と価格を読む。
// 配列がなければ ErrInvalid。件ごとの不備は err に理由を入れて返す（取り込まずに報告する）。
func noticeRows(data json.RawMessage, field, nameKey, priceKey string) ([]noticeRow, error) {
	raw := data
	for _, k := range strings.Split(field, ".") {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, domain.ErrInvalid
		}
		next, ok := obj[k]
		if !ok {
			return nil, domain.ErrInvalid
		}
		raw = next
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || len(items) > maxNoticeItems {
		return nil, domain.ErrInvalid
	}
	out := make([]noticeRow, 0, len(items))
	for _, it := range items {
		var name string
		if err := json.Unmarshal(it[nameKey], &name); err != nil || it[nameKey] == nil {
			out = append(out, noticeRow{err: "name is missing"})
			continue
		}
		r := noticeRow{name: name}
		n, err := domain.NormalizeName(name, 40)
		if err != nil {
			r.err = "name is empty or longer than 40 characters"
			out = append(out, r)
			continue
		}
		r.name = n
		price, ok := noticePrice(it[priceKey])
		if !ok {
			r.err = "price is not a whole number"
		} else if domain.CheckPrice(price) != nil {
			r.err = "price is out of range"
		}
		r.price = price
		out = append(out, r)
	}
	return out, nil
}

// noticePrice は価格（JSON の整数、または整数の文字列）を読む。
func noticePrice(raw json.RawMessage) (int, bool) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, false
	}
	switch x := v.(type) {
	case float64:
		if x != math.Trunc(x) || math.Abs(x) > 1e9 {
			return 0, false
		}
		return int(x), true
	case string:
		var n json.Number = json.Number(strings.TrimSpace(x))
		f, err := n.Float64()
		if err != nil || f != math.Trunc(f) || math.Abs(f) > 1e9 {
			return 0, false
		}
		return int(f), true
	}
	return 0, false
}
