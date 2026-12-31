package domain

// Allergens は商品に付けられるアレルゲン（21-FR-10）。並びは画面に出す順。
// 食品表示基準の特定原材料（9品目。2026-04-01 の改正でカシューナッツを追加）と、
// 特定原材料に準ずるもの（20品目。同じ日の通知の改正でピスタチオを追加）。
var Allergens = []string{
	// 特定原材料（表示の義務）
	"shrimp", "cashew", "crab", "walnut", "wheat", "buckwheat", "egg", "milk", "peanut",
	// 特定原材料に準ずるもの（表示の推奨）
	"almond", "abalone", "squid", "salmon_roe", "orange", "kiwi", "beef", "sesame", "salmon", "mackerel",
	"soybean", "chicken", "banana", "pistachio", "pork", "macadamia", "peach", "yam", "apple", "gelatin",
}

// NormalizeAllergens は入力を決まった順に並べ、重複を除く。知らない品目は ErrInvalid。
// 結果は nil にならない（空は「該当なし」。未登録の nil と区別する）。
func NormalizeAllergens(in []string) ([]string, error) {
	want := make(map[string]bool, len(in))
	for _, a := range in {
		want[a] = true
	}
	out := make([]string, 0, len(want))
	for _, a := range Allergens {
		if want[a] {
			out = append(out, a)
		}
	}
	if len(out) != len(want) {
		return nil, ErrInvalid
	}
	return out, nil
}
