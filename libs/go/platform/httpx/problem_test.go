package httpx

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestWriteProblemExtCarriesDetails(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/participations/x/memberships", nil)
	WriteProblemExt(rec, req, 409, "rule-violation", "登録のルールに合いません", "", map[string]any{
		"rule": "exclusive-role", "personId": "p1", "status": 999, // 標準のキーは上書きしない
	})
	if rec.Code != 409 || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("応答: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["rule"] != "exclusive-role" || body["personId"] != "p1" {
		t.Fatalf("拡張のメンバー: %v", body)
	}
	if body["status"] != float64(409) || body["type"] != ProblemBase+"rule-violation" {
		t.Fatalf("標準のメンバーが上書きされた: %v", body)
	}
}
