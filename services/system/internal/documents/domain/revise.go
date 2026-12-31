package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// 公開後の編集（SPEC-11 11-FR-82）の決まり。様式の新旧を比べ、下書きを新しい様式に合わせる（純粋な関数）。

var (
	// ErrNotPublished は、公開していない要件を「更新」しようとしたとき（下書きは属性の変更で直す）。
	ErrNotPublished = errors.New("documents: the requirement is not published")
	// ErrRequirementChanged は、画面が見ていた様式の版が、もう要件の版でないとき。
	ErrRequirementChanged = errors.New("documents: the requirement was changed by someone else")
	// ErrLockedField は、公開したあとに変えられない設定を変えようとしたとき。
	ErrLockedField = errors.New("documents: this setting cannot be changed after publishing")
	// ErrItemIncompatible は、項目（または表の列）の値の型を変えたとき、昔の版で使った名前を別の項目に使ったとき。
	ErrItemIncompatible = errors.New("documents: an item changes its value type or reuses a retired name")
)

// otherSuffix は「その他」の自由記述の項目の名前の末尾（web の OTHER_SUFFIX と同じ）
const otherSuffix = "__other"

// ItemRef は項目の名前と見出し。
type ItemRef struct {
	Key   string
	Title string
}

type node = map[string]any

func decode(raw json.RawMessage) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	err := d.Decode(&v)
	return v, err
}

func decodeSchema(raw json.RawMessage) (node, error) {
	v, err := decode(raw)
	if err != nil {
		return nil, ErrSchemaInvalid
	}
	n, ok := v.(node)
	if !ok {
		return nil, ErrSchemaInvalid
	}
	return n, nil
}

// SameJSON は二つの JSON が同じ内容かを返す（キーの順と空白は問わない）。
func SameJSON(a, b json.RawMessage) bool {
	x, err1 := decode(a)
	y, err2 := decode(b)
	return err1 == nil && err2 == nil && reflect.DeepEqual(x, y)
}

// form は定義の根（$ref の解決に使う）を持つ。
type form struct{ root node }

// deref は定義の中への $ref（#/$defs/… など）をたどる。たどれなければ、そのまま返す。
func (f form) deref(n node) node {
	for range 8 { // 循環した $ref で止まらなくならないように
		ref, ok := n["$ref"].(string)
		if !ok || !strings.HasPrefix(ref, "#/") {
			return n
		}
		var cur any = f.root
		for _, tok := range strings.Split(ref[2:], "/") {
			m, ok := cur.(node)
			if !ok {
				return n
			}
			cur = m[strings.NewReplacer("~1", "/", "~0", "~").Replace(tok)]
		}
		next, ok := cur.(node)
		if !ok {
			return n
		}
		n = next
	}
	return n
}

// props は、オブジェクトの定義にある項目を集める。条件つきの項目（if・then・else・allOf など）も含む。
// 同じ名前が何度も出るときは、型を持つ定義を優先する（then が required だけを足す書き方があるため）。
func (f form) props(n node) map[string]node {
	out := map[string]node{}
	f.collect(n, out, 0)
	return out
}

func (f form) collect(n node, out map[string]node, depth int) {
	if n == nil || depth > 16 {
		return
	}
	n = f.deref(n)
	if ps, ok := n["properties"].(node); ok {
		for k, v := range ps {
			p, ok := v.(node)
			if !ok {
				p = node{} // true / false の定義
			}
			p = f.deref(p)
			if prev, seen := out[k]; !seen || (prev["type"] == nil && p["type"] != nil) {
				out[k] = p
			}
		}
	}
	for _, kw := range []string{"allOf", "anyOf", "oneOf"} {
		if list, ok := n[kw].([]any); ok {
			for _, v := range list {
				if c, ok := v.(node); ok {
					f.collect(c, out, depth+1)
				}
			}
		}
	}
	for _, kw := range []string{"if", "then", "else"} {
		if c, ok := n[kw].(node); ok {
			f.collect(c, out, depth+1)
		}
	}
	if deps, ok := n["dependentSchemas"].(node); ok {
		for _, v := range deps {
			if c, ok := v.(node); ok {
				f.collect(c, out, depth+1)
			}
		}
	}
}

// itemsOf は配列の要素の定義（なければ nil）。
func (f form) itemsOf(n node) node {
	if c, ok := n["items"].(node); ok {
		return f.deref(c)
	}
	return nil
}

