package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// お知らせの添付（12-FR-36）: 送る人が上げた・検査を通ったものだけ。10件まで・重複なし。DryRun でも確かめる。
// 店（Store）は、送る人が上げた検査済みのものだけを数える。ここの files には、それだけを入れる。
func TestSendChecksAttachments(t *testing.T) {
	sender := uuid.New()
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	var mine []uuid.UUID
	files := map[uuid.UUID]uuid.UUID{}
	for i := 0; i < domain.MaxAttachments+1; i++ {
		id := uuid.New()
		mine = append(mine, id)
		files[id] = sender
	}
	theirs := uuid.New() // ほかの人が上げたもの（店は数えない）
	files[theirs] = uuid.New()
	unchecked := uuid.New() // 検査を通っていないもの（店は数えない）

	cases := []struct {
		name   string
		ids    []uuid.UUID
		dryRun bool
		want   error
	}{
		{"他人のファイル", []uuid.UUID{mine[0], theirs}, false, domain.ErrInvalidAttachment},
		{"他人のファイルは dryRun でも", []uuid.UUID{mine[0], theirs}, true, domain.ErrInvalidAttachment},
		{"未検査", []uuid.UUID{mine[0], unchecked}, false, domain.ErrInvalidAttachment},
		{"11件は不可", mine, false, domain.ErrInvalidAttachment},
		{"10件まで", mine[:domain.MaxAttachments], false, nil},
		{"重複は不可", []uuid.UUID{mine[0], mine[0]}, false, domain.ErrInvalidAttachment},
		{"dryRun でも重複は不可", []uuid.UUID{mine[0], mine[0]}, true, domain.ErrInvalidAttachment},
	}
	for _, c := range cases {
		m := &memAnnounce{people: []uuid.UUID{uuid.New()}, staff: map[uuid.UUID]bool{sender: true}, files: files}
		a := &Announcements{Store: m, Inbox: &Service{Store: &memInbox{}, Now: func() time.Time { return now }}, Now: func() time.Time { return now }}
		_, _, err := a.Send(context.Background(), Actor{PersonID: sender}, SendInput{FiscalYearID: uuid.New(), Title: "説明会", FileIDs: c.ids,
			Targets: []domain.Target{{Kind: domain.TargetParticipationMembers, ParticipationIDs: []string{uuid.NewString()}}}, DryRun: c.dryRun})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if c.want == nil && !c.dryRun && (len(m.saved) != 1 || len(m.saved[0].FileIDs) != len(c.ids)) {
			t.Errorf("%s: 保存された添付 = %v", c.name, m.saved)
		}
	}
}

// お知らせの本文は 5000 字まで。受信箱のほかの項目は 500 字のまま（12-FR-36）。
func TestAnnouncementBodyLimit(t *testing.T) {
	svc := &Service{Store: &memInbox{}, Now: time.Now}
	long := strings.Repeat("字", domain.MaxAnnouncementBody)
	id := uuid.New()
	if _, err := svc.Add(context.Background(), NewItem{PersonID: uuid.New(), Kind: domain.KindNotice, Title: "説明会", Body: long, Source: "announcement", AnnouncementID: &id}); err != nil {
		t.Fatalf("お知らせの 5000 字: %v", err)
	}
	if _, err := svc.Add(context.Background(), NewItem{PersonID: uuid.New(), Kind: domain.KindNotice, Title: "通知", Body: strings.Repeat("字", 501), Source: "documents"}); err == nil {
		t.Fatal("ほかの項目は 500 字まで")
	}
	if err := domain.CheckAnnouncement("説明会", strings.Repeat("字", domain.MaxAnnouncementBody+1)); err == nil {
		t.Fatal("お知らせは 5000 字まで")
	}
}

// お知らせのメール（12-FR-36）: 本文は素の文、添付の名前の行、お知らせの行き先は受信箱の項目。
func TestAnnouncementMailBody(t *testing.T) {
	item := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	p := Pending{Title: "説明会", Body: "**大事**です\n- 持ち物\n[資料](https://example.test/a_b)", Source: "announcement",
		AttachmentNames: []string{"案内.pdf", "表.xlsx"}, ItemID: item}
	b := mailBody(p)
	for _, want := range []string{"大事です", "・持ち物", "資料（https://example.test/a_b）", "添付: 案内.pdf、表.xlsx", "アプリで確認: /inbox?item=" + item.String()} {
		if !strings.Contains(b, want) {
			t.Errorf("メールの本文に %q がない:\n%s", want, b)
		}
	}
	// Link があり添付がなければ、Link のまま
	if b := mailBody(Pending{Title: "説明会", Link: "/requirements/1", Source: "announcement", ItemID: item}); !strings.Contains(b, "アプリで確認: /requirements/1") {
		t.Errorf("Link は残す: %s", b)
	}
	// お知らせでなければ本文は変えない（記号も残す）
	if b := mailBody(Pending{Title: "審査", Body: "**そのまま**", Source: "documents"}); !strings.Contains(b, "**そのまま**") {
		t.Errorf("ほかの通知の本文は変えない: %s", b)
	}
	// Push の行き先: 本文があるお知らせは受信箱の項目
	if got := (Pending{Source: "announcement", Body: "本文", Link: "/x", ItemID: item}).link(true); got != "/inbox?item="+item.String() {
		t.Errorf("push の行き先: %q", got)
	}
	if got := (Pending{Source: "announcement", Body: "本文", Link: "/x", ItemID: item}).link(false); got != "/x" {
		t.Errorf("mail の行き先は Link のまま: %q", got)
	}
}
