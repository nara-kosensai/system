package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/app"
	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// AnnounceStore は app.AnnounceStore の PostgreSQL 実装（SPEC-12 12-FR-30・31）。
type AnnounceStore struct{ R *tx.PgxRunner }

var _ app.AnnounceStore = (*AnnounceStore)(nil)

// NewAnnounceStore は AnnounceStore を作る。
func NewAnnounceStore(r *tx.PgxRunner) *AnnounceStore { return &AnnounceStore{R: r} }

func (s *AnnounceStore) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// InTx は、ひとまとまりの処理をトランザクションにする。
func (s *AnnounceStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// 対象の一件ごとの宛先の SQL。年度・有効な人・終わった参加を除く条件は共通。
const (
	activeParticipation = `p.fiscal_year_id = $1 AND p.status NOT IN ('rejected', 'ended', 'settled') AND pe.status = 'active'`
	membersFrom         = `FROM membership m JOIN participation p ON p.id = m.participation_id JOIN person pe ON pe.id = m.person_id`
)

// Resolve は対象の人（重複なし・有効な人だけ）を返す。対象ごとに結果を足し合わせる。
func (s *AnnounceStore) Resolve(ctx context.Context, fiscalYearID uuid.UUID, targets []domain.Target) ([]uuid.UUID, error) {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, t := range targets {
		ids, err := s.resolveOne(ctx, fiscalYearID, t)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out, nil
}

func (s *AnnounceStore) resolveOne(ctx context.Context, fy uuid.UUID, t domain.Target) ([]uuid.UUID, error) {
	var query string
	var args []any
	switch t.Kind {
	case domain.TargetAllStaff:
		query = `SELECT pe.id FROM person pe WHERE pe.status = 'active' AND (pe.is_admin OR EXISTS (
  SELECT 1 FROM role_assignment ra WHERE ra.person_id = pe.id AND ra.fiscal_year_id = $1))`
		args = []any{fy}
	case domain.TargetParticipationKind:
		// 追加項目の条件（11-FR-10）。条件がなければ '[]' で、どの参加も合う
		cond, err := conditionsJSON(t.Conditions)
		if err != nil {
			return nil, err
		}
		query = `SELECT DISTINCT m.person_id ` + membersFrom + ` WHERE ` + activeParticipation + ` AND p.kind = $2 AND extra_matches(p.extra, $3::jsonb)`
		args = []any{fy, t.ParticipationKind, cond}
	case domain.TargetParticipationMembers:
		query = `SELECT DISTINCT m.person_id ` + membersFrom + ` WHERE ` + activeParticipation + ` AND p.id = ANY($2::uuid[])`
		args = []any{fy, t.ParticipationIDs}
	case domain.TargetRepresentatives:
		query = `SELECT DISTINCT m.person_id ` + membersFrom + ` WHERE ` + activeParticipation + ` AND m.role = 'representative' AND p.id = ANY($2::uuid[])`
		args = []any{fy, t.ParticipationIDs}
	case domain.TargetOrganizationMembers:
		query = `SELECT DISTINCT m.person_id ` + membersFrom + ` WHERE ` + activeParticipation + ` AND p.organization_id = $2::uuid`
		args = []any{fy, t.OrganizationID}
	case domain.TargetOrganizationRole:
		query = `SELECT DISTINCT m.person_id ` + membersFrom + ` WHERE ` + activeParticipation + ` AND p.organization_id = $2::uuid AND m.role = $3`
		args = []any{fy, t.OrganizationID, t.Role}
	default:
		return nil, domain.ErrInvalidAnnouncement
	}
	rows, err := s.q(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// IsStaff は、その人がその年度の役割表に載っているか。
func (s *AnnounceStore) IsStaff(ctx context.Context, personID, fiscalYearID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM role_assignment WHERE person_id = $1 AND fiscal_year_id = $2)`, personID, fiscalYearID).Scan(&ok)
	return ok, err
}

// conditionsJSON は条件の JSON。空なら '[]'（nil を null にしない）。
func conditionsJSON(cs []domain.Condition) (string, error) {
	if len(cs) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(cs)
	if err != nil {
		return "", fmt.Errorf("notify: conditions: %w", err)
	}
	return string(b), nil
}

// announceCols は配信の記録の列（scanAnnouncement と並べる）。最後は添付の JSON（attachSQL）。
var announceCols = `a.id, a.fiscal_year_id, a.sent_by, a.title, a.body, a.link, a.targets, a.recipient_count, a.created_at, a.scheduled_at, a.sent_at, a.canceled_at, ` + attachSQL("a.id")

// attachSQL は、お知らせ（idExpr の ID）の添付を file_ids の並び順の JSON の配列（id・name・kind・size）にする副問い合わせ。
// 削除の印のあるファイルは除く。N+1 にしないよう、呼ぶ問い合わせの中で一度に取る。
func attachSQL(idExpr string) string {
	return `coalesce((SELECT jsonb_agg(jsonb_build_object('id', f.id, 'name', f.name, 'kind', f.kind, 'size', f.size) ORDER BY x.ord)
  FROM announcement n CROSS JOIN LATERAL jsonb_array_elements_text(n.file_ids) WITH ORDINALITY AS x(id, ord)
  JOIN file_object f ON f.id = x.id::uuid AND f.deleted_at IS NULL WHERE n.id = ` + idExpr + `), '[]'::jsonb)`
}

// decodeAttachments は attachSQL の JSON を添付の一覧にする（添付がなければ nil）。
func decodeAttachments(b []byte) ([]app.Attachment, error) {
	var raw []struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
		Kind string    `json:"kind"`
		Size int64     `json:"size"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	var out []app.Attachment
	for _, r := range raw {
		out = append(out, app.Attachment{ID: r.ID, Name: r.Name, Kind: r.Kind, Size: r.Size})
	}
	return out, nil
}

// rowScanner は一行の読み取り（pgx.Row と pgx.Rows の共通）。
type rowScanner interface {
	Scan(dest ...any) error
}

// scanAnnouncement は announceCols の一行を読む。extra は、列の後ろに続く値（集計など）。
func scanAnnouncement(r rowScanner, extra ...any) (app.Announcement, error) {
	var a app.Announcement
	var targets, atts []byte
	dest := append([]any{&a.ID, &a.FiscalYearID, &a.SentBy, &a.Title, &a.Body, &a.Link, &targets, &a.RecipientCount, &a.CreatedAt,
		&a.ScheduledAt, &a.SentAt, &a.CanceledAt, &atts}, extra...)
	if err := r.Scan(dest...); err != nil {
		return app.Announcement{}, err
	}
	if err := json.Unmarshal(targets, &a.Targets); err != nil {
		return app.Announcement{}, err
	}
	var err error
	a.Attachments, err = decodeAttachments(atts)
	return a, err
}

// InsertAnnouncement は配信の記録を書く。予約は scheduled_at、送るときは sent_at を入れる（CHECK は、どちらかが要る）。
// 添付は file_ids に書く（なしは '[]'）。
func (s *AnnounceStore) InsertAnnouncement(ctx context.Context, a app.Announcement) error {
	targets, err := json.Marshal(a.Targets)
	if err != nil {
		return fmt.Errorf("notify: targets: %w", err)
	}
	files := make([]string, 0, len(a.FileIDs))
	for _, id := range a.FileIDs {
		files = append(files, id.String())
	}
	fileIDs, err := json.Marshal(files)
	if err != nil {
		return fmt.Errorf("notify: file ids: %w", err)
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO announcement (id, fiscal_year_id, sent_by, title, body, link, targets, recipient_count, created_at, scheduled_at, sent_at, file_ids)
VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10, $11, $12::jsonb)`,
		a.ID, a.FiscalYearID, a.SentBy, a.Title, a.Body, a.Link, string(targets), a.RecipientCount, a.CreatedAt, a.ScheduledAt, a.SentAt, string(fileIDs))
	return err
}

// CanReadFile は、人がその添付（file_object の ID）を読めるかを返す（12-FR-36）。
// 送られたお知らせの受信箱の項目を持つ人（取り消したものは除く）か、そのお知らせの年度の役割表に載っている人。
func (s *AnnounceStore) CanReadFile(ctx context.Context, person, file uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (
  SELECT 1 FROM announcement a
  WHERE a.file_ids ? $2::text AND (
    (a.sent_at IS NOT NULL AND a.canceled_at IS NULL AND EXISTS (
      SELECT 1 FROM inbox_item i WHERE i.announcement_id = a.id AND i.person_id = $1))
    OR EXISTS (SELECT 1 FROM role_assignment ra WHERE ra.fiscal_year_id = a.fiscal_year_id AND ra.person_id = $1)))`,
		person, file.String()).Scan(&ok)
	return ok, err
}

// OwnCleanFiles は、owner が上げた・検査を通った・削除されていない・暗号化されていないファイルの数を返す（添付の確かめ）。
func (s *AnnounceStore) OwnCleanFiles(ctx context.Context, owner uuid.UUID, ids []uuid.UUID) (int, error) {
	strs := make([]string, 0, len(ids))
	for _, id := range ids {
		strs = append(strs, id.String())
	}
	var n int
	err := s.q(ctx).QueryRow(ctx, `SELECT count(*)::int FROM file_object
WHERE id = ANY($1::uuid[]) AND owner_id = $2 AND status = 'clean' AND deleted_at IS NULL AND NOT encrypted`, strs, owner).Scan(&n)
	return n, err
}

// Get は配信の記録を一件返す。なければ domain.ErrNotFound。
func (s *AnnounceStore) Get(ctx context.Context, id uuid.UUID) (app.Announcement, error) {
	a, err := scanAnnouncement(s.q(ctx).QueryRow(ctx, `SELECT `+announceCols+` FROM announcement a WHERE a.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Announcement{}, domain.ErrNotFound
	}
	return a, err
}

// CancelScheduled は、まだ送っていない予約を取り消す。取り消せば true（送った後・取り消し済みなら false）。
func (s *AnnounceStore) CancelScheduled(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE announcement SET canceled_at = $2
WHERE id = $1 AND scheduled_at IS NOT NULL AND sent_at IS NULL AND canceled_at IS NULL`, id, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// DueIDs は、送る時刻が来た予約の ID を、古い順に返す。
func (s *AnnounceStore) DueIDs(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id FROM announcement
WHERE sent_at IS NULL AND canceled_at IS NULL AND scheduled_at <= $1 ORDER BY scheduled_at, id LIMIT $2`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// LockDue は、送る時刻が来た予約を行ロックして取る。ほかで取られていれば ok は false（SKIP LOCKED）。
func (s *AnnounceStore) LockDue(ctx context.Context, id uuid.UUID, now time.Time) (app.Announcement, bool, error) {
	a, err := scanAnnouncement(s.q(ctx).QueryRow(ctx, `SELECT `+announceCols+` FROM announcement a
WHERE a.id = $1 AND a.sent_at IS NULL AND a.canceled_at IS NULL AND a.scheduled_at <= $2
FOR UPDATE OF a SKIP LOCKED`, id, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Announcement{}, false, nil
	}
	if err != nil {
		return app.Announcement{}, false, err
	}
	return a, true, nil
}

// Standing は人が有効か・管理者かを返す。いない人は有効でない。
func (s *AnnounceStore) Standing(ctx context.Context, personID uuid.UUID) (app.Standing, error) {
	var st app.Standing
	err := s.q(ctx).QueryRow(ctx, `SELECT status = 'active', is_admin FROM person WHERE id = $1`, personID).Scan(&st.Active, &st.IsAdmin)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Standing{}, nil
	}
	return st, err
}

// MarkSent は送ったことと宛先の数を書く。
func (s *AnnounceStore) MarkSent(ctx context.Context, id uuid.UUID, recipients int, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE announcement SET sent_at = $2, recipient_count = $3 WHERE id = $1 AND sent_at IS NULL`, id, at, recipients)
	return err
}

// MarkCanceled は、送らずに取り消したことを書く（送る前の確かめで無効になったとき）。
func (s *AnnounceStore) MarkCanceled(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE announcement SET canceled_at = $2 WHERE id = $1 AND sent_at IS NULL AND canceled_at IS NULL`, id, at)
	return err
}

// Recipients は配信の宛先と既読を返す。未読が先・名前順。名前は、その年度の参加の名前（一つの問い合わせで）。
func (s *AnnounceStore) Recipients(ctx context.Context, id, fiscalYearID uuid.UUID) ([]app.Recipient, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT pe.display_name, i.read_at IS NOT NULL, coalesce((
    SELECT array_agg(p.name ORDER BY p.name) FROM membership m JOIN participation p ON p.id = m.participation_id
    WHERE m.person_id = pe.id AND p.fiscal_year_id = $2), '{}')
FROM inbox_item i JOIN person pe ON pe.id = i.person_id
WHERE i.announcement_id = $1
ORDER BY (i.read_at IS NOT NULL), pe.display_name, pe.id`, id, fiscalYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Recipient
	for rows.Next() {
		var r app.Recipient
		if err := rows.Scan(&r.DisplayName, &r.Read, &r.Participations); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TargetParticipations は年度の、対象に選べる参加（終わった・却下を除く）。
func (s *AnnounceStore) TargetParticipations(ctx context.Context, fiscalYearID uuid.UUID) ([]app.ParticipationRef, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.id, p.kind, p.name, o.name
FROM participation p JOIN organization o ON o.id = p.organization_id
WHERE p.fiscal_year_id = $1 AND p.status NOT IN ('rejected', 'ended', 'settled')
ORDER BY p.kind, o.name, p.name, p.id`, fiscalYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.ParticipationRef
	for rows.Next() {
		var p app.ParticipationRef
		if err := rows.Scan(&p.ID, &p.Kind, &p.Name, &p.OrganizationName); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ExtraSchemas は年度の追加項目の定義（種類ごと）。
func (s *AnnounceStore) ExtraSchemas(ctx context.Context, fiscalYearID uuid.UUID) ([]app.ExtraSchema, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT kind, schema, ui_schema FROM participation_extra_schema WHERE fiscal_year_id = $1 ORDER BY kind`, fiscalYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.ExtraSchema
	for rows.Next() {
		var e app.ExtraSchema
		var schema, ui []byte
		if err := rows.Scan(&e.Kind, &schema, &ui); err != nil {
			return nil, err
		}
		e.Schema, e.UISchema = schema, ui
		out = append(out, e)
	}
	return out, rows.Err()
}

// ListAnnouncements は年度の配信の記録を、新しい順に返す。既読の数は、結ばれた項目を一つの問い合わせで数える（N+1 にしない）。
func (s *AnnounceStore) ListAnnouncements(ctx context.Context, fiscalYearID uuid.UUID, limit int) ([]app.Announcement, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+announceCols+`, r.total, r.read
FROM announcement a
LEFT JOIN LATERAL (
  SELECT count(*) AS total, count(*) FILTER (WHERE i.read_at IS NOT NULL) AS read
  FROM inbox_item i WHERE i.announcement_id = a.id
) r ON true
WHERE a.fiscal_year_id = $1 ORDER BY a.created_at DESC, a.id LIMIT $2`, fiscalYearID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Announcement
	for rows.Next() {
		var total, read *int64
		a, err := scanAnnouncement(rows, &total, &read)
		if err != nil {
			return nil, err
		}
		if total != nil && *total > 0 {
			n := int(*read)
			a.ReadCount = &n
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
