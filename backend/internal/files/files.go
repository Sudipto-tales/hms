// Package files keeps uploads in S3-compatible storage: Amazon S3 in Mumbai, and a local stand-in for development.
package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/config"
	"hms/internal/files/filesdb"
)

const (
	linkFor = time.Hour
	// A link is handed out again until it has this long left, so that a page asking often keeps its cached picture.
	linkAgainFor = 30 * time.Minute
)

type Store struct {
	s3     *s3.Client
	links  *s3.PresignClient
	bucket string
	redis  *redis.Client
}

// Open doesn't connect: storage being down must not stop the app.
func Open(cfg config.Config, rdb *redis.Client) (*Store, error) {
	if cfg.S3Bucket == "" || cfg.S3Region == "" || cfg.S3Key == "" || cfg.S3Secret == "" {
		return nil, errors.New("file storage: set S3_BUCKET, S3_REGION, AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY")
	}
	if !cfg.Local() && (cfg.S3Endpoint != "" || cfg.S3PublicEndpoint != "") {
		return nil, errors.New("file storage: S3_ENDPOINT is for local development only")
	}
	client := func(endpoint string) *s3.Client {
		o := s3.Options{Region: cfg.S3Region, Credentials: credentials.NewStaticCredentialsProvider(cfg.S3Key, cfg.S3Secret, "")}
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
			o.UsePathStyle = true
		}
		return s3.New(o)
	}
	public := cfg.S3PublicEndpoint
	if public == "" {
		public = cfg.S3Endpoint
	}
	return &Store{client(cfg.S3Endpoint), s3.NewPresignClient(client(public)), cfg.S3Bucket, rdb}, nil
}

// MakeBucket is for development and tests. The live bucket is made by hand, with its own security settings.
func (s *Store) MakeBucket(ctx context.Context) error {
	_, err := s.s3.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &s.bucket, CreateBucketConfiguration: &types.CreateBucketConfiguration{
		LocationConstraint: types.BucketLocationConstraint(s.s3.Options().Region)}})
	var mine *types.BucketAlreadyOwnedByYou
	var exists *types.BucketAlreadyExists
	if errors.As(err, &mine) || errors.As(err, &exists) {
		return nil
	}
	return err
}

type File struct {
	Key, Type string
	Size      int64
	sum       [32]byte
}

// Put uploads a file into a hospital's own folder. Record it next, or Remove it.
func (s *Store) Put(ctx context.Context, tenant uuid.UUID, folder, mime, ext string, data []byte) (File, error) {
	f := File{Key: fmt.Sprintf("tenant/%s/%s/%s.%s", tenant, folder, uuid.New(), ext), Type: mime, Size: int64(len(data)), sum: sha256.Sum256(data)}
	_, err := s.s3.PutObject(ctx, &s3.PutObjectInput{Bucket: &s.bucket, Key: &f.Key, Body: bytes.NewReader(data), ContentType: &mime,
		// A key is never used twice.
		CacheControl: aws.String("private, max-age=86400, immutable")})
	if err != nil {
		return f, fmt.Errorf("file storage: %w", err)
	}
	return f, nil
}

// Record writes the file down, in the transaction that starts to use it.
func Record(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, f File, by uuid.UUID) error {
	return filesdb.New(tx).Add(ctx, filesdb.AddParams{TenantID: tenant, Key: f.Key, Type: f.Type, Size: f.Size, Sha256: f.sum[:], UploadedBy: by})
}

// Used is the bytes a hospital's files take, exactly.
func Used(ctx context.Context, db filesdb.DBTX, tenant uuid.UUID) (int64, error) {
	n, err := filesdb.New(db).Used(ctx, tenant)
	if err != nil {
		return 0, fmt.Errorf("files used: %w", err)
	}
	return n, nil
}

// Drop takes the record away. Remove the file itself once that is committed.
func Drop(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, key string) error {
	return filesdb.New(tx).Drop(ctx, filesdb.DropParams{TenantID: tenant, Key: key})
}

// Remove deletes the bytes. A failure only leaves an unused file behind.
func (s *Store) Remove(ctx context.Context, key string) {
	if key == "" {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if _, err := s.s3.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &key}); err != nil {
		slog.ErrorContext(ctx, "file not removed", "key", key, "err", err)
	}
	s.redis.Del(ctx, linkKey(key))
}

func linkKey(key string) string { return "files:link:" + key }

// Link is a web address that opens the file for a short time, for anyone holding it. Empty for an empty key.
func (s *Store) Link(ctx context.Context, key string) (string, error) {
	if key == "" {
		return "", nil
	}
	old, err := s.redis.Get(ctx, linkKey(key)).Result()
	if err == nil {
		return old, nil
	}
	if !errors.Is(err, redis.Nil) {
		return "", fmt.Errorf("file link: %w", err)
	}
	r, err := s.links.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key}, s3.WithPresignExpires(linkFor))
	if err != nil {
		return "", fmt.Errorf("file link: %w", err)
	}
	return r.URL, s.redis.Set(ctx, linkKey(key), r.URL, linkFor-linkAgainFor).Err()
}

const probeKey = "syscheck/probe.txt"

// Probe writes, reads back and deletes a small file: storage works end to end.
func (s *Store) Probe(ctx context.Context) error {
	body := []byte("hms probe " + time.Now().UTC().Format(time.RFC3339Nano))
	if _, err := s.s3.PutObject(ctx, &s3.PutObjectInput{Bucket: &s.bucket, Key: aws.String(probeKey), Body: bytes.NewReader(body)}); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	out, err := s.s3.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: aws.String(probeKey)})
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
	got, err := io.ReadAll(out.Body)
	_ = out.Body.Close()
	if err != nil || !bytes.Equal(got, body) {
		return errors.Join(errors.New("read back: different bytes"), err)
	}
	if _, err := s.s3.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: aws.String(probeKey)}); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	return nil
}
