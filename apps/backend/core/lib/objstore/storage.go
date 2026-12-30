// Package objstore is the object store behind every file - S3 or any S3-compatible service like Garage, or a local directory
// PresignUpload hands browsers PUT URLs, the rest is server-side. S3 takes two endpoints because a presigned URL embeds a
// hostname: in dev the server reaches Garage by its network name while the browser needs localhost
package objstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

type Config struct {
	// DriverS3 (the default when empty) or DriverFilesystem
	Driver string
	// The filesystem driver's root directory - every key is a path beneath it
	Dir string
	// Signs the filesystem driver's upload URLs, which stand in for presigned S3 PUTs
	SigningKey string
	Bucket     string
	Region     string
	// The server-side client (Head / Delete) - empty for real AWS S3, set to the S3-compatible URL in dev or on-prem
	InternalEndpoint string
	// Baked into presigned URLs, so it's what the browser PUTs to - empty means use InternalEndpoint - In compose dev that's http://localhost:9900 while internal is http://garage:3900
	PresignEndpoint string
	// Prefix for public read URLs - a CDN origin, or the Garage web-endpoint vhost - Trailing slash optional, normalized internally
	PublicURLBase string
	// Path-style (host/bucket/key) rather than virtual-hosted (bucket.host/key) - Garage and MinIO want true, real AWS S3 wants false
	UsePathStyle bool
	// Override the SDK's default credential chain when both are set - the server leaves them empty and uses env vars or an IAM role, while media-migrate sets them to reach a second store
	AccessKeyID     string
	SecretAccessKey string
	// Defaults to 10MB when zero - enforced at the application layer AND signed into each
	// presigned PUT as an exact Content-Length, so a client can't understate the size
	MaxUploadBytes int64
}

// S3Store is the Storage on any S3-compatible service - AWS, Garage, MinIO, R2. Safe for concurrent use
type S3Store struct {
	cfg            Config
	internalClient *s3.Client
	presignClient  *s3.PresignClient
}

// Credentials come from the SDK's default chain (env, shared config, IAM role), so a prod deployment with a role attached needs no explicit creds
func newS3(ctx context.Context, cfg Config) (*S3Store, error) {
	if cfg.Bucket == "" {
		return nil, apperr.Unavailable("media: S3_BUCKET_NAME is required")
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	if cfg.MaxUploadBytes <= 0 {
		cfg.MaxUploadBytes = 10 * 1024 * 1024
	}
	if cfg.PresignEndpoint == "" {
		cfg.PresignEndpoint = cfg.InternalEndpoint
	}
	cfg.PublicURLBase = strings.TrimRight(cfg.PublicURLBase, "/")

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(cfg.Region),
	)
	if err != nil {
		return nil, fmt.Errorf("media: load aws config: %w", err)
	}

	// Explicit per-Config credentials beat the default chain - used when one process talks to two stores, as media-migrate does
	if cfg.AccessKeyID != "" && cfg.SecretAccessKey != "" {
		awsCfg.Credentials = credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, "")
	} else if _, derr := awsCfg.Credentials.Retrieve(ctx); derr != nil && os.Getenv("APP_ENV") == "development" {
		// DEV ONLY - accept loose Garage defaults when the chain has no creds, so local dev works on a host with no AWS profile
		// In prod a missing-credentials misconfiguration must surface loudly rather than silently fall back to a well-known dev key
		awsCfg.Credentials = credentials.NewStaticCredentialsProvider("skeletdev", "skeletdev-secret-not-for-prod", "")
	}

	// WhenRequired = the pre-2025 SDK defaults: the newer always-on CRC32 protections misvalidate multipart objects on
	// Garage-style stores (a GetObject body errors at EOF with a checksum mismatch even though the bytes are intact)
	tuneClient := func(endpoint string) func(o *s3.Options) {
		return func(o *s3.Options) {
			if endpoint != "" {
				o.BaseEndpoint = aws.String(endpoint)
			}
			o.UsePathStyle = cfg.UsePathStyle
			o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
			o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
		}
	}
	internalClient := s3.NewFromConfig(awsCfg, tuneClient(cfg.InternalEndpoint))
	presignSource := s3.NewFromConfig(awsCfg, tuneClient(cfg.PresignEndpoint))
	presignClient := s3.NewPresignClient(presignSource)

	return &S3Store{
		cfg:            cfg,
		internalClient: internalClient,
		presignClient:  presignClient,
	}, nil
}

