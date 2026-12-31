package pg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// ParticipationInfo は参加の表示に要る項目（団体名つき）を返す。
func (s *Store) ParticipationInfo(ctx context.Context, participationID uuid.UUID) (app.ParticipationInfo, error) {
	var p app.ParticipationInfo
	err := s.q(ctx).QueryRow(ctx, `SELECT p.id, p.name, p.kind, p.status, o.name, COALESCE(p.location, ''), COALESCE(p.customer_code, '')
FROM participation p JOIN organization o ON o.id = p.organization_id WHERE p.id = $1`, participationID).
		Scan(&p.ID, &p.Name, &p.Kind, &p.Status, &p.OrganizationName, &p.Location, &p.CustomerCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ParticipationInfo{}, domain.ErrNotFound
	}
	return p, err
}

// PersonNames は人の表示名を返す（いない人は入らない）。
func (s *Store) PersonNames(ctx context.Context, personIDs []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(personIDs) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(personIDs))
	for _, id := range personIDs {
		ids = append(ids, id.String())
	}
	rows, err := s.q(ctx).Query(ctx, `SELECT id, display_name FROM person WHERE id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

// ReviewRecords は提出の判断の履歴を、新しい順に返す。
func (s *Store) ReviewRecords(ctx context.Context, submissionID uuid.UUID) ([]app.ReviewRecord, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT rv.number, r.stage_ord, r.reviewer_id, p.display_name, r.decision, r.reason, r.reviewer_data::text, r.at, r.reason_segments::text
FROM review r
JOIN revision rv ON rv.id = r.revision_id
JOIN person p ON p.id = r.reviewer_id
WHERE rv.submission_id = $1
ORDER BY r.at DESC, r.id DESC`, submissionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ReviewRecord{}
	for rows.Next() {
		var rec app.ReviewRecord
		var data string
		var reasonSegs *string
		if err := rows.Scan(&rec.RevisionNumber, &rec.StagePosition, &rec.ReviewerID, &rec.ReviewerName, &rec.Decision, &rec.Reason, &data, &rec.At, &reasonSegs); err != nil {
			return nil, err
		}
		rec.ReviewerData = json.RawMessage(data)
		if rec.ReasonSegments, err = decodeSegments(reasonSegs); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// QueueRows は年度の、審査が要る提出の行を返す（人の担当・承認は SQL で判る）。
func (s *Store) QueueRows(ctx context.Context, fiscalYearID, personID uuid.UUID) ([]app.QueueRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT s.id, s.requirement_id, r.name, s.participation_id, p.name, p.kind, o.name,
  s.status, s.late, s.submitted_at, s.stage_started_at, GREATEST(s.current_stage, 1),
  (SELECT count(*) FROM review_stage x WHERE x.requirement_id = s.requirement_id),
  COALESCE(st.role, ''), COALESCE(rr.name, ''), COALESCE(st.deadline_business_days, 0),
  CASE WHEN st.role IS NULL THEN false
       WHEN st.role = 'supervising_teacher' THEN EXISTS (SELECT 1 FROM participation_advisor pa WHERE pa.participation_id = s.participation_id AND pa.person_id = $2)
       ELSE EXISTS (SELECT 1 FROM role_assignment ra WHERE ra.fiscal_year_id = r.fiscal_year_id AND ra.role = st.role AND ra.person_id = $2) END,
  EXISTS (SELECT 1 FROM revision lr JOIN review v ON v.revision_id = lr.id
          WHERE lr.submission_id = s.id AND lr.number = (SELECT max(number) FROM revision WHERE submission_id = s.id)
            AND v.stage_ord = GREATEST(s.current_stage, 1) AND v.reviewer_id = $2 AND v.decision = 'approve')
FROM submission s
JOIN requirement r ON r.id = s.requirement_id
JOIN participation p ON p.id = s.participation_id
JOIN organization o ON o.id = p.organization_id
LEFT JOIN review_stage st ON st.requirement_id = s.requirement_id AND st.position = GREATEST(s.current_stage, 1)
LEFT JOIN reviewer_role rr ON rr.key = st.role
WHERE r.fiscal_year_id = $1 AND s.status IN ('submitted', 'reviewing')`, fiscalYearID, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.QueueRow
	for rows.Next() {
		var q app.QueueRow
		if err := rows.Scan(&q.ID, &q.RequirementID, &q.RequirementName, &q.ParticipationID, &q.ParticipationName,
			&q.ParticipationKind, &q.OrganizationName, &q.Status, &q.Late, &q.SubmittedAt, &q.StageStartedAt, &q.CurrentStage,
			&q.StageCount, &q.StageRole, &q.StageRoleName, &q.DeadlineDays, &q.Assignee, &q.ApprovedByMe); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// LastTwoData は渡した提出の、最後の二つの改訂の中身を一回の問い合わせで返す（改訂が二つ揃った提出だけ）。
func (s *Store) LastTwoData(ctx context.Context, submissionIDs []uuid.UUID) (map[uuid.UUID]app.RevisionPair, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT submission_id, rn, data::text FROM (
  SELECT submission_id, data, row_number() OVER (PARTITION BY submission_id ORDER BY number DESC) AS rn
  FROM revision WHERE submission_id = ANY($1)
) t WHERE rn <= 2`, submissionIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type pair struct{ last, prev string }
	tmp := map[uuid.UUID]*pair{}
	for rows.Next() {
		var id uuid.UUID
		var rn int
		var data string
		if err := rows.Scan(&id, &rn, &data); err != nil {
			return nil, err
		}
		p := tmp[id]
		if p == nil {
			p = &pair{}
			tmp[id] = p
		}
		if rn == 1 {
			p.last = data
		} else {
			p.prev = data
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]app.RevisionPair, len(tmp))
	for id, p := range tmp {
		if p.last == "" || p.prev == "" {
			continue
		}
		out[id] = app.RevisionPair{Prev: json.RawMessage(p.prev), Last: json.RawMessage(p.last)}
	}
	return out, nil
}

// CurrentFiscalYear は今の年度の ID を返す。
func (s *Store) CurrentFiscalYear(ctx context.Context) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT id FROM fiscal_year WHERE is_current LIMIT 1`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

// ReviewerInYear は人が年度の審査者か（役割表の担当、または参加の担当教員）。
func (s *Store) ReviewerInYear(ctx context.Context, fiscalYearID, personID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM role_assignment WHERE fiscal_year_id = $1 AND person_id = $2)
  OR EXISTS (SELECT 1 FROM participation_advisor pa JOIN participation p ON p.id = pa.participation_id
             WHERE p.fiscal_year_id = $1 AND pa.person_id = $2)`, fiscalYearID, personID).Scan(&ok)
	return ok, err
}

