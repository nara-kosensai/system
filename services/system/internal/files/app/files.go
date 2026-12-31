// Package app は添付ファイルのユースケース（SPEC-11 11-FR-50〜56）。
package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/pdf"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/files/domain"
)

// 見本（11-FR-52）の状態。none は見本の行がないこと（docx・xlsx でないもの、要配慮の添付、検査で止まったもの）。
const (
	PreviewQueued  = "queued"
	PreviewDone    = "done"
	PreviewFailed  = "failed"
	PreviewSkipped = "skipped"
	PreviewNone    = "none"
)

// 配信の部品（11-FR-54）。原本・見本の PDF・サムネイル。
const (
	PartFile    = "file"
	PartPreview = "preview"
	PartThumb   = "thumb"
)

// File は添付ファイルの情報（中身は持たない）。
type File struct {
	ID           uuid.UUID
	OwnerID      uuid.UUID
	Name         string
	Kind         string
	Size         int64
	SHA256       string
	Status       string
	RejectReason string
	// Encrypted は要配慮の添付（中身を封じてある。11-FR-55）
	Encrypted bool
	// PreviewStatus は PDF の見本の状態（queued・done・failed・skipped・none）
	PreviewStatus string
	// Backend と Key は中身の場所（保存先の名前と鍵。11-FR-50）。ThumbKey は R2 のサムネイル（なければ空）
	Backend  string
	Key      string
	ThumbKey string
	// DeletedAt は削除の印（孤立の掃除など）。R2 の中身は、印から30日で消す（19-NFR-21）
	DeletedAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// HasThumbnail はサムネイルがあるかを返す。
func (f File) HasThumbnail() bool { return f.ThumbKey != "" }

// PreviewJob は見本を作る一件（待ちの行。中身の場所は file_object から）。
type PreviewJob struct {
	FileID  uuid.UUID
	Name    string
	Kind    string
	Backend string
	Key     string
}

// PreviewResult は見本を作った結果。Status は done・failed・skipped のどれか。
type PreviewResult struct {
	Status string
	Data   []byte
	Error  string
}

// Store は添付ファイルの情報の保存先。
type Store interface {
	InsertFile(ctx context.Context, f File) error
	FileByID(ctx context.Context, id uuid.UUID) (File, error) // なければ domain.ErrNotFound
	SetFileStatus(ctx context.Context, id uuid.UUID, status, reason string, at time.Time) error
	// UpdateFileInfo は、処理の後の種類・大きさ・確認値・サムネイルの鍵を書き直す
	UpdateFileInfo(ctx context.Context, f File) error
	// DeleteOrphans は、作られてから olderThan より前で、どこからも参照されていない情報を片づける（11-FR-56）。
	// DB の行は消す。R2 の行は削除の印（deleted_at = at）を付けるだけで、中身は PurgeDeleted が30日後に消す（19-NFR-21）。
	DeleteOrphans(ctx context.Context, olderThan, at time.Time) (int64, error)
	// ListPurgeable は削除の印が before より前の R2 の行を、最大 limit 件返す
	ListPurgeable(ctx context.Context, before time.Time, limit int) ([]File, error)
	// DeleteRow は情報の行を消す（中身はこの前に消しておく）
	DeleteRow(ctx context.Context, id uuid.UUID) error
	// ListBackend は保存先が backend で削除の印のない行を、id の順に after より後から最大 limit 件返す（移行に使う）
	ListBackend(ctx context.Context, backend string, after uuid.UUID, limit int) ([]File, error)
	// SwitchBackend は中身の場所を書き換える（移行の最後に一度だけ）
	SwitchBackend(ctx context.Context, id uuid.UUID, backend, key string, at time.Time) error
	// InsertPreview は見本の待ちの行を作る（状態は queued）
	InsertPreview(ctx context.Context, id uuid.UUID, at time.Time) error
	// PreviewByID は見本の状態と中身を返す。行がなければ状態は none（中身は nil）
	PreviewByID(ctx context.Context, id uuid.UUID) (status string, data []byte, err error)
	// WorkPreview は待ちの一件を取り、convert で見本を作って結果を保存する。待ちがなければ false。
	// 同時に複数の作業が同じ行を取らないよう、行を押さえてから作る。
	WorkPreview(ctx context.Context, convert func(context.Context, PreviewJob) PreviewResult) (bool, error)
}

// Attachments は、人が添付先（提出）を読めるかを返す（11-FR-53）。添付先の判断は提出の側に任せる。
type Attachments interface {
	// CanRead は、人（isAdmin は管理者か）がファイルを添付している先を読めるかを返す
	CanRead(ctx context.Context, viewer uuid.UUID, isAdmin bool, fileID uuid.UUID) (bool, error)
}

// Office は Office の文書を PDF にする口（platform/pdf の Client が満たす。11-FR-52）。
// GOTENBERG_URL が空のときは pdf.ErrUnavailable を返す。
type Office interface {
	OfficeToPDF(ctx context.Context, filename string, data []byte) ([]byte, error)
}

// Scanner は検査の口（11-FR-52）。ウイルス検査は置かない（2026-12-22 の決定）。種類の判定・マクロの拒否・別オリジンの配信で守る。
type Scanner interface {
	// Scan は中身を検査する。問題があれば ok=false と理由を返す。
	Scan(ctx context.Context, data []byte) (ok bool, reason string)
}

// PassScanner は何も見つけない検査（ウイルス検査は置かない方針のため、通すだけ）。
type PassScanner struct{}

// Scan は常に通す。
func (PassScanner) Scan(context.Context, []byte) (bool, string) { return true, "" }

// Service は添付ファイルのユースケース。
type Service struct {
	Store Store
	// Blobs は DB の保存先（backend db）。R2 を設定していないときの既定。R2 の行は読まない
	Blobs Storage
	// Objects は R2 の保存先（backend r2）。nil なら R2 は使わず、新しい添付は DB に置く
	Objects Storage
	// Presigner は R2 の署名付き PUT（Objects と同じ R2 の adapter）。nil なら送信は POST /files（直接）だけ（11-FR-50）
	Presigner Presigner
	// Attachments は添付先の閲覧権限の口。nil なら本人と管理者（検査を通ったもの）だけ見られる
	Attachments Attachments
	// Sealer は封じてある添付（encrypted。11-FR-55）を開く鍵。新しく封じることはしない。nil なら封じた添付は開けない
	Sealer crypto.Envelope
	// Office は docx・xlsx の見本（PDF）を作る口。nil なら見本は作らず skipped になる（11-FR-52）
	Office  Office
	Scanner Scanner
	// Delivery は配信の URL を出す（FILES_PUBLIC_ORIGIN があるとき）。nil なら KOS の口から中身を返す（11-FR-54）
	Delivery *Delivery
	Now      func() time.Time
}

// storage は保存先の名前から adapter を選ぶ。R2 が設定されていなければ ErrStorageUnavailable。
func (s *Service) storage(backend string) (Storage, error) {
	switch backend {
	case BackendDB:
		if s.Blobs != nil {
			return s.Blobs, nil
		}
	case BackendR2:
		if s.Objects != nil {
			return s.Objects, nil
		}
		return nil, domain.ErrStorageUnavailable
	}
	return nil, fmt.Errorf("files: unknown storage backend %q", backend)
}

// defaultBackend は新しい添付を置く先。R2 が設定されていれば R2、なければ DB（開発・テスト、R2 を設定するまで）。
func (s *Service) defaultBackend() string {
	if s.Objects != nil {
		return BackendR2
	}
	return BackendDB
}

// CanPresign は署名付き PUT を使えるかを返す（R2 が設定されているとき）。
func (s *Service) CanPresign() bool { return s.Presigner != nil && s.Objects != nil }

// Upload は添付ファイルを受け付ける（直接の送信。11-FR-50 の既存の経路）。種類を中身で確かめ、画像の付属情報を落とし、保存し、検査する。
// 検査を通るまで（clean になるまで）、本人以外には見せない（11-FR-53）。
func (s *Service) Upload(ctx context.Context, owner uuid.UUID, name string, data []byte) (File, error) {
	kind, err := domain.Detect(name, data)
	if err != nil {
		return File{}, err
	}
	// 付属情報は保存より前に落とす（11-FR-52）。sha256 と大きさは落としたあとの中身
	data, err = domain.StripMetadata(kind, data)
	if err != nil {
		return File{}, err
	}
	backend := s.defaultBackend()
	st, err := s.storage(backend)
	if err != nil {
		return File{}, err
	}
	id := uuid.New()
	now := s.Now()
	f := File{ID: id, OwnerID: owner, Name: name, Kind: kind, Size: int64(len(data)), SHA256: sha256Hex(data),
		Status: domain.StatusPending, Backend: backend, Key: keyFor(backend, id), CreatedAt: now, UpdatedAt: now}
	// 情報の行を先に作る（中身は行を参照するため）
	if err := s.Store.InsertFile(ctx, f); err != nil {
		return File{}, err
	}
	if err := st.PutBlob(ctx, f.Key, data); err != nil {
		return File{}, err
	}
	if err := s.Store.SetFileStatus(ctx, f.ID, domain.StatusScanning, "", s.Now()); err != nil {
		return File{}, err
	}
	return s.finish(ctx, f, data)
}

// PresignResult は署名付き PUT の発行の結果。File は予約した行（状態は pending）。
type PresignResult struct {
	File File
	Put  PresignedPut
}

// Presign は署名付き PUT を発行する（11-FR-50）。名前と大きさを先に確かめ、行を pending で予約する。
// 中身はまだ R2 になく、Complete で中身を検める（種類・マクロ・付属情報・検査）。要配慮は使わない（呼ぶ側が直接の経路へ回す）。
func (s *Service) Presign(ctx context.Context, owner uuid.UUID, name string, size int64, contentType string) (PresignResult, error) {
	if !s.CanPresign() {
		return PresignResult{}, domain.ErrStorageUnavailable
	}
	if size <= 0 || size > domain.MaxSize {
		return PresignResult{}, domain.ErrTooLarge
	}
	if err := domain.CheckName(name); err != nil {
		return PresignResult{}, err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	id := uuid.New()
	now := s.Now()
	f := File{ID: id, OwnerID: owner, Name: name, Size: size, Status: domain.StatusPending, Backend: BackendR2, Key: keyFor(BackendR2, id),
		CreatedAt: now, UpdatedAt: now}
	if err := s.Store.InsertFile(ctx, f); err != nil {
		return PresignResult{}, err
	}
	put, err := s.Presigner.PresignPut(ctx, f.Key, contentType, size, PresignTTL)
	if err != nil {
		return PresignResult{}, err
	}
	return PresignResult{File: f, Put: put}, nil
}

// Complete は署名付き PUT で送られた中身を検める（11-FR-50・52・53）。本人の pending の行だけ。
// 中身が R2 にない（送信が終わっていない）なら ErrUploadIncomplete、大きさが違えば ErrSizeMismatch。
// 種類の判定・マクロの拒否・付属情報の除去・検査を行い、画像はサムネイルを作る。完了済みなら今の情報を返す。
func (s *Service) Complete(ctx context.Context, owner, id uuid.UUID) (File, error) {
	f, err := s.Store.FileByID(ctx, id)
	if err != nil {
		return File{}, err
	}
	if f.OwnerID != owner || f.DeletedAt != nil {
		return File{}, domain.ErrNotFound
	}
	if f.Status != domain.StatusPending {
		return f, nil
	}
	if f.Backend != BackendR2 || s.Presigner == nil || s.Objects == nil {
		return File{}, domain.ErrStorageUnavailable
	}
	got, err := s.Presigner.Size(ctx, f.Key)
	if errors.Is(err, domain.ErrNotFound) {
		return File{}, domain.ErrUploadIncomplete
	}
	if err != nil {
		return File{}, err
	}
	if got != f.Size {
		if err := s.Store.SetFileStatus(ctx, f.ID, domain.StatusRejected, "size", s.Now()); err != nil {
			return File{}, err
		}
		return File{}, domain.ErrSizeMismatch
	}
	data, err := s.Objects.GetBlob(ctx, f.Key)
	if err != nil {
		return File{}, err
	}
	if err := s.Store.SetFileStatus(ctx, f.ID, domain.StatusScanning, "", s.Now()); err != nil {
		return File{}, err
	}
	kind, err := domain.Detect(f.Name, data)
	if err != nil {
		return File{}, s.reject(ctx, f, err)
	}
	stripped, err := domain.StripMetadata(kind, data)
	if err != nil {
		return File{}, s.reject(ctx, f, err)
	}
	if !bytes.Equal(stripped, data) {
		// 付属情報を落としたものを、同じ鍵に置き直す（元の中身は残さない）
		if err := s.Objects.PutBlob(ctx, f.Key, stripped); err != nil {
			return File{}, err
		}
	}
	f.Kind, f.Size, f.SHA256, f.UpdatedAt = kind, int64(len(stripped)), sha256Hex(stripped), s.Now()
	if err := s.Store.UpdateFileInfo(ctx, f); err != nil {
		return File{}, err
	}
	return s.finish(ctx, f, stripped)
}

// reject は種類の判定などで止めた行を rejected にし、理由の応答（problem）を返す。
func (s *Service) reject(ctx context.Context, f File, cause error) error {
	if err := s.Store.SetFileStatus(ctx, f.ID, domain.StatusRejected, cause.Error(), s.Now()); err != nil {
		return err
	}
	return cause
}

// finish は中身を検査して状態を決め、見本とサムネイルを待たせる（Upload と Complete の共通の後半）。
// 状態は scanning の後に呼ぶ。見本は検査を通った docx・xlsx のうち暗号化していないもの（11-FR-52）。
func (s *Service) finish(ctx context.Context, f File, data []byte) (File, error) {
	ok, reason := s.Scanner.Scan(ctx, data)
	status := domain.StatusClean
	if !ok {
		status = domain.StatusRejected
	}
	if err := s.Store.SetFileStatus(ctx, f.ID, status, reason, s.Now()); err != nil {
		return File{}, err
	}
	if status == domain.StatusClean && !f.Encrypted {
		if f.Kind == "docx" || f.Kind == "xlsx" {
			if err := s.Store.InsertPreview(ctx, f.ID, s.Now()); err != nil {
				return File{}, err
			}
		}
		if err := s.makeThumbnail(ctx, f, data); err != nil {
			return File{}, err
		}
	}
	return s.Store.FileByID(ctx, f.ID)
}

// makeThumbnail は画像のサムネイルを R2 に置く。作れない種類（PDF・WebP・HEIC）や壊れた画像は、サムネイルなしで続ける。
// 置けない（R2 の一時の失敗）も、添付は使えるままにする。DB の行の更新の失敗だけを返す。
func (s *Service) makeThumbnail(ctx context.Context, f File, data []byte) error {
	if f.Backend != BackendR2 {
		return nil
	}
	thumb, err := domain.Thumbnail(f.Kind, data)
	if err != nil {
		return nil
	}
	key := thumbKeyOf(f.Key)
	if err := s.Objects.PutBlob(ctx, key, thumb); err != nil {
		return nil
	}
	f.ThumbKey, f.UpdatedAt = key, s.Now()
	return s.Store.UpdateFileInfo(ctx, f)
}

// open は封じた中身を開く。鍵がなければ ErrEncryptionUnavailable。
func (s *Service) open(ctx context.Context, sealed []byte) ([]byte, error) {
	if s.Sealer == nil {
		return nil, domain.ErrEncryptionUnavailable
	}
	data, err := s.Sealer.Open(ctx, crypto.PurposeFiles, sealed)
	if errors.Is(err, crypto.ErrNoKey) {
		return nil, domain.ErrEncryptionUnavailable
	}
	return data, err
}

// read は行の保存先から中身を読み、要配慮なら開く。
func (s *Service) read(ctx context.Context, f File) ([]byte, error) {
	st, err := s.storage(f.Backend)
	if err != nil {
		return nil, err
	}
	data, err := st.GetBlob(ctx, f.Key)
	if err != nil {
		return nil, err
	}
	if f.Encrypted {
		return s.open(ctx, data)
	}
	return data, nil
}

// Get はファイルの情報を返す。本人は常に見られる。ほかの人は、検査を通ったファイルで、
// 管理者か、添付先を読める人だけ（11-FR-53）。見られなければ domain.ErrNotFound。削除の印のあるものは見せない。
func (s *Service) Get(ctx context.Context, viewer uuid.UUID, isAdmin bool, id uuid.UUID) (File, error) {
	f, err := s.Store.FileByID(ctx, id)
	if err != nil {
		return File{}, err
	}
	if f.DeletedAt != nil {
		return File{}, domain.ErrNotFound
	}
	if f.OwnerID == viewer {
		return f, nil
	}
	if f.Status != domain.StatusClean {
		return File{}, domain.ErrNotFound
	}
	if isAdmin {
		return f, nil
	}
	if s.Attachments == nil {
		return File{}, domain.ErrNotFound
	}
	ok, err := s.Attachments.CanRead(ctx, viewer, false, id)
	if err != nil {
		return File{}, err
	}
	if !ok {
		return File{}, domain.ErrNotFound
	}
	return f, nil
}

// CleanupOrphans は、作られてから24時間たち、どの提出からも参照されていないファイルを片づける（11-FR-56）。
// DB の行は消し、R2 の行は削除の印を付ける（中身は30日後に消す。19-NFR-21）。
func (s *Service) CleanupOrphans(ctx context.Context) error {
	now := s.Now()
	_, err := s.Store.DeleteOrphans(ctx, now.Add(-24*time.Hour), now)
	return err
}

// Download は検査を通ったファイルの中身を返す。検査を通っていなければ配らない（11-FR-53）。
func (s *Service) Download(ctx context.Context, viewer uuid.UUID, isAdmin bool, id uuid.UUID) ([]byte, File, error) {
	f, err := s.Get(ctx, viewer, isAdmin, id)
	if err != nil {
		return nil, File{}, err
	}
	if f.Status != domain.StatusClean {
		return nil, File{}, domain.ErrNotClean
	}
	data, err := s.read(ctx, f)
	if err != nil {
		return nil, File{}, err
	}
	return data, f, nil
}

// Template は様式の雛形のファイル（11-FR-06）の中身を返す。検査を通っていなければ ErrNotClean。
// 呼ぶ側は、雛形として様式の定義に書かれていることと、人がその様式を読めることを先に確かめておくこと。
// 参加は添付先の提出を持たないので、添付先の閲覧の決まりは当てはまらない。そのため行レベルセキュリティを迂回して読む。
func (s *Service) Template(ctx context.Context, id uuid.UUID) ([]byte, File, error) {
	var f File
	var data []byte
	// 迂回するのは、呼ぶ側が雛形の参照と閲覧を確かめたあとだけ（それ以外の読みは RLS のまま）
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		var err error
		if f, err = s.Store.FileByID(ctx, id); err != nil {
			return err
		}
		if f.Status != domain.StatusClean {
			return domain.ErrNotClean
		}
		data, err = s.read(ctx, f)
		return err
	})
	if err != nil {
		return nil, File{}, err
	}
	return data, f, nil
}