func (s *S3Store) MaxUploadBytes() int64 { return s.cfg.MaxUploadBytes }

func (s *S3Store) Bucket() string { return s.cfg.Bucket }

// Content-Type is locked into the presigned URL - the client MUST send the exact same header on the upload PUT or S3 rejects it A positive sizeBytes is signed in as the exact Content-Length too, so the store rejects any other body size - without it a client could declare 1 byte and PUT gigabytes ttl bounds how long the URL is usable; 15 minutes suits interactive admin uploads
func (s *S3Store) PresignUpload(ctx context.Context, key, contentType string, sizeBytes int64, ttl time.Duration) (string, error) {
	in := &s3.PutObjectInput{
		Bucket:      aws.String(s.cfg.Bucket),
		Key:         aws.String(key),
		ContentType: aws.String(contentType),
	}
	if sizeBytes > 0 {
		in.ContentLength = aws.Int64(sizeBytes)
	}
	req, err := s.presignClient.PresignPutObject(ctx, in, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", storeErr(ctx, "presign upload", err)
	}
	return req.URL, nil
}

// Returns (0, "", false, nil) for a missing object rather than an error - ConfirmMediaUpload uses it to verify the client finished uploading
func (s *S3Store) Head(ctx context.Context, key string) (int64, string, bool, error) {
	out, err := s.internalClient.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return 0, "", false, nil
		}
		return 0, "", false, storeErr(ctx, "head", err)
	}
	var size int64
	if out.ContentLength != nil {
		size = *out.ContentLength
	}
	var ct string
	if out.ContentType != nil {
		ct = *out.ContentType
	}
	return size, ct, true, nil
}

// Idempotent - a missing object returns nil
func (s *S3Store) Delete(ctx context.Context, key string) error {
	_, err := s.internalClient.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil && !isNotFound(err) {
		return storeErr(ctx, "delete", err)
	}
	return nil
}

// Server-side rather than presigned - used for server-owned blobs like Lens replay chunks and DOM snapshots, with contentType defaulting to application/octet-stream
func (s *S3Store) PutBytes(ctx context.Context, key string, data []byte, contentType string) error {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	_, err := s.internalClient.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.cfg.Bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentType),
	})
	if err != nil {
		return storeErr(ctx, "put bytes", err)
	}
	return nil
}

// Streams an object of unknown length, multipart under the hood - the writer never has to know the size or buffer it
func (s *S3Store) UploadStream(ctx context.Context, key, contentType string, body io.Reader) error {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	// manager is deprecated in favour of feature/s3/transfermanager, but that's still v0.x with no stability guarantee - migrate once it reaches v1
	uploader := manager.NewUploader(s.internalClient, func(u *manager.Uploader) { //nolint:staticcheck // the replacement, feature/s3/transfermanager, is still v0.x - see above
		// The default 5MB parts hit the 10k-part cap at ~49GB - a large DB dump exceeds
		// that; 64MB parts raise the ceiling to ~640GB
		u.PartSize = 64 * 1024 * 1024
	})
	// Strip everything but Read - pipe-backed *os.Files advertise Seek but fail with ESPIPE at runtime, and the uploader prefers seeking when the body claims to support it
	_, err := uploader.Upload(ctx, &s3.PutObjectInput{ //nolint:staticcheck // the replacement, feature/s3/transfermanager, is still v0.x - see above
		Bucket:      aws.String(s.cfg.Bucket),
		Key:         aws.String(key),
		Body:        struct{ io.Reader }{body},
		ContentType: aws.String(contentType),
	})
	if err != nil {
		return storeErr(ctx, "upload stream", err)
	}
	return nil
}

// The caller owns the ReadCloser, so a large object streams through rather than being buffered in memory
func (s *S3Store) GetStream(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := s.internalClient.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return nil, fmt.Errorf("%w: %s", ErrObjectNotFound, key)
		}
		return nil, storeErr(ctx, "get stream", err)
	}
	return out.Body, nil
}

// A missing object is an error - the caller treats it as data loss, not an empty blob It's ErrObjectNotFound specifically, so callers can tell "this key is gone" from "the store is down" - the transform handler answers 404 for the first and 502 for the second, and a CDN must not cache an outage as a 404
func (s *S3Store) GetBytes(ctx context.Context, key string) ([]byte, error) {
	out, err := s.internalClient.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return nil, fmt.Errorf("%w: %s", ErrObjectNotFound, key)
		}
		return nil, storeErr(ctx, "get bytes", err)
	}
	defer out.Body.Close()
	b, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, bodyErr(ctx, err)
	}
	return b, nil
}