// TaskExists は審査の「やること」が、この改訂・段・人で作られているかを返す。
func (s *Store) TaskExists(ctx context.Context, revisionID uuid.UUID, position int, personID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM review_task WHERE revision_id = $1 AND stage_position = $2 AND person_id = $3)`,
		revisionID, position, personID).Scan(&ok)
	return ok, err
}

// AddTask は審査の「やること」の対応表に一件足す。
func (s *Store) AddTask(ctx context.Context, t app.ReviewTask) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO review_task (revision_id, stage_position, person_id, submission_id, item_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6)`, t.RevisionID, t.Position, t.PersonID, t.SubmissionID, t.ItemID, t.At)
	return err
}

// OpenTaskItems は絞り込みに合う、未完了の「やること」の受信箱の項目の ID を返す。
func (s *Store) OpenTaskItems(ctx context.Context, f app.TaskFilter) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT t.item_id FROM review_task t JOIN inbox_item i ON i.id = t.item_id
WHERE i.done_at IS NULL
  AND ($1::uuid IS NULL OR t.submission_id = $1)
  AND ($2::uuid IS NULL OR t.revision_id = $2)
  AND ($3::int IS NULL OR t.stage_position = $3)
  AND ($4::uuid IS NULL OR t.person_id = $4)`, f.SubmissionID, f.RevisionID, f.Position, f.PersonID)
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

// DecidedSubmissions は人が判断した提出の ID を、年度の中で返す（判断の履歴の review から引く）。
func (s *Store) DecidedSubmissions(ctx context.Context, fiscalYearID, personID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT DISTINCT rv.submission_id
FROM review v
JOIN revision rv ON rv.id = v.revision_id
JOIN submission s ON s.id = rv.submission_id
JOIN requirement r ON r.id = s.requirement_id
WHERE r.fiscal_year_id = $1 AND v.reviewer_id = $2`, fiscalYearID, personID)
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
