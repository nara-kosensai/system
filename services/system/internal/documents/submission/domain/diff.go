package domain

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
)

// 変更の種類（11-FR-42）。
const (
	ChangeAdded   = "added"
	ChangeRemoved = "removed"
	ChangeChanged = "changed"
)

// Change は改訂間の一つの差分。Pointer は JSON Pointer（項目の場所）。
type Change struct {
	Pointer string `json:"pointer"`
	Kind    string `json:"kind"`
	Old     any    `json:"old,omitempty"`
	New     any    `json:"new,omitempty"`
}

// Diff は二つの改訂の項目ごとの差分を返す（11-FR-42）。
// オブジェクトは鍵ごと、配列は "id" を持つ要素（表の行）は ID で、ほかは位置で対応付ける（11-FR-43）。
func Diff(from, to json.RawMessage) ([]Change, error) {
	var a, b any
	if err := json.Unmarshal(from, &a); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(to, &b); err != nil {
		return nil, err
	}
	var out []Change
	diffValue("", a, b, &out)
	return out, nil
}

func diffValue(ptr string, a, b any, out *[]Change) {
	switch av := a.(type) {
	case map[string]any:
		if bv, ok := b.(map[string]any); ok {
			diffObject(ptr, av, bv, out)
			return
		}
	case []any:
		if bv, ok := b.([]any); ok {
			diffArray(ptr, av, bv, out)
			return
		}
	}
	if !reflect.DeepEqual(a, b) {
		*out = append(*out, Change{Pointer: ptr, Kind: ChangeChanged, Old: a, New: b})
	}
}

func diffObject(ptr string, a, b map[string]any, out *[]Change) {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		p := ptr + "/" + escapePointer(k)
		av, inA := a[k]
		bv, inB := b[k]
		switch {
		case inA && !inB:
			*out = append(*out, Change{Pointer: p, Kind: ChangeRemoved, Old: av})
		case !inA && inB:
			*out = append(*out, Change{Pointer: p, Kind: ChangeAdded, New: bv})
		default:
			diffValue(p, av, bv, out)
		}
	}
}

// diffArray は表の行を ID で対応付ける。ID がなければ位置で対応付ける。
func diffArray(ptr string, a, b []any, out *[]Change) {
	if ida, idb := rowIDs(a), rowIDs(b); ida != nil && idb != nil {
		byIDB := map[string]any{}
		for i, id := range idb {
			byIDB[id] = b[i]
		}
		seen := map[string]bool{}
		for i, id := range ida {
			p := fmt.Sprintf("%s/%s", ptr, escapePointer(id))
			seen[id] = true
			if bv, ok := byIDB[id]; ok {
				diffValue(p, a[i], bv, out)
			} else {
				*out = append(*out, Change{Pointer: p, Kind: ChangeRemoved, Old: a[i]})
			}
		}
		for i, id := range idb {
			if !seen[id] {
				*out = append(*out, Change{Pointer: fmt.Sprintf("%s/%s", ptr, escapePointer(id)), Kind: ChangeAdded, New: b[i]})
			}
		}
		return
	}
	n := len(a)
	if len(b) > n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		p := fmt.Sprintf("%s/%d", ptr, i)
		switch {
		case i >= len(a):
			*out = append(*out, Change{Pointer: p, Kind: ChangeAdded, New: b[i]})
		case i >= len(b):
			*out = append(*out, Change{Pointer: p, Kind: ChangeRemoved, Old: a[i]})
		default:
			diffValue(p, a[i], b[i], out)
		}
	}
}

// rowIDs は要素がすべて "id" を持つオブジェクトなら、その ID の列を返す。そうでなければ nil。
func rowIDs(rows []any) []string {
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		m, ok := r.(map[string]any)
		if !ok {
			return nil
		}
		id, ok := m["id"].(string)
		if !ok {
			return nil
		}
		ids = append(ids, id)
	}
	return ids
}

func escapePointer(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '~':
			out = append(out, '~', '0')
		case '/':
			out = append(out, '~', '1')
		default:
			out = append(out, s[i])
		}
	}
	return string(out)
}