// signature は値の型（type・format と、配列の要素の type・format）。これが変わると、昔の回答を読めない。
func (f form) signature(n node) string {
	sig := fmt.Sprint(n["type"], "|", n["format"])
	if it := f.itemsOf(n); it != nil {
		sig += "|" + fmt.Sprint(it["type"], "|", it["format"])
	}
	return sig
}

// children は、表（オブジェクトの配列）の列か、オブジェクトの中の項目。どちらでもなければ空。
func (f form) children(n node) map[string]node {
	if it := f.itemsOf(n); it != nil {
		return f.props(it)
	}
	return f.props(n)
}

// CheckItemChanges は、公開中の様式 old を next に変えてよいかを確かめる（11-FR-82）。
// ある項目・列の値の型は変えられない。retired（同じ様式のほかの版）で使った名前は、もう一度使えない
// （昔の回答が、別の項目の回答として出てしまうため）。
func CheckItemChanges(old, next json.RawMessage, retired []json.RawMessage) error {
	o, err := decodeSchema(old)
	if err != nil {
		return err
	}
	n, err := decodeSchema(next)
	if err != nil {
		return err
	}
	fo, fn := form{o}, form{n}
	past := make([]pastProps, 0, len(retired))
	for _, raw := range retired {
		r, err := decodeSchema(raw)
		if err != nil {
			return err
		}
		past = append(past, pastProps{form{r}, form{r}.props(r)})
	}
	return checkProps(fo, fn, fo.props(o), fn.props(n), past, "")
}

type pastProps struct {
	f     form
	props map[string]node
}

func checkProps(fo, fn form, old, next map[string]node, past []pastProps, at string) error {
	for k, nn := range next {
		on, ok := old[k]
		if !ok {
			for _, p := range past {
				if _, used := p.props[k]; used {
					return fmt.Errorf("%w: %s%s", ErrItemIncompatible, at, k)
				}
			}
			continue
		}
		if fo.signature(on) != fn.signature(nn) {
			return fmt.Errorf("%w: %s%s", ErrItemIncompatible, at, k)
		}
		oc, nc := fo.children(on), fn.children(nn)
		if len(oc) == 0 && len(nc) == 0 {
			continue
		}
		var below []pastProps
		for _, p := range past {
			if pn, ok := p.props[k]; ok {
				below = append(below, pastProps{p.f, p.f.children(pn)})
			}
		}
		if err := checkProps(fo, fn, oc, nc, below, at+k+"."); err != nil {
			return err
		}
	}
	return nil
}

// ItemDiff は、足した項目と消した項目を返す。並びは ui:order の順（なければ名前の順）。
// 「その他」の自由記述は、元の項目の一部なので出さない。
func ItemDiff(old, oldUI, next, nextUI json.RawMessage) (added, removed []ItemRef, err error) {
	o, err := decodeSchema(old)
	if err != nil {
		return nil, nil, err
	}
	n, err := decodeSchema(next)
	if err != nil {
		return nil, nil, err
	}
	op, np := form{o}.props(o), form{n}.props(n)
	return missingFrom(np, op, nextUI), missingFrom(op, np, oldUI), nil
}

