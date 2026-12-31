package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fumikun/hr/services/system/internal/progress/domain"
)

func TestFetchFillsZeroForUnknownKeys(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/events/progress" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"delays":{"2026-11-07_1215_38":15,"unknown_key":99}}`)
	}))
	defer srv.Close()
	now := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	s := New(srv.URL+"/ignored/path", "tok", nil, func() time.Time { return now })
	p, err := s.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Slots) != len(domain.Timetable) {
		t.Fatalf("%d 枠", len(p.Slots))
	}
	if p.Slots[0].DelayMinutes != 15 || p.Slots[1].DelayMinutes != 0 {
		t.Errorf("遅延: %+v", p.Slots[:2])
	}
	if !p.FetchedAt.Equal(now) {
		t.Errorf("fetchedAt = %v", p.FetchedAt)
	}
}

func TestSetDelaySendsBearerAndBody(t *testing.T) {
	var gotAuth, gotBody, gotPath, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath, gotMethod = r.Header.Get("Authorization"), r.URL.EscapedPath(), r.Method
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	s := New(srv.URL, " tok ", nil, nil)
	if err := s.SetDelay(context.Background(), "2026-11-07_1215_38", 30); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPut || gotAuth != "Bearer tok" || gotPath != "/api/v1/admin/events/progress/2026-11-07_1215_38" {
		t.Errorf("%s %s auth=%q", gotMethod, gotPath, gotAuth)
	}
	var body map[string]int
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil || body["delay_minutes"] != 30 {
		t.Errorf("body = %s", gotBody)
	}
}

func TestErrorsAndLimits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/bad") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `{"delays":{"x":"not a number"}}`)
	}))
	defer srv.Close()
	s := New(srv.URL, "t", nil, nil)
	if err := s.SetDelay(context.Background(), "bad", 1); err == nil {
		t.Error("上流の 502 を成功にした")
	}
	if _, err := s.Fetch(context.Background()); err == nil {
		t.Error("数値でない遅延を受け付けた")
	}
	if _, err := New("", "", nil, nil).Fetch(context.Background()); err != ErrNotConfigured {
		t.Error("未設定でも取りに行った")
	}
}

func TestCheckDelay(t *testing.T) {
	key := domain.Timetable[0].Key
	cases := []struct {
		key string
		m   int
		err error
	}{
		{key, 0, nil}, {key, 720, nil}, {key, 721, domain.ErrInvalidDelay}, {key, -1, domain.ErrInvalidDelay},
		{"nope", 1, domain.ErrInvalidKey},
	}
	for _, c := range cases {
		if err := domain.CheckDelay(c.key, c.m); err != c.err {
			t.Errorf("%s %d: %v, want %v", c.key, c.m, err, c.err)
		}
	}
}
