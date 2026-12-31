// Package app は、団体に見せる資料（SPEC-25）のユースケース。
// 載せる・直す・差し替える・消すのは、その年度のスタッフと管理者。見るのは、対象の参加の人。確認するのは代表者。
package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/materials/domain"
)

// Actor は操作する人。
type Actor struct {
	PersonID uuid.UUID
	IsAdmin  bool
}

// File は資料のファイルの情報（中身は files の口で読む）。
type File struct {
	ID   uuid.UUID
	Name string
	Kind string
	Size int64
}

// Material は資料。Version は今の版、File はそのファイル。
type Material struct {
	ID           uuid.UUID
	FiscalYearID uuid.UUID
	domain.Content
	Version   int
	File      File
	UpdatedAt time.Time // 今の版を載せた時刻
	// TargetCount は対象の団体（参加）の数、ConfirmedCount は今の版を確認した数
	TargetCount    int
	ConfirmedCount int
}

// Version は資料の版。
type Version struct {
	Number    int
	File      File
	CreatedBy string // 載せた人の名前
	CreatedAt time.Time
}

// Organization は資料の対象の参加と、今の版の確認。
type Organization struct {
	ParticipationID  uuid.UUID
	Name             string
	OrganizationName string
	ConfirmedAt      *time.Time
	ConfirmedBy      string
}

// Detail は資料の版の一覧と、対象の参加。
type Detail struct {
	Material
	Versions      []Version
	Organizations []Organization
}

// Shown は団体から見える資料。
type Shown struct {
	ID          uuid.UUID
	Title       string
	Description string
	Version     int
	File        File
	UpdatedAt   time.Time
	AskConfirm  bool
	ConfirmedAt *time.Time
}

// Recipient は知らせる人。Representative は、その参加の代表者か。
type Recipient struct {
	PersonID        uuid.UUID
	ParticipationID uuid.UUID
	Representative  bool
}

// Store は資料の保存先。
type Store interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	IsStaff(ctx context.Context, personID, fiscalYearID uuid.UUID) (bool, error)
	// OwnCleanFile は、owner が上げて検査を通った、暗号化されていないファイルか
	OwnCleanFile(ctx context.Context, owner, file uuid.UUID) (bool, error)
	// Insert は資料と最初の版を書く
	Insert(ctx context.Context, m Material, by uuid.UUID) error
	// Get は消していない資料を返す。なければ domain.ErrNotFound
	Get(ctx context.Context, id uuid.UUID) (Material, error)
	List(ctx context.Context, fiscalYearID uuid.UUID) ([]Material, error)
	Versions(ctx context.Context, id uuid.UUID) ([]Version, error)
	Organizations(ctx context.Context, id uuid.UUID) ([]Organization, error)
	UpdateContent(ctx context.Context, id uuid.UUID, c domain.Content, at time.Time) error
	// AddVersion は次の版を書き、その番号を返す
	AddVersion(ctx context.Context, id, file, by uuid.UUID, at time.Time) (int, error)
	Delete(ctx context.Context, id uuid.UUID, at time.Time) error
	// ShownTo は参加から見える資料。確認が要るものが先
	ShownTo(ctx context.Context, participationID uuid.UUID) ([]Shown, error)
	// Confirm は今の版を確認した記録を書く（二度目は何もしない）。見えない資料は ErrNotFound、版が違えば ErrStale
	Confirm(ctx context.Context, participationID, id uuid.UUID, version int, by uuid.UUID, at time.Time) error
	IsRepresentative(ctx context.Context, participationID, personID uuid.UUID) (bool, error)
	// Recipients は資料が見える参加の構成員（有効な人だけ。終わった参加を除く）
	Recipients(ctx context.Context, id uuid.UUID) ([]Recipient, error)
}

// Inbox は受信箱への通知の口（組み立て側がつなぐ）。
type Inbox interface {
	Notice(ctx context.Context, person uuid.UUID, title, body, link string) error
}

// Service は資料のユースケース。
type Service struct {
	Store Store
	Inbox Inbox
	Now   func() time.Time
}

// CreateInput は新しい資料。Notify なら、対象の団体の全員に知らせる。
type CreateInput struct {
	FiscalYearID uuid.UUID
	domain.Content
	FileID uuid.UUID
	Notify bool
}

func (s *Service) checkStaff(ctx context.Context, by Actor, fiscalYearID uuid.UUID) error {
	if by.IsAdmin {
		return nil
	}
	ok, err := s.Store.IsStaff(ctx, by.PersonID, fiscalYearID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotAllowed
	}
	return nil
}

// managed は、by が管理できる資料を返す。管理できない人には、ないものと同じ。
func (s *Service) managed(ctx context.Context, by Actor, id uuid.UUID) (Material, error) {
	m, err := s.Store.Get(ctx, id)
	if err != nil {
		return Material{}, err
	}
	if err := s.checkStaff(ctx, by, m.FiscalYearID); err != nil {
		if err == domain.ErrNotAllowed {
			return Material{}, domain.ErrNotFound
		}
		return Material{}, err
	}
	return m, nil
}

