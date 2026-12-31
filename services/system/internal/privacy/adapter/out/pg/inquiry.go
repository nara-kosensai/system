package pg

import (
	"context"
	"encoding/json"

	"github.com/fumikun/hr/services/system/internal/privacy/app"
)

// Inquiries は本人が書いたお問い合わせを、書いた本人の書き込みだけ入れて返す（23-FR-10）。
func (s *Store) Inquiries(ctx context.Context, personID string) ([]app.Inquiry, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT i.id, p.name, i.subject, i.status, i.created_at
FROM inquiry i JOIN participation p ON p.id = i.participation_id
WHERE EXISTS (SELECT 1 FROM inquiry_message m WHERE m.inquiry_id = i.id AND m.author_id = $1)
ORDER BY i.created_at, i.id`, personID)
	if err != nil {
		return nil, err
	}
	type head struct {
		id  string
		out app.Inquiry
	}
	var heads []head
	for rows.Next() {
		var h head
		if err := rows.Scan(&h.id, &h.out.Participation, &h.out.Subject, &h.out.Status, &h.out.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		h.out.Messages = []app.InquiryMessage{}
		heads = append(heads, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]app.Inquiry, 0, len(heads))
	for _, h := range heads {
		msgs, err := s.inquiryMessages(ctx, h.id, personID)
		if err != nil {
			return nil, err
		}
		h.out.Messages = msgs
		out = append(out, h.out)
	}
	return out, nil
}

// inquiryMessages は、お問い合わせの中で本人が書いた書き込みを、書いた順に返す。
func (s *Store) inquiryMessages(ctx context.Context, inquiryID, personID string) ([]app.InquiryMessage, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT m.body, m.created_at, m.file_ids FROM inquiry_message m
WHERE m.inquiry_id = $1 AND m.author_id = $2 ORDER BY m.created_at, m.id`, inquiryID, personID)
	if err != nil {
		return nil, err
	}
	type raw struct {
		msg   app.InquiryMessage
		files []byte
	}
	var raws []raw
	for rows.Next() {
		var r raw
		if err := rows.Scan(&r.msg.Body, &r.msg.CreatedAt, &r.files); err != nil {
			rows.Close()
			return nil, err
		}
		raws = append(raws, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]app.InquiryMessage, 0, len(raws))
	for _, r := range raws {
		var ids []string
		if err := json.Unmarshal(r.files, &ids); err != nil {
			return nil, err
		}
		files, err := s.files(ctx, ids)
		if err != nil {
			return nil, err
		}
		r.msg.Files = files
		out = append(out, r.msg)
	}
	return out, nil
}
