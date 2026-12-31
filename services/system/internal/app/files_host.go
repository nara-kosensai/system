package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
	filesdomain "github.com/fumikun/hr/services/system/internal/files/domain"
)

// FilesHost は配信の口（FILES_ADDR。FILES_PUBLIC_ORIGIN があるときだけ。SPEC-11 11-FR-54）。KOS と同じプロセスの別の口で、
// 別の origin（files.nara-kosensai.com）。口に載るのは GET /f/{token} だけ。Cookie も KOS の API もなく、署名が認可する。
type FilesHost struct{ Handler http.Handler }

// ProvideFilesHost は配信の口を組み立てる。FILES_PUBLIC_ORIGIN がなければ nil（配信の口は開かない）。
func ProvideFilesHost(cfg *config.Config, log *slog.Logger, svc *filesapp.Service) *FilesHost {
	if !cfg.FilesEnabled() || svc.Delivery == nil {
		return nil
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /f/{token}", filesDeliver(svc, log, config.OriginOf(cfg.AuthURL)))
	return &FilesHost{Handler: httpx.Chain(mux, httpx.WithRequestID(), httpx.Recover(log), httpx.AccessLog(log, 300*time.Millisecond))}
}

// filesDeliver は署名を確かめ、中身を R2 から読んで流す（要配慮は開いて流す）。owner は KOS の origin（frame-ancestors）。
func filesDeliver(svc *filesapp.Service, log *slog.Logger, owner string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		g, err := svc.Delivery.Open(r.PathValue("token"))
		switch {
		case errors.Is(err, filesdomain.ErrLinkExpired):
			httpx.WriteProblem(w, r, http.StatusGone, "link-expired", "the download link has expired", "")
			return
		case err != nil:
			httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
			return
		}
		d, err := svc.Serve(r.Context(), g)
		if err != nil {
			if st, typ, title, ok := filesProblem(err); ok {
				httpx.WriteProblem(w, r, st, typ, title, "")
				return
			}
			log.ErrorContext(r.Context(), "files: delivery", "err", err, "request_id", httpx.RequestID(r.Context()))
			httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
			return
		}
		setDeliveryHeaders(w.Header(), d, owner)
		w.Header().Set("Content-Length", strconv.Itoa(len(d.Data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(d.Data)
	}
}

// setDeliveryHeaders は配信の応答ヘッダーを決める（11-FR-54）。
// Content-Disposition は、PDF の見本など画面内に出すものだけ inline。CSP は sandbox で、枠に入れられるのは KOS の origin だけ。
// nosniff・no-store。別オリジン（KOS の画面）から <img> で読むため CORP は same-site（system と files は同じサイト）。
// Referrer は付けない。
func setDeliveryHeaders(h http.Header, d filesapp.Delivered, owner string) {
	disp := "attachment"
	if d.Inline {
		disp = "inline"
	}
	h.Set("Content-Type", d.ContentType)
	h.Set("Content-Disposition", httpx.ContentDisposition(disp, d.Filename))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox; frame-ancestors "+owner)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-site")
	h.Set("X-Robots-Tag", httpx.RobotsNoIndex)
	h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
}

// filesPurgeDaily は毎日（日本時間の4時）、削除の印から30日たった R2 の中身を消す（SPEC-19 19-NFR-21）。
func filesPurgeDaily(svc *filesapp.Service, log *slog.Logger, clk clock.Clock) func(context.Context) {
	jst := time.FixedZone("JST", 9*60*60)
	return func(ctx context.Context) {
		for {
			now := clk.Now().In(jst)
			next := time.Date(now.Year(), now.Month(), now.Day(), 4, 0, 0, 0, jst)
			if !next.After(now) {
				next = next.AddDate(0, 0, 1)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(next.Sub(now)):
			}
			n, err := svc.PurgeDeleted(ctx)
			if err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "files: 削除の印から30日の中身の消去", "err", err, "purged", n)
				continue
			}
			log.InfoContext(ctx, "files: 削除の印から30日の中身を消しました", "purged", n)
		}
	}
}