// missingFrom は、a にあって b にない項目。
func missingFrom(a, b map[string]node, ui json.RawMessage) []ItemRef {
	var u struct {
		Order []string `json:"ui:order"`
	}
	_ = json.Unmarshal(ui, &u) // 並びが読めなければ、名前の順
	rank := func(k string) int {
		if i := slices.Index(u.Order, k); i >= 0 {
			return i
		}
		return len(u.Order)
	}
	out := []ItemRef{}
	for k, n := range a {
		if _, ok := b[k]; ok {
			continue
		}
		if base, isOther := strings.CutSuffix(k, otherSuffix); isOther && a[base] != nil {
			continue
		}
		title, _ := n["title"].(string)
		if title == "" {
			title = k
		}
		out = append(out, ItemRef{Key: k, Title: title})
	}
	sort.Slice(out, func(i, j int) bool {
		if x, y := rank(out[i].Key), rank(out[j].Key); x != y {
			return x < y
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// ConformDraft は、様式 old に従う下書きを next に合わせる（11-FR-82）。変えたかも返す。
//   - 消えた項目・表の列の値を消す。行と、ほかの列の値は残す
//   - 選べなくなった選択肢を外す
//   - 審査者だけの項目に変わったものは、提出者の下書きから消す（残すと、保存も提出もできなくなる）
//
// 文字数などの決まりに合わなくなった値は残す（書きかけの入力を失わせない。提出のときに、項目ごとに知らせる）。
func ConformDraft(old, next, draft json.RawMessage) (json.RawMessage, bool, error) {
	o, err := decodeSchema(old)
	if err != nil {
		return nil, false, err
	}
	n, err := decodeSchema(next)
	if err != nil {
		return nil, false, err
	}
	v, err := decode(draft)
	if err != nil {
		return nil, false, err
	}
	m, ok := v.(node)
	if !ok {
		return draft, false, nil
	}
	fo, fn := form{o}, form{n}
	if !conformObject(fo, fn, fo.props(o), fn.props(n), m) {
		return draft, false, nil
	}
	out, err := json.Marshal(m)
	return out, true, err
}

func reviewerOnly(n node) bool { return n["x-editableBy"] == "reviewer" }

func conformObject(fo, fn form, old, next map[string]node, m node) bool {
	changed := false
	for k, on := range old {
		v, has := m[k]
		if !has {
			continue
		}
		nn, ok := next[k]
		if !ok || (reviewerOnly(nn) && !reviewerOnly(on)) {
			delete(m, k)
			changed = true
			continue
		}
		nv, keep, ch := conformValue(fo, fn, on, nn, v)
		if !ch {
			continue
		}
		changed = true
		if keep {
			m[k] = nv
		} else {
			delete(m, k)
		}
	}
	return changed
}

// conformValue は値を新しい定義に合わせる。keep が偽なら、値ごと消す。
func conformValue(fo, fn form, on, nn node, v any) (out any, keep, changed bool) {
	switch x := v.(type) {
	case node:
		return x, true, conformObject(fo, fn, fo.props(on), fn.props(nn), x)
	case []any:
		it := fn.itemsOf(nn)
		if it == nil {
			return v, true, false
		}
		if choices := choicesOf(it); choices != nil {
			kept := make([]any, 0, len(x))
			for _, e := range x {
				if blank(e) || choices[choiceKey(e)] {
					kept = append(kept, e)
				}
			}
			return kept, true, len(kept) != len(x)
		}
		op, np := fo.children(on), fn.children(nn)
		for _, e := range x {
			if row, ok := e.(node); ok && conformObject(fo, fn, op, np, row) {
				changed = true
			}
		}
		return x, true, changed
	default:
		if choices := choicesOf(nn); choices != nil && !blank(v) && !choices[choiceKey(v)] {
			return nil, false, true
		}
		return v, true, false
	}
}

func blank(v any) bool { return v == nil || v == "" }

func choiceKey(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// choicesOf は選択肢の値の集合（enum か、const だけの oneOf・anyOf）。選択肢でなければ nil。
func choicesOf(n node) map[string]bool {
	if list, ok := n["enum"].([]any); ok {
		out := map[string]bool{}
		for _, v := range list {
			out[choiceKey(v)] = true
		}
		return out
	}
	for _, kw := range []string{"oneOf", "anyOf"} {
		list, ok := n[kw].([]any)
		if !ok || len(list) == 0 {
			continue
		}
		out := map[string]bool{}
		for _, v := range list {
			c, _ := v.(node)
			val, has := c["const"]
			if !has {
				return nil
			}
			out[choiceKey(val)] = true
		}
		return out
	}
	return nil
}

// HasValue は、下書き・回答のその項目に値があるかを返す（空の文字・空の一覧は、値がないとみなす）。
func HasValue(data map[string]any, key string) bool {
	switch x := data[key].(type) {
	case nil:
		return false
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// CheckRevisable は、公開したあとの要件の設定の変更を確かめる（11-FR-82）。
// 対象の種類は足せるが減らせない（空は「問わない」なので、空から絞ることも減らすことになる）。
func CheckRevisable(oldKinds, nextKinds []string) error {
	if len(nextKinds) == 0 {
		return nil
	}
	if len(oldKinds) == 0 {
		return ErrLockedField
	}
	for _, k := range oldKinds {
		if !slices.Contains(nextKinds, k) {
			return ErrLockedField
		}
	}
	return nil
}
