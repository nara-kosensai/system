// Package port は認可の方針（SPEC-09 の最小の形）。OpenAPI の x-authz の action をここで解釈する。
//
// いまは「誰でも・ログイン中・管理者」の3段だけを持つ。ロール・グループによる細かい認可は SPEC-09 で足す。
package port

// Require は操作に必要な主体。
type Require int

const (
	Authenticated Require = iota + 1
	Admin
)

// Rule は1つの操作の規則。
type Rule struct {
	Require Require
}

// Actions は操作の一覧。OpenAPI の x-authz.action はここにあるものだけを書ける（openapi-check が検査する）。
var Actions = map[string]Rule{
	"me:read":              {Require: Authenticated},
	"me:credentials:write": {Require: Authenticated},
	"me:sessions:write":    {Require: Authenticated},
	// 退会（SPEC-19 19-FR-64）。本人だけ。最後の管理者は退会できない（サービスで確かめる）
	"me:withdraw":         {Require: Authenticated},
	"session:logout":      {Require: Authenticated},
	"session:step-up":     {Require: Authenticated},
	"people:admin":        {Require: Admin},
	"votes:admin":         {Require: Admin},
	"progress:admin":      {Require: Admin},
	"invite-links:manage": {Require: Authenticated},
	"directory:admin":     {Require: Admin},
	// 年度の一覧と一件（SPEC-10 10-FR-01）。年度は個人情報ではないので、ログインしていれば見られる
	"fiscal_year:read": {Require: Authenticated},
	// 休業日の表（SPEC-12 12-FR-22）。管理者だけ
	"notify:admin": {Require: Admin},
	// 個人情報の保存期限の延長（SPEC-19 19-FR-62）。管理者だけ。承認は申請と別の管理者が行う
	"retention:admin": {Require: Admin},
	// お知らせの一斉配信（SPEC-12 12-FR-30・31）。ログインしていれば入れる。全体は管理者だけ、ほかはスタッフだけと、サービスで確かめる
	"notify:announce": {Require: Authenticated},
	// 団体に見せる資料の管理（SPEC-25）。ログインしていれば入れる。その年度のスタッフか管理者だけと、サービスで確かめる
	"material:manage": {Require: Authenticated},
	// 会計の予算（計画書「予算の管理」）。ログインしていれば入る。会計の担当・委員長・部長の範囲は、サービスで確かめる
	"budget:manage": {Require: Authenticated},
	// 団体の名簿。代表者と管理者だけに見せる規則は、ディレクトリのサービスで確かめる（10-FR-76）
	"directory:roster": {Require: Authenticated},
	// 自分で団体を作る（10-FR-79）。学校の Microsoft アカウントの学生かどうかは、ディレクトリのサービスで確かめる
	"directory:join": {Require: Authenticated},
	// 自分に招待コードの所属を付ける。使えるコードかどうかは、招待のサービスで確かめる
	"me:invite-code": {Require: Authenticated},
	// 自分のアイコンの写真を消す（Microsoft アカウントの写真の取り込みは、ログインの流れで行う）。本人だけ
	"me:photo:write": {Require: Authenticated},
	// 人のアイコンの写真を見る。本人の分のほかは所属のある人と管理者だけと、ハンドラで確かめる（10-FR-78）
	"people:photo:read": {Require: Authenticated},
	// 参加の申請の承認・見るのは代表者と管理者。ディレクトリのサービスで確かめる（10-FR-73）
	"directory:represent": {Require: Authenticated},
	// 書類の様式を作る・変えるのは管理者（SPEC-11）
	"documents:admin": {Require: Admin},
	// 提出の操作（SPEC-11）。管理者だけ。
	"submission:admin": {Require: Admin},
	// 提出を読む・書く（SPEC-11 11-FR-20・72）。ログインしていれば入れる。読める・書けるかは、提出のサービスで確かめる（閉じた側に倒す）
	"submission:participate": {Require: Authenticated},
	// 審査（SPEC-11 11-FR-30〜33）。ログインしていれば入れる。担当はサービスで確かめる（既定は全部拒む）
	"submission:review": {Require: Authenticated},
	// 自分の受信箱（SPEC-12）。ほかの人の項目は見られない（サービスで確かめる）
	"inbox:read": {Require: Authenticated},
	// 添付ファイル（SPEC-11）。自分のものだけ（検査を通るまで）。サービスで確かめる
	"files:use":    {Require: Authenticated},
	"catalog:read": {Require: Authenticated},
	// 自分の希望（シフト）。受付中の部門だけ変えられるのは、シフトのサービスで確かめる（SPEC-16 16-FR-20）
	"shift:self": {Require: Authenticated},
	// 希望の受付期間・日程・割り当ての入力状況・任意の人の希望（管理者）。期間外でも編集できる
	"shift:admin": {Require: Admin},
	// Buddycom の配布（旧 Hono の buddycom）。本人の分は、ログインしていれば入れる。配布期間・本人の分かどうかはサービスで確かめる（16-FR-12）
	"buddycom:self": {Require: Authenticated},
	// Buddycom の取込・配布状況・パスワードの表示・CSV の作成・配布期間（管理者）
	"buddycom:admin": {Require: Admin},
	// 組織図と自分の所属（メールアドレスは含めない）。組織図は所属のある人だけと、ハンドラで確かめる（10-FR-78）
	"org:read": {Require: Authenticated},
	// 組織の代表者・副代表者・直属（管理者）
	"org:admin": {Require: Admin},
	// AI アプリ（MCP）の接続の許可・一覧・取り消し（SPEC-24）。管理者と幹部（予算を見られる人と同じ判定）。自分の接続だけと、サービスで確かめる
	"mcp:connect": {Require: Authenticated},
	// ステージング環境に入れる人（SPEC-26）
	"staging-access:manage": {Require: Admin},
	// マップの印と運営データ・変更の通知（旧 Hono の map）。運営データは所属のある人だけと、ハンドラで確かめる（10-FR-78）
	"map:read": {Require: Authenticated},
	// マップの印の追加・変更・削除（管理者）
	"map:admin": {Require: Admin},
	// SAML の IdP の SP の登録（管理者。二者承認は後で。SPEC-08 08-FR-42）
	"saml:admin": {Require: Admin},
	// SAML の選択画面と応答（ログインしていれば入れる。本人の要求かどうかは、サービスで確かめる）
	"saml:self": {Require: Authenticated},
	// OpenID Connect の Provider のクライアントと署名鍵の管理（管理者。登録・変更・削除は二者承認。SPEC-06 06-FR-50）
	"oidc:admin": {Require: Admin},
	// 同意の画面（認可の続き）。自分の認可要求だけ（サービスで確かめる。06-FR-30）
	"oidc:consent": {Require: Authenticated},
	// 連携しているアプリの一覧と取り消し（自分の同意だけ。06-FR-31）
	"me:consents:read":  {Require: Authenticated},
	"me:consents:write": {Require: Authenticated},
}

// Subject は判定に要る、ログイン中の人の情報。
type Subject struct {
	IsAdmin bool
}

// Decision は判定の結果。
type Decision int

const (
	Allow Decision = iota
	Unauthenticated
	Forbidden
	UnknownAction
)

// Decide は操作を許すかを決める。s が nil ならログインしていない。
func Decide(action string, s *Subject) Decision {
	r, ok := Actions[action]
	if !ok {
		return UnknownAction // 宣言の誤りは拒否する（fail closed）
	}
	if s == nil {
		return Unauthenticated
	}
	if r.Require == Admin && !s.IsAdmin {
		return Forbidden
	}
	return Allow
}
