// Package httpx は HTTP 層の共通部品（エラー応答、ミドルウェア、ヘルスチェック）を持つ。
package httpx

import (
	"encoding/json"
	"net/http"
)

// ProblemBase は problem+json の type の基底（README §2）。
const ProblemBase = "https://hr.nara-kosensai.com/problems/"

// Problem は RFC 9457 の problem details。
type Problem struct {
	Type     string         `json:"type"`
	Title    string         `json:"title"`
	Status   int            `json:"status"`
	Detail   string         `json:"detail,omitempty"`
	Instance string         `json:"instance,omitempty"`
	Extra    map[string]any `json:"-"`
}

// WriteProblem は problem+json を書く。name は type の末尾（例: forbidden-origin）。
func WriteProblem(w http.ResponseWriter, r *http.Request, status int, name, title, detail string) {
	WriteProblemExt(w, r, status, name, title, detail, nil)
}

// WriteProblemExt は拡張のメンバー（例: rule・personId。10-FR-48）つきの problem+json を書く。
// 拡張のキーは type などの標準のキーと重ならないものだけを使う。
func WriteProblemExt(w http.ResponseWriter, r *http.Request, status int, name, title, detail string, ext map[string]any) {
	p := Problem{Type: ProblemBase + name, Title: title, Status: status, Detail: detail}
	if id := RequestID(r.Context()); id != "" {
		p.Instance = "urn:request:" + id
	}
	body := map[string]any{"type": p.Type, "title": p.Title, "status": p.Status}
	if p.Detail != "" {
		body["detail"] = p.Detail
	}
	if p.Instance != "" {
		body["instance"] = p.Instance
	}
	for k, v := range ext {
		if _, reserved := body[k]; !reserved {
			body[k] = v
		}
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
