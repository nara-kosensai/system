// Package app は高専祭アプリのタイムテーブルの遅延を読み書きする（SPEC-02 段6の一部）。
//
//   - 読む: GET /api/v1/events/progress（公開）
//   - 書く: PUT /api/v1/admin/events/progress/{key}（Bearer トークン必須。得票数と同じ VOTES_API_TOKEN）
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

	"github.com/fumikun/hr/services/system/internal/progress/domain"
)

// MaxExternalBytes は外部サービスの応答の上限。
const MaxExternalBytes = 1024 * 1024

// ErrNotConfigured は取り込み先の設定がないこと。
var ErrNotConfigured = errors.New("progress: not configured")

// Slot は時間割の1枠と、その遅延。
type Slot struct {
	domain.Slot
	DelayMinutes int
}

// Progress は一覧の結果。
type Progress struct {
	FetchedAt time.Time
	Slots     []Slot
}

// Service は遅延の読み書き。
type Service struct {
	apiURL string
	token  string
	client *http.Client
	now    func() time.Time
}

// New は Service を作る。client が nil なら 5 秒で切れる既定のものを使う。
func New(apiURL, token string, client *http.Client, now func() time.Time) *Service {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	if now == nil {
		now = time.Now
	}
	return &Service{apiURL: strings.TrimSpace(apiURL), token: strings.TrimSpace(token), client: client, now: now}
}

// Enabled は設定があるか（URL とトークンの両方）。
func (s *Service) Enabled() bool { return s.apiURL != "" && s.token != "" }

// Fetch は遅延の一覧を取る。
func (s *Service) Fetch(ctx context.Context) (*Progress, error) {
	if !s.Enabled() {
		return nil, ErrNotConfigured
	}
	u, err := s.join("/api/v1/events/progress")
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("progress: %s returned %d", u, res.StatusCode)
	}
	body, err := readLimited(res.Body)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Delays map[string]json.Number `json:"delays"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("progress: unexpected response format: %w", err)
	}
	out := &Progress{FetchedAt: s.now().UTC()}
	for _, t := range domain.Timetable {
		d := 0
		if n, ok := raw.Delays[t.Key]; ok {
			v, err := n.Int64()
			if err != nil {
				return nil, fmt.Errorf("progress: delay value is not an integer: %s", t.Key)
			}
			d = int(v)
		}
		out.Slots = append(out.Slots, Slot{Slot: t, DelayMinutes: d})
	}
	return out, nil
}

// SetDelay は遅延を登録する（0 で登録を消す）。
func (s *Service) SetDelay(ctx context.Context, key string, minutes int) error {
	if !s.Enabled() {
		return ErrNotConfigured
	}
	u, err := s.join("/api/v1/admin/events/progress/" + url.PathEscape(key))
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]int{"delay_minutes": minutes})
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, MaxExternalBytes))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("progress: %s returned %d", u, res.StatusCode)
	}
	return nil
}

func (s *Service) join(p string) (string, error) {
	base, err := url.Parse(s.apiURL)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(p)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(ref).String(), nil
}

func readLimited(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxExternalBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxExternalBytes {
		return nil, errors.New("progress: response is too large")
	}
	return b, nil
}
