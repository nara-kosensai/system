// Package gemini は、領収書の PDF を Gemini の generateContent で読み取る実装。
// 鍵は環境変数 GEMINI_API_KEY だけから読む（コードや PR に書かない）。モデル名は GEMINI_MODEL で変えられる。
package gemini

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/fumikun/hr/services/system/internal/accounting/app"
)

const (
	defaultEndpoint = "https://generativelanguage.googleapis.com"
	// DefaultModel は、構造化出力の対応が資料にある安定版の Flash。提供終了の予定は未定（資料では 3.6 Flash への移行を案内）。GEMINI_MODEL で変えられる。
	DefaultModel = "gemini-3.5-flash"
	// maxPDFBytes は、インラインで送る PDF の上限（公式の上限を確かめるまでの安全側の値）。
	maxPDFBytes = 20 << 20
)

const prompt = `この領収書の PDF を読み取り、指定の形の JSON だけを返してください。
payee は購入先、purchasedOn は購入日（YYYY-MM-DD、不明なら空）、amountYen は合計（円、整数）。
lines は明細。kind は item（品物）/ shipping（送料）/ discount（値引き）/ point（ポイント）/ tax（税）のどれか。
item は quantity（数量、文字列）と unitPriceYen（単価、円）を入れる。読めないところは推測せず空にする。`

// responseSchema は JSON の形（generationConfig の responseSchema）。
var responseSchema = map[string]any{
	"type": "OBJECT",
	"properties": map[string]any{
		"payee":       map[string]any{"type": "STRING"},
		"purchasedOn": map[string]any{"type": "STRING"},
		"amountYen":   map[string]any{"type": "INTEGER"},
		"lines": map[string]any{"type": "ARRAY", "items": map[string]any{
			"type": "OBJECT",
			"properties": map[string]any{
				"kind":         map[string]any{"type": "STRING"},
				"name":         map[string]any{"type": "STRING"},
				"quantity":     map[string]any{"type": "STRING"},
				"unitPriceYen": map[string]any{"type": "INTEGER"},
				"amountYen":    map[string]any{"type": "INTEGER"},
			},
			"required": []string{"kind", "name", "amountYen"},
		}},
	},
	"required": []string{"payee", "amountYen", "lines"},
}

// Client は Gemini の読み取り。鍵がなければ使えない（ErrReaderUnavailable）。
type Client struct {
	APIKey   string
	Model    string
	Endpoint string
	HTTP     *http.Client
}

// New は環境変数から組み立てる。鍵がなければ、使えない読み取りを返す。
func New(apiKey, model, endpoint string) app.ReceiptReader {
	if apiKey == "" {
		return unavailable{}
	}
	if model == "" {
		model = DefaultModel
	}
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	return &Client{APIKey: apiKey, Model: model, Endpoint: endpoint, HTTP: &http.Client{Timeout: 90 * time.Second}}
}

type unavailable struct{}

func (unavailable) ReadReceipt(context.Context, []byte) (app.ReadSuggestion, error) {
	return app.ReadSuggestion{}, app.ErrReaderUnavailable
}

// ReadReceipt は PDF を読む。形が違えば app.ErrReadInvalid、通信や上限の問題は ErrReaderUnavailable。
func (c *Client) ReadReceipt(ctx context.Context, pdf []byte) (app.ReadSuggestion, error) {
	if len(pdf) > maxPDFBytes {
		return app.ReadSuggestion{}, app.ErrReadInvalid
	}
	body, err := json.Marshal(map[string]any{
		"contents": []any{map[string]any{"parts": []any{
			map[string]any{"inlineData": map[string]any{"mimeType": "application/pdf", "data": base64.StdEncoding.EncodeToString(pdf)}},
			map[string]any{"text": prompt},
		}}},
		"generationConfig": map[string]any{
			"responseMimeType": "application/json",
			"responseSchema":   responseSchema,
		},
	})
	if err != nil {
		return app.ReadSuggestion{}, err
	}
	url := fmt.Sprintf("%s/v1beta/models/%s:generateContent", c.Endpoint, c.Model)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return app.ReadSuggestion{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.APIKey)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return app.ReadSuggestion{}, app.ErrReaderUnavailable
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil || res.StatusCode != http.StatusOK {
		return app.ReadSuggestion{}, app.ErrReaderUnavailable
	}
	return parse(raw)
}

type response struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

type reading struct {
	Payee       string `json:"payee"`
	PurchasedOn string `json:"purchasedOn"`
	AmountYen   int64  `json:"amountYen"`
	Lines       []struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Quantity  string `json:"quantity"`
		UnitPrice *int64 `json:"unitPriceYen"`
		Amount    int64  `json:"amountYen"`
	} `json:"lines"`
}

// parse は応答から読み取り結果を取り出し、決まりで確かめる（テストは見本の応答で行う）。
func parse(raw []byte) (app.ReadSuggestion, error) {
	var res response
	if err := json.Unmarshal(raw, &res); err != nil || len(res.Candidates) == 0 || len(res.Candidates[0].Content.Parts) == 0 {
		return app.ReadSuggestion{}, app.ErrReadInvalid
	}
	var r reading
	if err := json.Unmarshal([]byte(res.Candidates[0].Content.Parts[0].Text), &r); err != nil {
		return app.ReadSuggestion{}, app.ErrReadInvalid
	}
	s := app.ReadSuggestion{Payee: r.Payee, PurchasedOn: r.PurchasedOn, AmountYen: r.AmountYen}
	for _, l := range r.Lines {
		s.Lines = append(s.Lines, app.ReadLine{Kind: l.Kind, Name: l.Name, Quantity: l.Quantity, UnitPrice: l.UnitPrice, Amount: l.Amount})
	}
	return app.ValidateSuggestion(s)
}
