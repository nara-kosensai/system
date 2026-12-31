package domain

import "time"

// 署名鍵の更新の周期（06-FR-53）。現役の鍵が90日たったら次の鍵を作り、7日間 JWKS に新旧を並べてから切り替える。
// 旧い鍵は切り替えから30日間 JWKS に残す。
const (
	KeyRotateEvery = 90 * 24 * time.Hour
	KeyPrePublish  = 7 * 24 * time.Hour
	KeyRetention   = 30 * 24 * time.Hour
)

// KeyState は署名鍵の状態。
type KeyState string

const (
	KeyNext    KeyState = "next"    // 準備中。JWKS に出すが、まだ署名には使わない
	KeyActive  KeyState = "active"  // 現役。署名に使い、JWKS にも出す
	KeyRetired KeyState = "retired" // 切り替えた旧い鍵。切り替えから30日間 JWKS に残す
)

// Key は署名鍵の状態だけを見る形（秘密鍵は含まない）。
type Key struct {
	KID         string
	State       KeyState
	CreatedAt   time.Time
	ActivatedAt *time.Time
	RetiredAt   *time.Time
}

// Plan は今の時刻で行う鍵の操作。
type Plan struct {
	CreateActive bool   // 現役の鍵がない（初回）
	CreateNext   bool   // 次の鍵を作る（JWKS に新旧を並べ始める）
	Promote      string // 準備中の鍵を現役にする（kid）。現役だった鍵は Retire に入る
	Retire       string // 切り替えで旧くなる現役の鍵（kid）
	Expire       []string
}

// Empty は何もしないなら真。
func (p Plan) Empty() bool {
	return !p.CreateActive && !p.CreateNext && p.Promote == "" && p.Retire == "" && len(p.Expire) == 0
}

// PlanRotation は鍵の状態から、今行う操作を決める（状態機械。副作用はない）。
// 初回（現役がない）は現役を作る。現役が90日たち、準備中がなければ次を作る。準備中が7日たったら現役にする。
// 切り替えから30日たった旧い鍵は消す。
func PlanRotation(keys []Key, now time.Time) Plan {
	var active, next *Key
	var plan Plan
	for i := range keys {
		switch keys[i].State {
		case KeyActive:
			active = &keys[i]
		case KeyNext:
			next = &keys[i]
		case KeyRetired:
			if keys[i].RetiredAt != nil && !now.Before(keys[i].RetiredAt.Add(KeyRetention)) {
				plan.Expire = append(plan.Expire, keys[i].KID)
			}
		}
	}
	if active == nil {
		if next != nil {
			// 現役がないのに準備中がある（起こらないはずの状態）。準備中を現役にする
			plan.Promote = next.KID
			return plan
		}
		plan.CreateActive = true
		return plan
	}
	if next == nil {
		since := active.CreatedAt
		if active.ActivatedAt != nil {
			since = *active.ActivatedAt
		}
		if !now.Before(since.Add(KeyRotateEvery)) {
			plan.CreateNext = true
		}
		return plan
	}
	if !now.Before(next.CreatedAt.Add(KeyPrePublish)) {
		plan.Promote = next.KID
		plan.Retire = active.KID
	}
	return plan
}

// Published は JWKS に出す鍵の kid（現役・準備中・切り替えから30日以内の旧い鍵）。
func Published(keys []Key, now time.Time) []string {
	var out []string
	for _, k := range keys {
		switch k.State {
		case KeyActive, KeyNext:
			out = append(out, k.KID)
		case KeyRetired:
			if k.RetiredAt != nil && now.Before(k.RetiredAt.Add(KeyRetention)) {
				out = append(out, k.KID)
			}
		}
	}
	return out
}