// GetBytes plus the stored content type in one round trip - a cache read that went HEAD then GET paid two
func (s *S3Store) GetBytesTyped(ctx context.Context, key string) ([]byte, string, error) {
	out, err := s.internalClient.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return nil, "", fmt.Errorf("%w: %s", ErrObjectNotFound, key)
		}
		return nil, "", storeErr(ctx, "get bytes", err)
	}
	defer out.Body.Close()
	b, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, "", bodyErr(ctx, err)
	}
	return b, aws.ToString(out.ContentType), nil
}

func (s *S3Store) PutEmptyObject(ctx context.Context, key string) error {
	_, err := s.internalClient.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.cfg.Bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(nil),
		ContentType: aws.String("application/octet-stream"),
	})
	if err != nil {
		return storeErr(ctx, "put empty object", err)
	}
	return nil
}

func (s *S3Store) Copy(ctx context.Context, fromKey, toKey string) error {
	source := s.cfg.Bucket + "/" + escapeKey(fromKey)
	_, err := s.internalClient.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(s.cfg.Bucket),
		Key:        aws.String(toKey),
		CopySource: aws.String(source),
	})
	if err != nil {
		return storeErr(ctx, "copy object", err)
	}
	return nil
}

func (s *S3Store) ListPrefix(ctx context.Context, prefix string) ([]string, error) {
	objs, err := s.listObjects(ctx, prefix)
	if err != nil {
		return nil, storeErr(ctx, "list prefix", err)
	}
	keys := make([]string, len(objs))
	for i, o := range objs {
		keys[i] = o.Key
	}
	return keys, nil
}

func (s *S3Store) ListObjects(ctx context.Context, prefix string) ([]StorageObject, error) {
	objs, err := s.listObjects(ctx, prefix)
	if err != nil {
		return nil, storeErr(ctx, "list objects", err)
	}
	return objs, nil
}

func (s *S3Store) listObjects(ctx context.Context, prefix string) ([]StorageObject, error) {
	objs := []StorageObject{}
	var token *string
	for {
		out, err := s.internalClient.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(s.cfg.Bucket),
			Prefix:            aws.String(prefix),
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, obj := range out.Contents {
			if obj.Key == nil {
				continue
			}
			objs = append(objs, StorageObject{Key: *obj.Key, Size: aws.ToInt64(obj.Size), ContentType: "application/octet-stream", LastModified: aws.ToTime(obj.LastModified)})
		}
		if out.IsTruncated == nil || !*out.IsTruncated || out.NextContinuationToken == nil {
			break
		}
		token = out.NextContinuationToken
	}
	return objs, nil
}

func (s *S3Store) ListImmediatePrefixes(ctx context.Context, prefix string) ([]string, error) {
	seen := map[string]struct{}{}
	outPrefixes := []string{}
	var token *string
	for {
		out, err := s.internalClient.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(s.cfg.Bucket),
			Prefix:            aws.String(prefix),
			Delimiter:         aws.String("/"),
			ContinuationToken: token,
		})
		if err != nil {
			return nil, storeErr(ctx, "list immediate prefixes", err)
		}
		for _, cp := range out.CommonPrefixes {
			if cp.Prefix == nil {
				continue
			}
			if _, ok := seen[*cp.Prefix]; ok {
				continue
			}
			seen[*cp.Prefix] = struct{}{}
			outPrefixes = append(outPrefixes, *cp.Prefix)
		}
		if out.IsTruncated == nil || !*out.IsTruncated || out.NextContinuationToken == nil {
			break
		}
		token = out.NextContinuationToken
	}
	return outPrefixes, nil
}

type StorageObject struct {
	Key          string
	Size         int64
	ContentType  string
	LastModified time.Time
}

