// Package app は高専祭来場者アプリ（2026kosensai）から得票数とカタログを取り込む（SPEC-02 段6の一部）。
//
//   - 得票数: アプリのバックエンド GET /api/v1/admin/votes（Bearer トークン必須）
//   - 候補の名前・カタログ: アプリのフロントエンドの公開 JSON（vote-candidates.json・catalog.json）
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/fumikun/hr/services/system/internal/votes/domain"
)

// MaxExternalBytes は外部サービスの応答の上限。超えるものは読まずに捨てる。
const MaxExternalBytes = 1024 * 1024

// ErrNotConfigured は取り込み先の設定がないことを表す（機能ごと無効）。
var ErrNotConfigured = errors.New("votes: not configured")

// Config は取り込み先。
type Config struct {
	APIURL        string // 例: http://backend.prod.svc.cluster.local:8080
	Token         string // バックエンドの VOTE_ADMIN_TOKEN と同じ値
	CandidatesURL string // vote-candidates.json
	CatalogURL    string // 空なら CandidatesURL の末尾を catalog.json にしたもの
}

// Service は取り込みのユースケース。
type Service struct {
	cfg     Config
	client  *http.Client
	now     func() time.Time
	compare domain.Compare
}

// New は Service を作る。client が nil なら 5 秒で切れる既定のものを使う。
func New(cfg Config, client *http.Client, now func() time.Time) *Service {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	if now == nil {
		now = time.Now
	}
	cfg.APIURL, cfg.Token = strings.TrimSpace(cfg.APIURL), strings.TrimSpace(cfg.Token)
	cfg.CandidatesURL, cfg.CatalogURL = strings.TrimSpace(cfg.CandidatesURL), strings.TrimSpace(cfg.CatalogURL)
	if cfg.CatalogURL == "" {
		cfg.CatalogURL = strings.TrimSuffix(cfg.CandidatesURL, "vote-candidates.json")
		if cfg.CatalogURL != "" && cfg.CatalogURL != cfg.CandidatesURL {
			cfg.CatalogURL += "catalog.json"
		} else {
			cfg.CatalogURL = ""
		}
	}
	c := collate.New(language.Und)
	return &Service{cfg: cfg, client: client, now: now, compare: c.CompareString}
}

// VotesEnabled は得票数の取り込みが設定されているか。
func (s *Service) VotesEnabled() bool {
	return s.cfg.APIURL != "" && s.cfg.Token != "" && s.cfg.CandidatesURL != ""
}

// CatalogEnabled はカタログの取り込みが設定されているか。
func (s *Service) CatalogEnabled() bool { return s.cfg.CatalogURL != "" }

func (s *Service) getJSON(ctx context.Context, rawURL, bearer string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("%s: %d", rawURL, res.StatusCode)
	}
	if res.ContentLength > MaxExternalBytes {
		return fmt.Errorf("%s: response too large", rawURL)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, MaxExternalBytes+1))
	if err != nil {
		return err
	}
	if len(body) > MaxExternalBytes {
		return fmt.Errorf("%s: response too large", rawURL)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s: unexpected response shape: %w", rawURL, err)
	}
	return nil
}

type candidateDTO struct {
	ID       *string `json:"id"`
	Name     string  `json:"name"`
	Org      *string `json:"org"`
	Location string  `json:"location"`
}
type countDTO struct {
	ID    *string  `json:"id"`
	Votes *float64 `json:"votes"`
}
type countsDTO struct {
	Shops            []countDTO `json:"shops"`
	Exhibitions      []countDTO `json:"exhibitions"`
	ShopVoters       *float64   `json:"shop_voters"`
	ExhibitionVoters *float64   `json:"exhibition_voters"`
}
type candidatesDTO struct {
	Shops       []candidateDTO `json:"shops"`
	Exhibitions []candidateDTO `json:"exhibitions"`
}

func tooLong(s string, max int) bool { return utf8.RuneCountInString(s) > max }

func (d candidatesDTO) toDomain() ([2][]domain.Candidate, error) {
	var out [2][]domain.Candidate
	for i, list := range [][]candidateDTO{d.Shops, d.Exhibitions} {
		if len(list) > 2000 {
			return out, errors.New("candidates: too many")
		}
		for _, c := range list {
			if c.ID == nil || tooLong(*c.ID, 100) || tooLong(c.Name, 200) || tooLong(c.Location, 200) || (c.Org != nil && tooLong(*c.Org, 200)) {
				return out, errors.New("candidates: unexpected response shape")
			}
			out[i] = append(out[i], domain.Candidate{ID: *c.ID, Name: c.Name, Org: c.Org, Location: c.Location})
		}
	}
	return out, nil
}

