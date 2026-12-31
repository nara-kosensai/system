package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/system/internal/api"
	secpg "github.com/fumikun/hr/services/system/internal/security/adapter/out/pg"
	secapp "github.com/fumikun/hr/services/system/internal/security/app"
	secdomain "github.com/fumikun/hr/services/system/internal/security/domain"
)

// reportsPath は違反報告の受け口（Reporting-Endpoints と report-uri の送り先）。
const reportsPath = "/api/v1/reports"

// ProvideReports は違反報告の集計を作る。
func ProvideReports(cfg *config.Config, pool *pgxpool.Pool) *secapp.Service {
	return &secapp.Service{Store: secpg.NewStore(pool), OwnOrigin: ownOrigin(cfg), Now: time.Now}
}

// ReportsHandler は POST /api/v1/reports（SPEC-19 の 19-FR-12）。
type ReportsHandler struct {
	Reports *secapp.Service
	Cfg     *config.Config
	Log     *slog.Logger
}

func (h *ReportsHandler) ReceiveReports(ctx context.Context, req api.ReceiveReportsRequestObject) (api.ReceiveReportsResponseObject, error) {
	w, r := web.HTTPFrom(ctx)
	var reports []map[string]any
	var legacy []byte
	switch {
	case req.ApplicationReportsPlusJSONBody != nil:
		reports = *req.ApplicationReportsPlusJSONBody
		if reports == nil {
			reports = []map[string]any{}
		}
	case req.Body != nil:
		b, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		legacy = b
	}
	err := h.Reports.Receive(ctx, web.ClientIP(r, h.Cfg.TrustProxy), reports, legacy)
	if errors.Is(err, secapp.ErrRateLimited) {
		w.Header().Set("Retry-After", "60")
		httpx.WriteProblem(w, r, http.StatusTooManyRequests, "rate-limited", "please wait a moment and try again", "")
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return api.ReceiveReports204Response{}, nil
}

// reportsGuard は違反報告の要求を、生成したハンドラに渡す前に絞る。
// 本文は 64KB まで、種類は application/reports+json と application/csp-report だけ。
// 報告はブラウザが自分で送るので、Sec-Fetch-Site・Origin の検査（19-FR-20）からは外す（SameOrigin の skip）。
func reportsGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mt != "application/reports+json" && mt != "application/csp-report" {
			httpx.WriteProblem(w, r, http.StatusUnsupportedMediaType, "unsupported-media-type", "this body format is not accepted", "")
			return
		}
		if r.ContentLength > secdomain.MaxBodyBytes {
			httpx.WriteProblem(w, r, http.StatusRequestEntityTooLarge, "too-large", "the submitted content is too large", "")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, secdomain.MaxBodyBytes)
		next.ServeHTTP(w, r)
	})
}
