package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	votesapp "github.com/fumikun/hr/services/system/internal/votes/app"
)

func fixture(t *testing.T, votesStatus int) (*httptest.Server, *string) {
	t.Helper()
	auth := new(string)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/admin/votes", func(w http.ResponseWriter, r *http.Request) {
		*auth = r.Header.Get("Authorization")
		if votesStatus != 200 {
			http.Error(w, "x", votesStatus)
			return
		}
		_, _ = w.Write([]byte(`{"shops":[{"id":"s1","votes":3},{"id":"s2","votes":0}],"exhibitions":[],"shop_voters":10,"exhibition_voters":4}`))
	})
	mux.HandleFunc("/2026/app/vote-candidates.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"shops":[{"id":"s1","name":"たこ焼き","org":"部","location":"A1"},{"id":"s2","name":"焼きそば","location":"A2"}],"exhibitions":[]}`))
	})
	mux.HandleFunc("/2026/app/catalog.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"shops":[{"id":"s1","name":"たこ焼き","menu":[{"id":"m","name":"6個","price":500}]}],"exhibitions":[{"id":"e1","name":"展示"}]}`))
	})
	mux.HandleFunc("/2026/app/huge.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"shops":[],"exhibitions":[],"pad":"` + strings.Repeat("x", votesapp.MaxExternalBytes) + `"}`))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, auth
}

func TestFetchResults(t *testing.T) {
	ts, auth := fixture(t, 200)
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	s := votesapp.New(votesapp.Config{APIURL: ts.URL, Token: "tok", CandidatesURL: ts.URL + "/2026/app/vote-candidates.json"}, nil, func() time.Time { return now })
	r, err := s.FetchResults(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *auth != "Bearer tok" {
		t.Errorf("Authorization: %q", *auth)
	}
	if len(r.Shops) != 2 || r.Shops[0].ID != "s1" || *r.Shops[0].Rank != 1 || r.Shops[1].Rank != nil || r.ShopVoters != 10 || !r.FetchedAt.Equal(now) {
		t.Fatalf("results: %+v", r)
	}
}

func TestFetchResultsUpstreamErrorAndDisabled(t *testing.T) {
	ts, _ := fixture(t, 500)
	s := votesapp.New(votesapp.Config{APIURL: ts.URL, Token: "tok", CandidatesURL: ts.URL + "/2026/app/vote-candidates.json"}, nil, nil)
	if _, err := s.FetchResults(context.Background()); err == nil {
		t.Fatal("上流の 500 がエラーにならない")
	}
	off := votesapp.New(votesapp.Config{}, nil, nil)
	if off.VotesEnabled() || off.CatalogEnabled() {
		t.Fatal("設定がないのに有効")
	}
	if _, err := off.FetchResults(context.Background()); err != votesapp.ErrNotConfigured {
		t.Fatalf("err = %v", err)
	}
}

func TestCatalogURLDerivedAndLimits(t *testing.T) {
	ts, _ := fixture(t, 200)
	// VOTES_CATALOG_URL がなければ、候補の URL の末尾を catalog.json に置き換える
	s := votesapp.New(votesapp.Config{CandidatesURL: ts.URL + "/2026/app/vote-candidates.json"}, nil, nil)
	c, err := s.FetchCatalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Shops) != 1 || c.Shops[0].Menu[0].Price != 500 || c.Shops[0].Org != "" || len(c.Exhibitions) != 1 {
		t.Fatalf("catalog: %+v", c)
	}
	// 大きすぎる応答は捨てる
	big := votesapp.New(votesapp.Config{CatalogURL: ts.URL + "/2026/app/huge.json"}, nil, nil)
	if _, err := big.FetchCatalog(context.Background()); err == nil {
		t.Fatal("上限を超える応答を受け入れた")
	}
}
