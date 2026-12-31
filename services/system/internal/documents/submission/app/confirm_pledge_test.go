package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 提出前の確認の宣誓（11-FR-85）の試験。担当の代表者（f.actor）は宣誓が二つ、調理従事者（cook）は宣誓なし。
const (
	pledgeExplain = "この届について、担当教員に十分な説明をし、確認を得ています。"
	pledgeAllergy = "私は、出店取り消し等の指示に従います。アレルギー表示ハンドブックを熟読し、理解しました。"
	pledgeExtra   = "送られた余計な文"
)

// pledgeFixture は、代表者に宣誓が二つある確認の試験の土台（確認は開始し、代表者は下書きを持つ）。
func pledgeFixture(t *testing.T) (*fixture, uuid.UUID) {
	t.Helper()
	f, cook, _ := confirmFixture(t)
	f.store.rules.ConfirmPledges = []domain.Pledge{{Role: "representative", Statements: []string{pledgeExplain, pledgeAllergy}}}
	return f, cook
}

func TestPledgesBlockConfirmUntilEveryStatementIsAgreed(t *testing.T) {
	ctx := context.Background()
	f, cook := pledgeFixture(t)
	me := Viewer{PersonID: f.actor}
	if _, err := f.svc.StartConfirmation(ctx, me, f.sub, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Confirm(ctx, me, f.sub, 3, nil); !errors.Is(err, domain.ErrPledgesRequired) {
		t.Fatalf("宣誓に一つも同意していないのに確認できた: %v", err)
	}
	if _, err := f.svc.Confirm(ctx, me, f.sub, 3, []string{pledgeExplain}); !errors.Is(err, domain.ErrPledgesRequired) {
		t.Fatalf("宣誓の一部だけで確認できた: %v", err)
	}
	// 余計な文が混じっても、今の宣誓がすべてあれば確認できる。記録には今の文だけを残す
	if _, err := f.svc.Confirm(ctx, me, f.sub, 3, []string{pledgeAllergy, pledgeExplain, pledgeExtra}); err != nil {
		t.Fatalf("宣誓の全部に同意したのに確認できない: %v", err)
	}
	rec := f.store.confirms[f.sub][f.actor]
	if !slices.Equal(rec.Pledges, []string{pledgeExplain, pledgeAllergy}) {
		t.Fatalf("記録の文 = %v。今の宣誓だけ残るはず", rec.Pledges)
	}
	// 宣誓のない人は、本文がなくても確認できる
	if _, err := f.svc.Confirm(ctx, Viewer{PersonID: cook}, f.sub, 3, nil); err != nil {
		t.Fatalf("宣誓のない人の確認: %v", err)
	}
}

func TestSecondConfirmKeepsTheFirstTime(t *testing.T) {
	ctx := context.Background()
	f, _ := pledgeFixture(t)
	me := Viewer{PersonID: f.actor}
	if _, err := f.svc.StartConfirmation(ctx, me, f.sub, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Confirm(ctx, me, f.sub, 3, []string{pledgeExplain, pledgeAllergy}); err != nil {
		t.Fatal(err)
	}
	first := f.store.confirms[f.sub][f.actor].At
	f.now = f.now.Add(time.Hour)
	// 二度目は、時刻を変えずに成功する（宣誓を送らなくてもよい）
	if _, err := f.svc.Confirm(ctx, me, f.sub, 3, nil); err != nil {
		t.Fatalf("確認が済んだ人の二度目: %v", err)
	}
	if got := f.store.confirms[f.sub][f.actor].At; !got.Equal(first) {
		t.Fatalf("二度目で時刻が変わった: %v -> %v", first, got)
	}
}

func TestAddedRoleReturnsToUnconfirmed(t *testing.T) {
	ctx := context.Background()
	f, _ := pledgeFixture(t)
	me := Viewer{PersonID: f.actor}
	const cookPledge = "調理の衛生を守ります。"
	f.store.rules.ConfirmPledges = append(f.store.rules.ConfirmPledges, domain.Pledge{Role: "cook", Statements: []string{cookPledge}})
	if _, err := f.svc.StartConfirmation(ctx, me, f.sub, 2); err != nil {
		t.Fatal(err)
	}
	// 確認するとき、代表者の宣誓は二つだけ（調理の役割はまだない）
	if _, err := f.svc.Confirm(ctx, me, f.sub, 3, []string{pledgeExplain, pledgeAllergy}); err != nil {
		t.Fatalf("確認: %v", err)
	}
	// 確認のあとで、代表者が調理従事者も兼ねる（名簿が変わる）。宣誓が増えて未確認に戻る
	f.store.holders["cook"] = append(f.store.holders["cook"], f.actor)
	view, err := f.svc.ConfirmationOf(ctx, me, f.sub)
	if err != nil {
		t.Fatal(err)
	}
	if view.Complete {
		t.Fatal("宣誓が増えた人が、まだ確認済みのまま")
	}
	for _, c := range view.Confirmers {
		if c.PersonID == f.actor && (c.ConfirmedAt != nil || len(c.Pledges) != 3) {
			t.Fatalf("代表者の状態: %+v", c)
		}
	}
	if _, err := f.svc.Confirm(ctx, me, f.sub, 3, []string{pledgeExplain, pledgeAllergy}); !errors.Is(err, domain.ErrPledgesRequired) {
		t.Fatalf("増えた宣誓に同意せずに確認できた: %v", err)
	}
	// 増えた宣誓も含めて同意すると、もう一度確認でき、記録は新しい文と時刻になる
	f.now = f.now.Add(time.Hour)
	if _, err := f.svc.Confirm(ctx, me, f.sub, 3, []string{pledgeExplain, pledgeAllergy, cookPledge}); err != nil {
		t.Fatalf("宣誓を満たしての再確認: %v", err)
	}
	if rec := f.store.confirms[f.sub][f.actor]; len(rec.Pledges) != 3 || !rec.At.Equal(f.now) {
		t.Fatalf("再確認の記録: %+v", rec)
	}
}

func TestSubmitCopiesConfirmationsIntoTheRevision(t *testing.T) {
	ctx := context.Background()
	f, cook := pledgeFixture(t)
	me := Viewer{PersonID: f.actor}
	if _, err := f.svc.StartConfirmation(ctx, me, f.sub, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Confirm(ctx, me, f.sub, 3, []string{pledgeExplain, pledgeAllergy}); err != nil {
		t.Fatal(err)
	}
	confirmedAt := f.store.confirms[f.sub][f.actor].At
	if _, err := f.svc.Confirm(ctx, Viewer{PersonID: cook}, f.sub, 3, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, f.actor, f.sub, 3); err != nil {
		t.Fatalf("提出: %v", err)
	}
	revs, err := f.svc.Revisions(ctx, f.sub)
	if err != nil || len(revs) != 1 {
		t.Fatalf("改訂: %v %v", revs, err)
	}
	byRev, err := f.svc.RevisionConfirmations(ctx, f.sub)
	if err != nil {
		t.Fatal(err)
	}
	got := byRev[revs[0].ID]
	if len(got) != 2 {
		t.Fatalf("改訂の確認の記録 = %+v, want 2 件", got)
	}
	for _, c := range got {
		switch c.PersonID {
		case f.actor:
			if !slices.Equal(c.Roles, []string{"representative"}) || !slices.Equal(c.Pledges, []string{pledgeExplain, pledgeAllergy}) || !c.ConfirmedAt.Equal(confirmedAt) {
				t.Errorf("代表者の記録: %+v", c)
			}
		case cook:
			if !slices.Equal(c.Roles, []string{"cook"}) || len(c.Pledges) != 0 {
				t.Errorf("調理従事者の記録: %+v", c)
			}
		default:
			t.Errorf("知らない人の記録: %+v", c)
		}
		if c.Name == "" {
			t.Errorf("名前が空: %+v", c)
		}
	}
	if len(f.store.confirms[f.sub]) != 0 {
		t.Fatal("提出で確認の記録が残った")
	}
	if n := len(json.RawMessage(revs[0].Data)); n == 0 {
		t.Fatal("改訂の中身がない")
	}
}
