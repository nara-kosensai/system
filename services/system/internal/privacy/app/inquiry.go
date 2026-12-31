package app

import "time"

// Inquiry は本人が書いたお問い合わせ（SPEC-23）。委員会の返信と担当は入れない。
type Inquiry struct {
	Participation string           `json:"participation"`
	Subject       string           `json:"subject"`
	Status        string           `json:"status"`
	CreatedAt     time.Time        `json:"createdAt"`
	Messages      []InquiryMessage `json:"messages"`
}

// InquiryMessage は本人が書いた書き込み。添付は名前と大きさだけ（中身は入れない）。
type InquiryMessage struct {
	Body      string     `json:"body"`
	CreatedAt time.Time  `json:"createdAt"`
	Files     []FileInfo `json:"files"`
}
