package app

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/google/uuid"
)

// NoticeForm は承認済みの販売届の要件の1件。Schema は様式の項目（JSON Schema）。
type NoticeForm struct {
	RequirementID uuid.UUID
	Name          string
	Schema        json.RawMessage
}

// NoticeList は様式の中の品目の配列の1つ。Path は取り込みの Field に渡す（. で区切る）。
type NoticeList struct {
	Path  string
	Label string
	Keys  []NoticeKey
}

// NoticeKey は品目の中の1つの項目。Kind は text（商品名に使う）か number（価格に使う）。
type NoticeKey struct {
	Key   string
	Label string
	Kind  string
}

// SalesNoticeForms は店舗の参加の承認済みの販売届の要件を返す（店長・委員会。21-FR-76）。
// 参加に結びついていない店舗には販売届がないので、空を返す。
func (s *Service) SalesNoticeForms(ctx context.Context, a Actor, shop uuid.UUID) ([]NoticeForm, error) {
	if _, err := s.need(ctx, a, shop, canManage); err != nil {
		return nil, err
	}
	sh, err := s.Store.Shop(ctx, shop)
	if err != nil {
		return nil, err
	}
	if sh.ParticipationID == nil || s.Notice == nil {
		return []NoticeForm{}, nil
	}
	return s.Notice.ApprovedForms(ctx, *sh.ParticipationID)
}

// NoticeLists は様式の項目（JSON Schema の properties）から、品目の配列を取り出す。
// 品目が「オブジェクトの配列」で、中に名前（文字）か価格（数）の項目があるものだけを返す。
// 入れ子のオブジェクトは、. で区切ったパスにする（noticeRows が同じ書き方で辿る）。
func NoticeLists(schema json.RawMessage) []NoticeList {
	var root map[string]any
	if json.Unmarshal(schema, &root) != nil {
		return nil
	}
	out := []NoticeList{}
	walkNoticeLists(root, "", &out)
	return out
}

func walkNoticeLists(node map[string]any, path string, out *[]NoticeList) {
	props, _ := node["properties"].(map[string]any)
	for _, k := range sortedNoticeKeys(props) {
		p, ok := props[k].(map[string]any)
		if !ok {
			continue
		}
		next := k
		if path != "" {
			next = path + "." + k
		}
		switch schemaType(p) {
		case "object":
			walkNoticeLists(p, next, out)
		case "array":
			items, _ := p["items"].(map[string]any)
			if schemaType(items) != "object" {
				continue
			}
			l := NoticeList{Path: next, Label: schemaTitle(p, k)}
			ips, _ := items["properties"].(map[string]any)
			for _, ik := range sortedNoticeKeys(ips) {
				ip, ok := ips[ik].(map[string]any)
				if !ok {
					continue
				}
				kind := noticeKind(schemaType(ip))
				if kind == "" {
					continue
				}
				l.Keys = append(l.Keys, NoticeKey{Key: ik, Label: schemaTitle(ip, ik), Kind: kind})
			}
			if len(l.Keys) > 0 {
				*out = append(*out, l)
			}
		}
	}
}

func noticeKind(t string) string {
	switch t {
	case "string":
		return "text"
	case "number", "integer":
		return "number"
	}
	return ""
}

func schemaType(n map[string]any) string {
	t, _ := n["type"].(string)
	return t
}

func schemaTitle(n map[string]any, fallback string) string {
	if t, ok := n["title"].(string); ok && t != "" {
		return t
	}
	return fallback
}

func sortedNoticeKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
