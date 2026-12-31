package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/files/domain"
)

// LinkTTL は配信の URL の有効期間（11-FR-54。5分）。
const LinkTTL = 5 * time.Minute

// Delivery は配信の URL を発行し、検める（11-FR-54）。URL は KOS が署名し、FILES_URL_KEY（HMAC-SHA256）で作る。
// 署名は、ファイル・部品（原本・見本・サムネイル）・人・表示の仕方（inline か attachment）と期限を縛る。
// 配信の口（files.nara-kosensai.com）は Cookie を見ず、この署名だけで中身を出す。
type Delivery struct {
	// Origin は配信の口の origin（FILES_PUBLIC_ORIGIN。末尾のスラッシュなし）
	Origin string
	Key    []byte
	Now    func() time.Time
}

// Grant は署名の中身。
type Grant struct {
	FileID  uuid.UUID
	Part    string
	Person  uuid.UUID
	Inline  bool
	Expires time.Time
}

// NewDelivery は配信の URL を発行する Delivery を作る。
func NewDelivery(origin string, key []byte, now func() time.Time) *Delivery {
	return &Delivery{Origin: strings.TrimRight(origin, "/"), Key: key, Now: now}
}

// Issue は配信の URL を作る（有効期間は LinkTTL）。
func (d *Delivery) Issue(g Grant) (url string, expires time.Time) {
	g.Expires = d.Now().Add(LinkTTL).Truncate(time.Second)
	payload := fmt.Sprintf("v1.%s.%s.%s.%s.%d", g.FileID, g.Part, g.Person, inlineFlag(g.Inline), g.Expires.Unix())
	mac := d.mac([]byte(payload))
	token := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + base64.RawURLEncoding.EncodeToString(mac)
	return d.Origin + "/f/" + token, g.Expires
}

// Open は URL の署名を確かめ、中身の付き Grant を返す。署名が合わなければ ErrLinkInvalid、期限切れなら ErrLinkExpired。
func (d *Delivery) Open(token string) (Grant, error) {
	p, m, ok := strings.Cut(token, ".")
	if !ok {
		return Grant{}, domain.ErrLinkInvalid
	}
	payload, err1 := base64.RawURLEncoding.DecodeString(p)
	mac, err2 := base64.RawURLEncoding.DecodeString(m)
	if err1 != nil || err2 != nil || !hmac.Equal(mac, d.mac(payload)) {
		return Grant{}, domain.ErrLinkInvalid
	}
	parts := strings.Split(string(payload), ".")
	if len(parts) != 6 || parts[0] != "v1" {
		return Grant{}, domain.ErrLinkInvalid
	}
	fileID, err := uuid.Parse(parts[1])
	if err != nil {
		return Grant{}, domain.ErrLinkInvalid
	}
	person, err := uuid.Parse(parts[3])
	if err != nil {
		return Grant{}, domain.ErrLinkInvalid
	}
	exp, err := strconv.ParseInt(parts[5], 10, 64)
	if err != nil {
		return Grant{}, domain.ErrLinkInvalid
	}
	g := Grant{FileID: fileID, Part: parts[2], Person: person, Inline: parts[4] == "i", Expires: time.Unix(exp, 0)}
	if g.Part != PartFile && g.Part != PartPreview && g.Part != PartThumb {
		return Grant{}, domain.ErrLinkInvalid
	}
	if !d.Now().Before(g.Expires) {
		return Grant{}, domain.ErrLinkExpired
	}
	return g, nil
}

func (d *Delivery) mac(payload []byte) []byte {
	h := hmac.New(sha256.New, d.Key)
	h.Write(payload)
	return h.Sum(nil)
}

func inlineFlag(inline bool) string {
	if inline {
		return "i"
	}
	return "a"
}

// Link は配信の URL を発行する（閲覧の決まりは Download と同じ。見本とサムネイルは、ある場合だけ）。
// 配信の口を使わないとき（Delivery が nil）は呼ばない。
func (s *Service) Link(ctx context.Context, viewer uuid.UUID, isAdmin bool, id uuid.UUID, part string, inline bool) (string, time.Time, error) {
	if s.Delivery == nil {
		return "", time.Time{}, domain.ErrStorageUnavailable
	}
	f, err := s.Get(ctx, viewer, isAdmin, id)
	if err != nil {
		return "", time.Time{}, err
	}
	if f.Status != domain.StatusClean {
		return "", time.Time{}, domain.ErrNotClean
	}
	switch part {
	case PartPreview:
		status, _, err := s.Store.PreviewByID(ctx, id)
		if err != nil {
			return "", time.Time{}, err
		}
		if status != PreviewDone {
			return "", time.Time{}, domain.ErrPreviewNotReady
		}
	case PartThumb:
		if !f.HasThumbnail() {
			return "", time.Time{}, domain.ErrThumbnailNotReady
		}
	}
	url, exp := s.Delivery.Issue(Grant{FileID: id, Part: part, Person: viewer, Inline: inline})
	return url, exp, nil
}

// Delivered は配信の口が返す中身。
type Delivered struct {
	Data        []byte
	ContentType string
	Filename    string
	// Inline は画面内に出すか（PDF の見本など。それ以外は attachment）
	Inline bool
}

// Serve は署名を確かめた Grant の中身を返す（配信の口から呼ぶ。Cookie はなく、署名が認可）。
// 行レベルセキュリティは迂回するが、中身は署名で縛られた一件だけ。検査を通っていなければ返さない（11-FR-53）。
func (s *Service) Serve(ctx context.Context, g Grant) (Delivered, error) {
	var out Delivered
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		f, err := s.Store.FileByID(ctx, g.FileID)
		if err != nil {
			return err
		}
		if f.DeletedAt != nil {
			return domain.ErrNotFound
		}
		if f.Status != domain.StatusClean {
			return domain.ErrNotClean
		}
		switch g.Part {
		case PartFile:
			out.Data, err = s.read(ctx, f)
			out.ContentType, out.Filename = MIMEOf(f.Kind), f.Name
			out.Inline = g.Inline && f.Kind == "pdf"
		case PartPreview:
			var status string
			status, out.Data, err = s.Store.PreviewByID(ctx, f.ID)
			if err == nil && status != PreviewDone {
				err = domain.ErrPreviewNotReady
			}
			out.ContentType, out.Filename, out.Inline = "application/pdf", PreviewName(f.Name), g.Inline
		case PartThumb:
			if !f.HasThumbnail() {
				return domain.ErrThumbnailNotReady
			}
			var st Storage
			if st, err = s.storage(f.Backend); err == nil {
				out.Data, err = st.GetBlob(ctx, f.ThumbKey)
			}
			out.ContentType, out.Filename, out.Inline = "image/jpeg", "thumbnail.jpg", true
		}
		return err
	})
	return out, err
}

// PreviewName は元の名前の拡張子を .pdf にした名前（見本の表示の名前）。
func PreviewName(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 {
		name = name[:i]
	}
	return name + ".pdf"
}

// MIMEOf は種類から Content-Type を返す。知らない種類は application/octet-stream。
func MIMEOf(kind string) string {
	switch kind {
	case "pdf":
		return "application/pdf"
	case "png":
		return "image/png"
	case "jpeg":
		return "image/jpeg"
	case "webp":
		return "image/webp"
	case "heic":
		return "image/heic"
	case "docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case "xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return "application/octet-stream"
}
