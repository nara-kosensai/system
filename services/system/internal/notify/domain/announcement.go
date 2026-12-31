package domain

import "errors"

var (
	// ErrInvalidAnnouncement は、お知らせの一斉配信の内容が正しくないとき（対象がない・種類が不明など）。
	ErrInvalidAnnouncement = errors.New("notify: invalid announcement")
	// ErrAnnouncementNotAllowed は、その人にはその対象への配信が許されないとき（12-FR-31）。
	ErrAnnouncementNotAllowed = errors.New("notify: announcement not allowed")
	// ErrAnnouncementNotScheduled は、予約していない（送った・取り消した）配信を取り消そうとしたとき（12-FR-32）。
	ErrAnnouncementNotScheduled = errors.New("notify: announcement not scheduled")
	// ErrInvalidAttachment は、お知らせの添付が正しくないとき（他人のもの・検査を通っていない・数の超過・重複）。
	ErrInvalidAttachment = errors.New("notify: invalid attachment")
)

// お知らせの本文と添付の上限（12-FR-36）。本文は Markdown で、受信箱の項目の 500 字より長い。
const (
	MaxAnnouncementBody = 5000 // 本文の字数
	MaxAttachments      = 10   // 添付の数
)

// CheckAnnouncement はお知らせの題名と本文を確かめる。題名は必須で200字まで。本文は5000字まで。
func CheckAnnouncement(title, body string) error {
	if title == "" || len([]rune(title)) > 200 || len([]rune(body)) > MaxAnnouncementBody {
		return ErrInvalidAnnouncement
	}
	return nil
}

// 対象の種類（12-FR-30・10-FR-75）。
const (
	TargetAllStaff             = "all_staff"                     // 年度のスタッフ（全体。管理者だけ）
	TargetParticipationKind    = "participation_kind"            // 参加の種類ごとの、参加の全構成員（条件で絞れる）
	TargetParticipationMembers = "participation_members"         // 選んだ参加の全構成員
	TargetRepresentatives      = "participation_representatives" // 特定の参加の代表者
	TargetOrganizationMembers  = "organization_members"          // 団体の全構成員
	TargetOrganizationRole     = "organization_role"             // 団体の特定の役割
)

// 参加の種類（SPEC-10）。
var participationKinds = map[string]bool{"exhibit": true, "shop": true, "stage": true}

// 役割（SPEC-10 の所属の役割）。
var membershipRoles = map[string]bool{
	"representative": true, "cook": true, "seller": true,
	"ingredient_manager": true, "performer": true, "member": true,
}

// 対象の条件（11-FR-10）の上限。
const (
	MaxConditions       = 10  // 条件の数
	maxConditionKey     = 100 // 項目の名前の字数
	maxConditionValues  = 50  // 値の数
	maxConditionValue   = 500 // 値の字数
	maxParticipationIDs = 500
)

// Condition は追加項目の答えで対象を絞る一つの条件（11-FR-10）。条件どうしは「かつ」、値どうしは「または」。
type Condition struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
}

// Target は配信の対象の一つ。Kind に応じて、必要な項目だけを使う。
type Target struct {
	Kind              string      `json:"kind"`
	ParticipationKind string      `json:"participationKind,omitempty"`
	ParticipationIDs  []string    `json:"participationIds,omitempty"` // UUID の文字列
	OrganizationID    string      `json:"organizationId,omitempty"`   // UUID の文字列
	Role              string      `json:"role,omitempty"`
	Conditions        []Condition `json:"conditions,omitempty"` // participation_kind のときだけ
}

// CheckTarget は対象の内容を確かめる。
func CheckTarget(t Target) error {
	if len(t.Conditions) > 0 && t.Kind != TargetParticipationKind {
		return ErrInvalidAnnouncement
	}
	if err := checkConditions(t.Conditions); err != nil {
		return err
	}
	switch t.Kind {
	case TargetAllStaff:
		return nil
	case TargetParticipationKind:
		if !participationKinds[t.ParticipationKind] {
			return ErrInvalidAnnouncement
		}
	case TargetParticipationMembers:
		if len(t.ParticipationIDs) == 0 || len(t.ParticipationIDs) > maxParticipationIDs {
			return ErrInvalidAnnouncement
		}
	case TargetRepresentatives:
		if len(t.ParticipationIDs) == 0 || len(t.ParticipationIDs) > 500 {
			return ErrInvalidAnnouncement
		}
	case TargetOrganizationMembers:
		if t.OrganizationID == "" {
			return ErrInvalidAnnouncement
		}
	case TargetOrganizationRole:
		if t.OrganizationID == "" || !membershipRoles[t.Role] {
			return ErrInvalidAnnouncement
		}
	default:
		return ErrInvalidAnnouncement
	}
	return nil
}

// checkConditions は条件の数と字数を確かめる（11-FR-10）。フォームの対象も同じ上限を使う。
func checkConditions(cs []Condition) error {
	if len(cs) > MaxConditions {
		return ErrInvalidAnnouncement
	}
	for _, c := range cs {
		n := len([]rune(c.Key))
		if n < 1 || n > maxConditionKey || len(c.Values) < 1 || len(c.Values) > maxConditionValues {
			return ErrInvalidAnnouncement
		}
		for _, v := range c.Values {
			if len([]rune(v)) > maxConditionValue {
				return ErrInvalidAnnouncement
			}
		}
	}
	return nil
}

// CheckConditions は、条件の上限（数・字数）を確かめる。フォームの対象の条件から呼ぶ。
func CheckConditions(cs []Condition) error { return checkConditions(cs) }
