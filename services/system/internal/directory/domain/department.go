package domain

// 役職（10-FR-03）。値はコードで持ち、画面では委員長・副委員長・部長・課長・一般と出す
type Position string

const (
	PositionChair       Position = "chair"        // 委員長
	PositionViceChair   Position = "vice_chair"   // 副委員長
	PositionHead        Position = "head"         // 部長
	PositionSectionHead Position = "section_head" // 課長
	PositionMember      Position = "member"       // 一般
)

// ValidPosition は役職として正しいか
func ValidPosition(p string) bool {
	switch Position(p) {
	case PositionChair, PositionViceChair, PositionHead, PositionSectionHead, PositionMember:
		return true
	}
	return false
}

// 部門の階層（10-FR-02）: 部（最上位）と、その下の課の二段まで
const MaxDepartmentDepth = 2
