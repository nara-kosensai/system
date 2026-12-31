package domain

import (
	"errors"
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestFiscalYearNormalize(t *testing.T) {
	ok := func(f *FiscalYear) {
		t.Helper()
		if err := f.Normalize(); err != nil {
			t.Fatalf("正しいはずが失敗: %v（%+v）", err, f)
		}
	}
	bad := func(f *FiscalYear) {
		t.Helper()
		if err := f.Normalize(); !errors.Is(err, ErrFiscalYearInvalid) {
			t.Fatalf("失敗するはずが %v（%+v）", err, f)
		}
	}

	f := FiscalYear{Number: 2026, Name: "使わない", Days: []time.Time{day("2027-02-03"), day("2027-02-01"), day("2027-02-01")}}
	ok(&f)
	if f.Name != "2026年度" {
		t.Errorf("西暦から決まる名前: %q", f.Name)
	}
	if len(f.Days) != 2 || !f.Days[0].Equal(day("2027-02-01")) || !f.Days[1].Equal(day("2027-02-03")) {
		t.Errorf("会期の日の並びと重複: %v", f.Days)
	}

	// 時刻は落とす
	withTime := time.Date(2027, 2, 1, 15, 30, 0, 0, time.FixedZone("JST", 9*3600))
	g := FiscalYear{Number: 2026, Days: []time.Time{withTime}}
	ok(&g)
	if !g.Days[0].Equal(day("2027-02-01")) {
		t.Errorf("時刻が残った: %v", g.Days[0])
	}

	prep := day("2027-01-15")
	ok(&FiscalYear{Number: 2026, Days: []time.Time{day("2027-02-01")}, PrepFrom: &prep})
	ok(&FiscalYear{Number: 2026, PrepFrom: &prep}) // 会期の日がなければ比べない

	bad(&FiscalYear{Number: 60}) // 回ではなく西暦
	bad(&FiscalYear{Number: 1999})
	bad(&FiscalYear{Number: 2101})
	same := day("2027-02-01")
	bad(&FiscalYear{Number: 2026, Days: []time.Time{same}, PrepFrom: &same}) // 準備は初日より前
	late := day("2027-02-10")
	bad(&FiscalYear{Number: 2026, Days: []time.Time{day("2027-02-01")}, PrepFrom: &late})
}

func TestFiscalYearTransition(t *testing.T) {
	allowed := [][2]FiscalYearStatus{
		{FiscalYearPrep, FiscalYearSession},
		{FiscalYearSession, FiscalYearClosed},
		{FiscalYearSession, FiscalYearPrep}, // 取り消し
		{FiscalYearClosed, FiscalYearArchived},
	}
	for _, c := range allowed {
		f := FiscalYear{Status: c[0]}
		if err := f.TransitionTo(c[1]); err != nil || f.Status != c[1] {
			t.Errorf("%s→%s: %v（状態 %s）", c[0], c[1], err, f.Status)
		}
	}

	denied := [][2]FiscalYearStatus{
		{FiscalYearPrep, FiscalYearClosed},
		{FiscalYearPrep, FiscalYearArchived},
		{FiscalYearPrep, FiscalYearPrep},
		{FiscalYearClosed, FiscalYearSession},
		{FiscalYearClosed, FiscalYearPrep},
		{FiscalYearArchived, FiscalYearPrep},
		{FiscalYearArchived, FiscalYearClosed},
	}
	for _, c := range denied {
		f := FiscalYear{Status: c[0]}
		if err := f.TransitionTo(c[1]); !errors.Is(err, ErrInvalidTransition) || f.Status != c[0] {
			t.Errorf("%s→%s は許されないはず: %v（状態 %s）", c[0], c[1], err, f.Status)
		}
	}
}

func TestValidFiscalYearStatus(t *testing.T) {
	for _, s := range []string{"prep", "session", "closed", "archived"} {
		if !ValidFiscalYearStatus(s) {
			t.Errorf("%s は正しいはず", s)
		}
	}
	if ValidFiscalYearStatus("") || ValidFiscalYearStatus("open") {
		t.Error("正しくない値を通した")
	}
}
