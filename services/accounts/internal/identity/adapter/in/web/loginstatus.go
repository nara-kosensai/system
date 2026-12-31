package web

import (
	"net/http"
	"strings"
)

// SetLogin は、セッションの Cookie が書かれた応答に Login Status API の Set-Login を付ける（SPEC-07 07-FR-09）。
// 書いた Cookie の値が空か、Max-Age=0 なら logged-out、値があれば logged-in。ログインの応答・ログアウトの応答・
// セッションの失効（読み込みで消す）の応答のすべてで、同じ判定になる。
func SetLogin(sessionName string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(&loginStatusWriter{ResponseWriter: w, name: sessionName}, r)
		})
	}
}

type loginStatusWriter struct {
	http.ResponseWriter
	name  string
	wrote bool
}

func (w *loginStatusWriter) WriteHeader(code int) {
	if !w.wrote {
		w.wrote = true
		w.setLogin()
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *loginStatusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap は下の ResponseWriter を返す（http.ResponseController が使う）。
func (w *loginStatusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *loginStatusWriter) setLogin() {
	for _, v := range w.Header().Values("Set-Cookie") {
		if !strings.HasPrefix(v, w.name+"=") {
			continue
		}
		val, attrs, _ := strings.Cut(strings.TrimPrefix(v, w.name+"="), ";")
		if val == "" || strings.Contains(attrs, "Max-Age=0") || strings.Contains(attrs, "Max-Age=-1") {
			w.Header().Set("Set-Login", "logged-out")
			return
		}
		w.Header().Set("Set-Login", "logged-in")
	}
}