func (s *Service) checkFile(ctx context.Context, owner, file uuid.UUID) error {
	ok, err := s.Store.OwnCleanFile(ctx, owner, file)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrInvalidFile
	}
	return nil
}

// List は年度の資料（スタッフと管理者）。
func (s *Service) List(ctx context.Context, by Actor, fiscalYearID uuid.UUID) ([]Material, error) {
	if err := s.checkStaff(ctx, by, fiscalYearID); err != nil {
		return nil, err
	}
	return s.Store.List(ctx, fiscalYearID)
}

// Detail は資料の版と、団体ごとの確認（スタッフと管理者）。
func (s *Service) Detail(ctx context.Context, by Actor, id uuid.UUID) (Detail, error) {
	m, err := s.managed(ctx, by, id)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Material: m}
	if d.Versions, err = s.Store.Versions(ctx, id); err != nil {
		return Detail{}, err
	}
	d.Organizations, err = s.Store.Organizations(ctx, id)
	return d, err
}

// Create は資料を載せる。
func (s *Service) Create(ctx context.Context, by Actor, in CreateInput) (uuid.UUID, error) {
	c, err := in.Clean()
	if err != nil {
		return uuid.Nil, err
	}
	if err := s.checkStaff(ctx, by, in.FiscalYearID); err != nil {
		return uuid.Nil, err
	}
	if err := s.checkFile(ctx, by.PersonID, in.FileID); err != nil {
		return uuid.Nil, err
	}
	m := Material{ID: uuid.New(), FiscalYearID: in.FiscalYearID, Content: c, Version: 1, File: File{ID: in.FileID}, UpdatedAt: s.Now()}
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.Insert(ctx, m, by.PersonID); err != nil {
			return err
		}
		if !in.Notify {
			return nil
		}
		return s.notify(ctx, m.ID, "新しい資料: "+c.Title, c.AskConfirm)
	})
	return m.ID, err
}

// Update は名前・説明・対象・確認の要否を変える。知らせない。
func (s *Service) Update(ctx context.Context, by Actor, id uuid.UUID, c domain.Content) error {
	c, err := c.Clean()
	if err != nil {
		return err
	}
	if _, err := s.managed(ctx, by, id); err != nil {
		return err
	}
	return s.Store.UpdateContent(ctx, id, c, s.Now())
}

// Replace はファイルを差し替える。団体からは新しい版だけが見え、確認は取り直しになる。
func (s *Service) Replace(ctx context.Context, by Actor, id, file uuid.UUID, notify bool) (int, error) {
	m, err := s.managed(ctx, by, id)
	if err != nil {
		return 0, err
	}
	if err := s.checkFile(ctx, by.PersonID, file); err != nil {
		return 0, err
	}
	var version int
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		var err error
		if version, err = s.Store.AddVersion(ctx, id, file, by.PersonID, s.Now()); err != nil || !notify {
			return err
		}
		return s.notify(ctx, id, "資料の差し替え: "+m.Title, m.AskConfirm)
	})
	return version, err
}

// Delete は資料を消す。団体からは見えなくなり、版と確認の記録は残る。
func (s *Service) Delete(ctx context.Context, by Actor, id uuid.UUID) error {
	if _, err := s.managed(ctx, by, id); err != nil {
		return err
	}
	return s.Store.Delete(ctx, id, s.Now())
}

// ShownTo は参加から見える資料と、by が確認できる人（代表者）か。参加を見られるかは、口の認可で確かめる。
func (s *Service) ShownTo(ctx context.Context, by Actor, participationID uuid.UUID) ([]Shown, bool, error) {
	list, err := s.Store.ShownTo(ctx, participationID)
	if err != nil {
		return nil, false, err
	}
	rep, err := s.Store.IsRepresentative(ctx, participationID, by.PersonID)
	return list, rep, err
}

// Confirm は、団体として今の版を確認したと記録する。代表者かは、口の認可で確かめる。
func (s *Service) Confirm(ctx context.Context, by Actor, participationID, id uuid.UUID, version int) error {
	return s.Store.Confirm(ctx, participationID, id, version, by.PersonID, s.Now())
}

// notify は、資料が見える参加の構成員に一人一件ずつ知らせる。確認を求めるときは、代表者にその旨を添える。
func (s *Service) notify(ctx context.Context, id uuid.UUID, title string, askConfirm bool) error {
	list, err := s.Store.Recipients(ctx, id)
	if err != nil {
		return err
	}
	// 複数の参加に入っている人は、代表者として確認する参加を先に見る
	best := map[uuid.UUID]Recipient{}
	var order []uuid.UUID
	for _, r := range list {
		cur, ok := best[r.PersonID]
		if !ok {
			order = append(order, r.PersonID)
		}
		if !ok || (r.Representative && !cur.Representative) {
			best[r.PersonID] = r
		}
	}
	for _, p := range order {
		r, body := best[p], ""
		if askConfirm && r.Representative {
			body = "内容を読んで「確認した」を押してください。"
		}
		if err := s.Inbox.Notice(ctx, p, title, body, "/orgs/"+r.ParticipationID.String()+"/materials"); err != nil {
			return err
		}
	}
	return nil
}