// Preview は検査を通った添付の PDF の見本を返す。閲覧の決まりは Download と同じ（11-FR-53）。
// 見本がまだないか、作れなかったときは domain.ErrPreviewNotReady。
func (s *Service) Preview(ctx context.Context, viewer uuid.UUID, isAdmin bool, id uuid.UUID) ([]byte, File, error) {
	f, err := s.Get(ctx, viewer, isAdmin, id)
	if err != nil {
		return nil, File{}, err
	}
	if f.Status != domain.StatusClean {
		return nil, File{}, domain.ErrPreviewNotReady
	}
	status, data, err := s.Store.PreviewByID(ctx, id)
	if err != nil {
		return nil, File{}, err
	}
	if status != PreviewDone {
		return nil, File{}, domain.ErrPreviewNotReady
	}
	return data, f, nil
}

// Thumbnail は画像のサムネイル（JPEG）を返す。閲覧の決まりは Download と同じ。サムネイルがなければ ErrThumbnailNotReady。
func (s *Service) Thumbnail(ctx context.Context, viewer uuid.UUID, isAdmin bool, id uuid.UUID) ([]byte, File, error) {
	f, err := s.Get(ctx, viewer, isAdmin, id)
	if err != nil {
		return nil, File{}, err
	}
	if f.Status != domain.StatusClean || !f.HasThumbnail() {
		return nil, File{}, domain.ErrThumbnailNotReady
	}
	st, err := s.storage(f.Backend)
	if err != nil {
		return nil, File{}, err
	}
	data, err := st.GetBlob(ctx, f.ThumbKey)
	if err != nil {
		return nil, File{}, err
	}
	return data, f, nil
}