func (d countsDTO) toDomain() ([2][]domain.Count, error) {
	var out [2][]domain.Count
	if d.ShopVoters == nil || d.ExhibitionVoters == nil {
		return out, errors.New("counts: unexpected response shape")
	}
	for i, list := range [][]countDTO{d.Shops, d.Exhibitions} {
		if len(list) > 2000 {
			return out, errors.New("counts: too many")
		}
		for _, c := range list {
			if c.ID == nil || c.Votes == nil || tooLong(*c.ID, 100) {
				return out, errors.New("counts: unexpected response shape")
			}
			out[i] = append(out[i], domain.Count{ID: *c.ID, Votes: *c.Votes})
		}
	}
	return out, nil
}

// FetchResults は得票数と候補を取り、順位をつけて返す。
func (s *Service) FetchResults(ctx context.Context) (*domain.VoteResults, error) {
	if !s.VotesEnabled() {
		return nil, ErrNotConfigured
	}
	votesURL, err := url.JoinPath(s.cfg.APIURL, "/api/v1/admin/votes")
	if err != nil {
		return nil, err
	}
	var rawCounts countsDTO
	var rawCands candidatesDTO
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return s.getJSON(gctx, votesURL, s.cfg.Token, &rawCounts) })
	g.Go(func() error { return s.getJSON(gctx, s.cfg.CandidatesURL, "", &rawCands) })
	if err := g.Wait(); err != nil {
		return nil, err
	}
	counts, err := rawCounts.toDomain()
	if err != nil {
		return nil, err
	}
	cands, err := rawCands.toDomain()
	if err != nil {
		return nil, err
	}
	return &domain.VoteResults{
		FetchedAt:        s.now(),
		Shops:            domain.RankRows(cands[0], counts[0], s.compare),
		Exhibitions:      domain.RankRows(cands[1], counts[1], s.compare),
		ShopVoters:       *rawCounts.ShopVoters,
		ExhibitionVoters: *rawCounts.ExhibitionVoters,
	}, nil
}

type menuDTO struct {
	ID          *string  `json:"id"`
	Name        string   `json:"name"`
	Price       *float64 `json:"price"`
	Description string   `json:"description"`
}
type shopDTO struct {
	ID          *string   `json:"id"`
	Name        string    `json:"name"`
	Org         string    `json:"org"`
	Location    string    `json:"location"`
	Description string    `json:"description"`
	Menu        []menuDTO `json:"menu"`
}
type exhibitionDTO struct {
	ID       *string `json:"id"`
	Name     string  `json:"name"`
	Location string  `json:"location"`
	Summary  string  `json:"summary"`
}
type catalogDTO struct {
	Shops       []shopDTO       `json:"shops"`
	Exhibitions []exhibitionDTO `json:"exhibitions"`
}

// FetchCatalog は模擬店・展示・メニューの一覧を取る。
func (s *Service) FetchCatalog(ctx context.Context) (*domain.Catalog, error) {
	if !s.CatalogEnabled() {
		return nil, ErrNotConfigured
	}
	var raw catalogDTO
	if err := s.getJSON(ctx, s.cfg.CatalogURL, "", &raw); err != nil {
		return nil, err
	}
	bad := errors.New("catalog: unexpected response shape")
	if raw.Shops == nil || raw.Exhibitions == nil || len(raw.Shops) > 2000 || len(raw.Exhibitions) > 2000 {
		return nil, bad
	}
	out := &domain.Catalog{FetchedAt: s.now(), Shops: []domain.Shop{}, Exhibitions: []domain.Exhibition{}}
	for _, sh := range raw.Shops {
		if sh.ID == nil || tooLong(*sh.ID, 100) || tooLong(sh.Name, 200) || tooLong(sh.Org, 200) || tooLong(sh.Location, 200) ||
			tooLong(sh.Description, 5000) || len(sh.Menu) > 500 {
			return nil, bad
		}
		d := domain.Shop{ID: *sh.ID, Name: sh.Name, Org: sh.Org, Location: sh.Location, Description: sh.Description, Menu: []domain.MenuItem{}}
		for _, m := range sh.Menu {
			if m.ID == nil || m.Price == nil || tooLong(*m.ID, 100) || tooLong(m.Name, 200) || tooLong(m.Description, 2000) {
				return nil, bad
			}
			d.Menu = append(d.Menu, domain.MenuItem{ID: *m.ID, Name: m.Name, Price: *m.Price, Description: m.Description})
		}
		out.Shops = append(out.Shops, d)
	}
	for _, e := range raw.Exhibitions {
		if e.ID == nil || tooLong(*e.ID, 100) || tooLong(e.Name, 200) || tooLong(e.Location, 200) || tooLong(e.Summary, 5000) {
			return nil, bad
		}
		out.Exhibitions = append(out.Exhibitions, domain.Exhibition{ID: *e.ID, Name: e.Name, Location: e.Location, Summary: e.Summary})
	}
	return out, nil
}
