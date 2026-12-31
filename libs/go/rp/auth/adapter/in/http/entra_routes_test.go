package http

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/rp/auth/app"
)

// memPreState は pre_session の代わり（ログインを始める試験だけに使う）。
type memPreState struct{}

func (memPreState) PutPre(context.Context, []byte, map[string]json.RawMessage, time.Time) error {
	return nil
}
func (memPreState) GetPre(context.Context, []byte, time.Time) (map[string]json.RawMessage, error) {
	return nil, io.EOF
}

// Microsoft Entra ID に直接つなぐとき、Kosensai ID の経路（FedCM・Back-Channel Logout・アカウントのイベント）は 404 になる。
func TestEntraModeDoesNotRegisterKosensaiIDRoutes(t *testing.T) {
	ent, err := app.NewEntra(app.EntraConfig{Authority: "https://login.microsoftonline.com", ClientID: "c", ClientSecret: "s",
		TenantID: "11111111-2222-3333-4444-555555555555", EmailDomains: []string{"nara-k.ac.jp"}})
	if err != nil {
		t.Fatal(err)
	}
	svc := &app.Service{Entra: ent, Pre: memPreState{}, SiteURL: "https://system.example.test"}
	h := &Handler{Svc: svc, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	same := func(next http.Handler) http.Handler { return next }

	for name, reg := range map[string]func(*http.ServeMux){
		"KOS": func(mux *http.ServeMux) { h.Register(mux, same) },
		"POS": func(mux *http.ServeMux) { h.RegisterSignIn(mux, same) },
	} {
		mux := http.NewServeMux()
		reg(mux)
		for _, p := range []string{"/backchannel-logout", "/internal/account-events", FedCMStartPath, FedCMCompletePath} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, p, nil)
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s: %s は 404 であるべき（got %d）", name, p, rec.Code)
			}
		}
		// ログインの経路は残る（Entra の認可の URL へ送る）
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, LoginPath, nil))
		if rec.Code != http.StatusFound {
			t.Fatalf("%s: ログインは Entra へ送る（got %d）", name, rec.Code)
		}
	}
}

// 写真の口（/api/v1/auth/photo）は、Entra と写真の保存（Photos）があり、KOS の経路（Register）にあるときだけ登録する。
// POS（RegisterSignIn）には登録しない（404）。
func TestEntraPhotoRouteOnlyWhenPhotosAreConfigured(t *testing.T) {
	ent, err := app.NewEntra(app.EntraConfig{Authority: "https://login.microsoftonline.com", ClientID: "c", ClientSecret: "s",
		TenantID: "11111111-2222-3333-4444-555555555555", EmailDomains: []string{"nara-k.ac.jp"}})
	if err != nil {
		t.Fatal(err)
	}
	same := func(next http.Handler) http.Handler { return next }
	logf := slog.New(slog.NewTextHandler(io.Discard, nil))
	get := func(reg func(*http.ServeMux)) int {
		mux := http.NewServeMux()
		reg(mux)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, PhotoPath+"?next=%2Fsettings", nil))
		if rec.Code == http.StatusFound && !strings.Contains(rec.Header().Get("Location"), "/oauth2/v2.0/authorize") {
			t.Fatalf("写真の口は Entra の認可へ送る: %s", rec.Header().Get("Location"))
		}
		return rec.Code
	}

	withPhotos := &Handler{Svc: &app.Service{Entra: ent, Pre: memPreState{}, Photos: photoSink{}, SiteURL: "https://system.example.test"}, Log: logf}
	if code := get(func(m *http.ServeMux) { withPhotos.Register(m, same) }); code != http.StatusFound {
		t.Fatalf("KOS（Photos あり）は写真の口を登録する（got %d）", code)
	}
	noPhotos := &Handler{Svc: &app.Service{Entra: ent, Pre: memPreState{}, SiteURL: "https://system.example.test"}, Log: logf}
	if code := get(func(m *http.ServeMux) { noPhotos.Register(m, same) }); code != http.StatusNotFound {
		t.Fatalf("Photos がなければ 404（got %d）", code)
	}
	if code := get(func(m *http.ServeMux) { withPhotos.RegisterSignIn(m, same) }); code != http.StatusNotFound {
		t.Fatalf("POS は写真の口を登録しない（got %d）", code)
	}
}

// photoSink は写真の保存の代わり（登録の試験だけに使う。保存はしない）。
type photoSink struct{}

func (photoSink) SavePhoto(context.Context, uuid.UUID, []byte) error { return nil }
func (photoSink) PhotoAuto(context.Context, uuid.UUID) (bool, bool, error) {
	return true, false, nil
}
func (photoSink) MarkPhotoAsked(context.Context, uuid.UUID) error { return nil }
