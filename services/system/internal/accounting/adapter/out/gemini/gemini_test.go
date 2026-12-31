package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fumikun/hr/services/system/internal/accounting/app"
)

// 見本の応答（実際の API は呼ばない）
const sample = `{"candidates":[{"content":{"parts":[{"text":"{\"payee\":\"文房具店\",\"purchasedOn\":\"2026-10-03\",\"amountYen\":2000,\"lines\":[{\"kind\":\"item\",\"name\":\"ノート\",\"quantity\":\"2\",\"unitPriceYen\":1000,\"amountYen\":2000}]}"}]}}]}`

func TestReadReceiptSendsPDFInlineAndParsesSample(t *testing.T) {
	var gotKey string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		if r.URL.Path != "/v1beta/models/test-model:generateContent" {
			t.Errorf("path: %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		_, _ = io.WriteString(w, sample)
	}))
	defer srv.Close()
	c := New("key-123", "test-model", srv.URL).(*Client)
	s, err := c.ReadReceipt(context.Background(), []byte("%PDF-1.4"))
	if err != nil {
		t.Fatalf("読めない: %v", err)
	}
	if gotKey != "key-123" {
		t.Fatal("鍵がヘッダーに入っていない")
	}
	raw, _ := json.Marshal(gotBody)
	if !strings.Contains(string(raw), `"inlineData"`) || !strings.Contains(string(raw), `"application/pdf"`) || !strings.Contains(string(raw), `"responseSchema"`) {
		t.Fatalf("リクエストの形が違う: %s", raw)
	}
	if s.Payee != "文房具店" || s.AmountYen != 2000 || len(s.Lines) != 1 {
		t.Fatalf("結果が違う: %+v", s)
	}
}

func TestReadReceiptFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"not json"}]}}]}`)
	}))
	defer srv.Close()
	c := New("k", "", srv.URL).(*Client)
	if _, err := c.ReadReceipt(context.Background(), []byte("x")); !errors.Is(err, app.ErrReadInvalid) {
		t.Fatalf("形が違うのに通った: %v", err)
	}
	// 鍵がないとき
	if _, err := New("", "", "").ReadReceipt(context.Background(), []byte("x")); !errors.Is(err, app.ErrReaderUnavailable) {
		t.Fatalf("鍵がないのに使えた: %v", err)
	}
	// 通信が止まっているとき
	down := New("k", "", "http://127.0.0.1:1").(*Client)
	if _, err := down.ReadReceipt(context.Background(), []byte("x")); !errors.Is(err, app.ErrReaderUnavailable) {
		t.Fatalf("止まっているのに通った: %v", err)
	}
}
