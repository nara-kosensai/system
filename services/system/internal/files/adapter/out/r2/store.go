// Package r2 は添付ファイルの中身の保存先（Cloudflare R2。S3 互換）の adapter（SPEC-11 11-FR-50・54、SPEC-19 19-NFR-21）。
// バケットは公開しない。利用者は署名付き PUT だけで送り、読みは KOS（配信の口）が R2 から読んで流す。
package r2

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"github.com/fumikun/hr/services/system/internal/files/app"
	"github.com/fumikun/hr/services/system/internal/files/domain"
)

// Config は R2 の接続先（R2_ENDPOINT・R2_BUCKET・R2_ACCESS_KEY_ID・R2_SECRET_ACCESS_KEY）。
type Config struct {
	// Endpoint は https://<account>.r2.cloudflarestorage.com
	Endpoint        string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	// HTTPClient は テスト用の差し替え（nil なら既定）
	HTTPClient *http.Client
}

// Store は app.Storage（backend r2）と app.Presigner を満たす。
type Store struct {
	client  *s3.Client
	presign *s3.PresignClient
	bucket  string
}

var (
	_ app.Storage   = (*Store)(nil)
	_ app.Presigner = (*Store)(nil)
)

// New は R2 の adapter を作る。リージョンは auto、パススタイル（R2 の作法）。
// チェックサムは自動で付けない（付けると署名付き URL に余計なヘッダーが要る）。
func New(cfg Config) *Store {
	opts := s3.Options{
		Region:                     "auto",
		Credentials:                credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		BaseEndpoint:               aws.String(cfg.Endpoint),
		UsePathStyle:               true,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if cfg.HTTPClient != nil {
		opts.HTTPClient = cfg.HTTPClient
	}
	c := s3.New(opts)
	return &Store{client: c, presign: s3.NewPresignClient(c), bucket: cfg.Bucket}
}

// Backend は保存先の名前（r2）。
func (s *Store) Backend() string { return app.BackendR2 }

// PutBlob は中身を置く（同じ鍵は上書き）。
func (s *Store) PutBlob(ctx context.Context, key string, data []byte) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		Body:          bytes.NewReader(data),
		ContentLength: aws.Int64(int64(len(data))),
		ContentType:   aws.String("application/octet-stream"),
	})
	if err != nil {
		return fmt.Errorf("r2: put: %w", err)
	}
	return nil
}

// GetBlob は中身を返す。なければ domain.ErrNotFound。
func (s *Store) GetBlob(ctx context.Context, key string) ([]byte, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		if isNotFound(err) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("r2: get: %w", err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(io.LimitReader(out.Body, domain.MaxSize+1))
	if err != nil {
		return nil, fmt.Errorf("r2: read: %w", err)
	}
	if len(data) > domain.MaxSize {
		return nil, domain.ErrTooLarge
	}
	return data, nil
}

// DeleteBlob は中身を消す（なくても nil）。
func (s *Store) DeleteBlob(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil && !isNotFound(err) {
		return fmt.Errorf("r2: delete: %w", err)
	}
	return nil
}

// Size は置かれた中身の大きさを返す。なければ domain.ErrNotFound。
func (s *Store) Size(ctx context.Context, key string) (int64, error) {
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		if isNotFound(err) {
			return 0, domain.ErrNotFound
		}
		return 0, fmt.Errorf("r2: head: %w", err)
	}
	return aws.ToInt64(out.ContentLength), nil
}

// PresignPut は鍵への PUT の署名付き URL を出す（11-FR-50）。Content-Type と Content-Length を署名に含める。
// Headers は利用者が送るべき値（Content-Type）。Content-Length は署名に入っているが、ブラウザが本文の大きさから自分で付けるので返さない。
func (s *Store) PresignPut(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (app.PresignedPut, error) {
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return app.PresignedPut{}, fmt.Errorf("r2: presign: %w", err)
	}
	headers := map[string]string{"Content-Type": contentType}
	return app.PresignedPut{URL: req.URL, Headers: headers, ExpiresAt: time.Now().Add(ttl)}, nil
}

// isNotFound は、鍵がないときの R2（S3）の応答かを返す。
func isNotFound(err error) bool {
	var nsk *s3types.NoSuchKey
	if errors.As(err, &nsk) {
		return true
	}
	var nf *s3types.NotFound
	if errors.As(err, &nf) {
		return true
	}
	var ae smithy.APIError
	if errors.As(err, &ae) {
		switch ae.ErrorCode() {
		case "NoSuchKey", "NotFound":
			return true
		}
	}
	return false
}