// WorkPreview は見本の待ちを一件作る（サーバーの内部のループから呼ぶ）。待ちがなければ false。
// PDF の変換が使えないとき（GOTENBERG_URL が空）は skipped にする。失敗は failed にして、次の待ちへ進む。
func (s *Service) WorkPreview(ctx context.Context) (bool, error) {
	return s.Store.WorkPreview(ctx, func(ctx context.Context, job PreviewJob) PreviewResult {
		if s.Office == nil {
			return PreviewResult{Status: PreviewSkipped}
		}
		st, err := s.storage(job.Backend)
		if err != nil {
			return PreviewResult{Status: PreviewFailed, Error: err.Error()}
		}
		data, err := st.GetBlob(ctx, job.Key)
		if err != nil {
			return PreviewResult{Status: PreviewFailed, Error: err.Error()}
		}
		pdfData, err := s.Office.OfficeToPDF(ctx, job.Name, data)
		switch {
		case errors.Is(err, pdf.ErrUnavailable):
			return PreviewResult{Status: PreviewSkipped}
		case err != nil:
			return PreviewResult{Status: PreviewFailed, Error: err.Error()}
		}
		return PreviewResult{Status: PreviewDone, Data: pdfData}
	})
}

// sha256Hex は中身の SHA-256 を 16 進で返す。
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ReadForAccounting は、会計の領収書の PDF の中身を返す。呼ぶ側（会計）が、その領収書を見てよいかを先に確かめておくこと。
// 添付の閲覧の決まり（投稿者・提出の閲覧）は当てはまらないので、行レベルセキュリティを迂回して読む。PDF で検査を通ったものだけ。
func (s *Service) ReadForAccounting(ctx context.Context, id uuid.UUID) ([]byte, File, error) {
	var f File
	var data []byte
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		var err error
		if f, err = s.Store.FileByID(ctx, id); err != nil {
			return err
		}
		if f.DeletedAt != nil {
			return domain.ErrNotFound
		}
		if f.Status != domain.StatusClean {
			return domain.ErrNotClean
		}
		if f.Kind != "pdf" {
			return domain.ErrNotFound
		}
		data, err = s.read(ctx, f)
		return err
	})
	if err != nil {
		return nil, File{}, err
	}
	return data, f, nil
}
