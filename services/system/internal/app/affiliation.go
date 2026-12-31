package app

import (
	"context"
	"net/http"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// Affiliation は、KOS に所属のある人かを確かめる（10-FR-78）。
// 学校のアカウントがあれば誰でもログインできるので、組織図とマップの運営データは、所属のある人にだけ見せる。
type Affiliation struct{ R *tx.PgxRunner }

// affiliatedQuery の所属: 今の年度の部門・団体の構成員・担当教員・審査の役割・執行部と放送部（とその担当者）。
const affiliatedQuery = `SELECT
  EXISTS (SELECT 1 FROM staff_assignment x JOIN fiscal_year f ON f.id = x.fiscal_year_id WHERE x.person_id = $1 AND f.is_current)
  OR EXISTS (SELECT 1 FROM membership x JOIN participation p ON p.id = x.participation_id JOIN fiscal_year f ON f.id = p.fiscal_year_id WHERE x.person_id = $1 AND f.is_current)
  OR EXISTS (SELECT 1 FROM participation_advisor x JOIN fiscal_year f ON f.id = x.fiscal_year_id WHERE x.person_id = $1 AND f.is_current)
  OR EXISTS (SELECT 1 FROM role_assignment x JOIN fiscal_year f ON f.id = x.fiscal_year_id WHERE x.person_id = $1 AND f.is_current)
  OR EXISTS (SELECT 1 FROM license_group_member x WHERE x.person_id = $1)
  OR EXISTS (SELECT 1 FROM license_group_admin x WHERE x.person_id = $1)`

// has は、所属のある人（と管理者）かを返す（応答は書かない）。
func (a *Affiliation) has(ctx context.Context) (bool, error) {
	p := port.PrincipalFrom(ctx)
	if p == nil {
		return false, nil
	}
	if p.IsAdmin {
		return true, nil
	}
	ok := false
	// 自分の所属の有無だけを返すので、行の見え方の制限を外して読む
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		return a.R.Querier(ctx).QueryRow(ctx, affiliatedQuery, p.PersonID).Scan(&ok)
	})
	return ok, err
}

// allow は、所属のある人（と管理者）なら true。なければ 403 を書いて false を返す。
func (a *Affiliation) allow(ctx context.Context) (bool, error) {
	ok, err := a.has(ctx)
	if err != nil {
		return false, err
	}
	if !ok {
		if w, r := web.HTTPFrom(ctx); w != nil && r != nil {
			httpx.WriteProblem(w, r, http.StatusForbidden, "forbidden", "you do not have permission for this operation", "")
		}
	}
	return ok, nil
}
