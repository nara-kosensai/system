package app

import (
	"context"
	"log/slog"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/services/system/internal/api"
	votesapp "github.com/fumikun/hr/services/system/internal/votes/app"
	"github.com/fumikun/hr/services/system/internal/votes/domain"
)

// ProvideVotes は来場者アプリの取り込みを作る。
func ProvideVotes(cfg *config.Config) *votesapp.Service {
	return votesapp.New(votesapp.Config{
		APIURL: cfg.VotesAPIURL, Token: cfg.VotesAPIToken,
		CandidatesURL: cfg.VotesCandidatesURL, CatalogURL: cfg.VotesCatalogURL,
	}, nil, nil)
}

// VotesHandler は GET /api/v1/admin/votes と GET /api/v1/catalog。
// 旧 URL（/api/admin/votes・/api/app/catalog）は server.go で書き換えて、ここに届ける。
// エラーの形は旧 Hono と同じ {error: ...}（画面がこの値で文言を選ぶ）。
type VotesHandler struct {
	Svc *votesapp.Service
	Log *slog.Logger
}

func legacyErr(code string) api.LegacyErrorJSONResponse {
	return api.LegacyErrorJSONResponse{Error: code}
}

func (h *VotesHandler) GetAdminVotes(ctx context.Context, _ api.GetAdminVotesRequestObject) (api.GetAdminVotesResponseObject, error) {
	if !h.Svc.VotesEnabled() {
		return api.GetAdminVotes404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	r, err := h.Svc.FetchResults(ctx)
	if err != nil {
		h.Log.ErrorContext(ctx, "高専祭アプリの得票数を取得できませんでした", "err", err)
		return api.GetAdminVotes502JSONResponse{Error: "votes_unavailable"}, nil
	}
	return api.GetAdminVotes200JSONResponse(voteResultsDTO(r)), nil
}

func (h *VotesHandler) GetCatalog(ctx context.Context, _ api.GetCatalogRequestObject) (api.GetCatalogResponseObject, error) {
	if !h.Svc.CatalogEnabled() {
		return api.GetCatalog404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	c, err := h.Svc.FetchCatalog(ctx)
	if err != nil {
		h.Log.ErrorContext(ctx, "高専祭アプリの模擬店・展示一覧を取得できませんでした", "err", err)
		return api.GetCatalog502JSONResponse{Error: "catalog_unavailable"}, nil
	}
	return api.GetCatalog200JSONResponse(catalogDTO(c)), nil
}

func voteRows(rows []domain.VoteRow) []api.VoteRow {
	out := make([]api.VoteRow, len(rows))
	for i, r := range rows {
		out[i] = api.VoteRow{Id: r.ID, Name: r.Name, Org: r.Org, Location: r.Location, Votes: float32(r.Votes), Rank: r.Rank}
	}
	return out
}

func voteResultsDTO(r *domain.VoteResults) api.VoteResults {
	return api.VoteResults{
		FetchedAt: r.FetchedAt, Shops: voteRows(r.Shops), Exhibitions: voteRows(r.Exhibitions),
		ShopVoters: float32(r.ShopVoters), ExhibitionVoters: float32(r.ExhibitionVoters),
	}
}

func catalogDTO(c *domain.Catalog) api.Catalog {
	out := api.Catalog{FetchedAt: c.FetchedAt, Shops: make([]api.CatalogShop, len(c.Shops)), Exhibitions: make([]api.CatalogExhibition, len(c.Exhibitions))}
	for i, s := range c.Shops {
		menu := make([]api.CatalogMenuItem, len(s.Menu))
		for j, m := range s.Menu {
			menu[j] = api.CatalogMenuItem{Id: m.ID, Name: m.Name, Price: float32(m.Price), Description: m.Description}
		}
		out.Shops[i] = api.CatalogShop{Id: s.ID, Name: s.Name, Org: s.Org, Location: s.Location, Description: s.Description, Menu: menu}
	}
	for i, e := range c.Exhibitions {
		out.Exhibitions[i] = api.CatalogExhibition{Id: e.ID, Name: e.Name, Location: e.Location, Summary: e.Summary}
	}
	return out
}