// Immediate subdirectory prefixes and immediate objects in one paginated call (Delimiter=/), avoiding a second round-trip
func (s *S3Store) ListDirectoryContents(ctx context.Context, prefix string) (prefixes []string, objects []StorageObject, err error) {
	seenPfx := map[string]struct{}{}
	var token *string
	for {
		out, err := s.internalClient.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(s.cfg.Bucket),
			Prefix:            aws.String(prefix),
			Delimiter:         aws.String("/"),
			ContinuationToken: token,
		})
		if err != nil {
			return nil, nil, storeErr(ctx, "list directory contents", err)
		}
		for _, cp := range out.CommonPrefixes {
			if cp.Prefix == nil {
				continue
			}
			if _, ok := seenPfx[*cp.Prefix]; ok {
				continue
			}
			seenPfx[*cp.Prefix] = struct{}{}
			prefixes = append(prefixes, *cp.Prefix)
		}
		for _, obj := range out.Contents {
			if obj.Key == nil {
				continue
			}
			so := StorageObject{Key: *obj.Key, ContentType: "application/octet-stream"}
			if obj.Size != nil {
				so.Size = *obj.Size
			}
			if obj.LastModified != nil {
				so.LastModified = *obj.LastModified
			}
			objects = append(objects, so)
		}
		if out.IsTruncated == nil || !*out.IsTruncated || out.NextContinuationToken == nil {
			break
		}
		token = out.NextContinuationToken
	}
	return prefixes, objects, nil
}

// PublicURL always returns something, but its fallback is container-network only - check this before handing a URL to a browser
func (s *S3Store) HasPublicBase() bool { return s.cfg.PublicURLBase != "" }

// Honors PublicURLBase, falling back to a URL built from InternalEndpoint
func (s *S3Store) PublicURL(key string) string {
	base := s.cfg.PublicURLBase
	if base == "" {
		base = s.cfg.InternalEndpoint
		if base != "" {
			// Path-style fallback: {endpoint}/{bucket}/{key}
			base = strings.TrimRight(base, "/") + "/" + s.cfg.Bucket
		}
	}
	if base == "" {
		base = fmt.Sprintf("https://%s.s3.%s.amazonaws.com", s.cfg.Bucket, s.cfg.Region)
	}
	return base + "/" + escapeKey(key)
}

// S3 keys allow most characters, but URL-embedding needs percent-encoding for some
func escapeKey(k string) string {
	// url.PathEscape over-escapes slashes, so go segment by segment
	parts := strings.Split(k, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// ErrObjectNotFound is a key that isn't in the bucket, as opposed to a store that wouldn't answer
var ErrObjectNotFound = errors.New("objstore: object not found")

// storeErr is what a call to the bucket answers when it failed: the store being down, by name (STORAGE_UNAVAILABLE, which a caller may ask again), or the error with the
// words it always had. A request that has ended is never the store's
func storeErr(ctx context.Context, op string, err error) error {
	if err == nil {
		return nil
	}
	if !apperr.Ended(ctx) && storeDown(err) {
		return apperr.Outage(apperr.DepStorage, "media: "+op, err)
	}
	return fmt.Errorf("media: %s: %w", op, err)
}

// bodyErr is the same for an object whose body broke while it was being read: the store answered and then went away
func bodyErr(ctx context.Context, err error) error {
	if _, network := errors.AsType[net.Error](err); !apperr.Ended(ctx) && (network || errors.Is(err, io.ErrUnexpectedEOF) || storeDown(err)) {
		return apperr.Outage(apperr.DepStorage, "media: read body", err)
	}
	return fmt.Errorf("media: read body: %w", err)
}

// storeDown reads what the SDK hands back once its own retries are spent. Down is: no answer at all (refused, reset, a name that does not resolve, a failed handshake,
// the client's timeout), an answer of 500 or above, or the store telling its callers to slow down. Anything else the store said is the store working - a key that is
// missing, a request it denied, one it could not read - and stays the error it was
func storeDown(err error) bool {
	if _, unanswered := errors.AsType[*smithyhttp.RequestSendError](err); unanswered {
		return true
	}
	if answer, ok := errors.AsType[*smithyhttp.ResponseError](err); ok && answer.Response != nil && answer.HTTPStatusCode() >= 500 {
		return true
	}
	return retry.IsErrorThrottles(retry.DefaultThrottles).IsErrorThrottle(err) == aws.TrueTernary ||
		retry.IsErrorTimeouts(retry.DefaultTimeouts).IsErrorTimeout(err) == aws.TrueTernary
}

// Detects NoSuchKey / 404 across the wrapping variants the SDK returns
func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	if _, ok := errors.AsType[*types.NotFound](err); ok {
		return true
	}
	if _, ok := errors.AsType[*types.NoSuchKey](err); ok {
		return true
	}
	if ae, ok := errors.AsType[smithy.APIError](err); ok {
		switch ae.ErrorCode() {
		case "NotFound", "NoSuchKey", "404":
			return true
		}
	}
	return false
}
