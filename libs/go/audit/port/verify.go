package port

import "time"

// VerifyResult は連鎖の検証の結果（09-FR-44）。
type VerifyResult struct {
	Checked     int64  // 壊れていないと確かめた件数
	LastSeq     int64  // 確かめた最後の seq（一件もなければ 0）
	LastHash    []byte // 確かめた最後のハッシュ（一件もなければ先頭のゼロ）
	OK          bool   // 最後まで壊れていなかったか
	FirstBadSeq int64  // 最初に壊れていた seq（OK なら 0）
}

// Anchor は日次の検証の記録（09-FR-44）。
type Anchor struct {
	Day        time.Time // JST の日付（時刻は 0 時）
	LastSeq    int64
	LastHash   []byte
	VerifiedAt time.Time
	OK         bool
	// ExportedAt は外部（WORM）へ書き出した時刻。まだ書き出していなければ nil
	ExportedAt *time.Time
}
