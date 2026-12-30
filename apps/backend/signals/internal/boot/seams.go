package boot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/skeletg/skelet/apps/backend/core/lib/objstore"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
	"github.com/skeletg/skelet/apps/backend/signals/internal/archivefile"
	"github.com/skeletg/skelet/apps/backend/signals/internal/lens"
)

// The seams the suite packages declare, filled from core's public leaves

// The BACKUP_* destination the retention sweeps archive to before deleting
// A broken one only warns: the sweep fails closed without a sink rather than deleting what it could not archive
func archiveDestination(ctx context.Context) (archivefile.ObjectStore, string) {
	store, prefix := backupBucket(ctx)
	if store == nil {
		return nil, ""
	}
	return store, prefix + "archive/"
}

// The BACKUP_* bucket and prefix the retention archive writes under - nil when it is not configured
func backupBucket(ctx context.Context) (objstore.Storage, string) {
	bucket := strings.TrimSpace(os.Getenv("BACKUP_S3_BUCKET"))
	if bucket == "" {
		return nil, ""
	}
	pathStyle := true
	if v, err := strconv.ParseBool(os.Getenv("BACKUP_S3_PATH_STYLE")); err == nil {
		pathStyle = v
	}
	store, err := objstore.New(ctx, objstore.Config{
		Bucket:           bucket,
		Region:           strings.TrimSpace(os.Getenv("BACKUP_S3_REGION")),
		InternalEndpoint: strings.TrimSpace(os.Getenv("BACKUP_S3_ENDPOINT_URL")),
		UsePathStyle:     pathStyle,
		AccessKeyID:      os.Getenv("BACKUP_S3_ACCESS_KEY_ID"),
		SecretAccessKey:  os.Getenv("BACKUP_S3_SECRET_ACCESS_KEY"),
	})
	if err != nil {
		slog.WarnContext(ctx, "backup destination unavailable", "err", err)
		return nil, ""
	}
	prefix := os.Getenv("BACKUP_S3_PREFIX")
	if prefix == "" {
		prefix = "db/"
	}
	return store, prefix
}

// Where Lens keeps replay chunks and DOM snapshots, most private first: a store of its own (LENS_S3_BUCKET, or
// LENS_STORAGE_DIR on the filesystem driver), else the private store core keeps exports and form uploads in
// (PRIVATE_S3_BUCKET / PRIVATE_STORAGE_DIR), else core's media store. All three are read from the variables core's own
// process reads. A store that is not the media store gets no public URL base and signs nothing - nothing in it is ever
// linked to
type lensStorePlan struct {
	Store objstore.Config
	// The media store, when recordings are written somewhere else: the ones written before that was so are still there
	Before *objstore.Config
	// Set when the Lens store named is the media store itself - refused in production, and only said here otherwise
	Warning string
}

func lensStoreConfig(getenv func(string) string) (lensStorePlan, error) {
	media := objstore.ConfigFromEnv(getenv)
	hasMedia := media.Bucket != "" || media.Dir != ""
	before := func() *objstore.Config {
		if !hasMedia {
			return nil
		}
		return &media
	}
	name := "LENS_S3_BUCKET"
	if media.Driver == objstore.DriverFilesystem {
		name = "LENS_STORAGE_DIR"
	}
	if own := strings.TrimSpace(getenv(name)); own != "" {
		if hasMedia && media.Overlaps(own) {
			// Naming the media store here used to read as a private store and silenced the warning below, with every
			// recording still behind the public address
			problem := name + "=" + own + " is the media store, or inside it: recordings would stay behind its public address"
			if getenv("APP_ENV") == "production" {
				return lensStorePlan{}, errors.New(problem + " - name a store of its own, or unset it to use the private store")
			}
			return lensStorePlan{Store: media.Private(own), Warning: problem + " - production refuses to start like this"}, nil
		}
		return lensStorePlan{Store: media.Private(own), Before: before()}, nil
	}
	private, asked, err := objstore.PrivateConfigFromEnv(getenv)
	if err != nil {
		return lensStorePlan{}, err
	}
	if asked {
		private.PresignEndpoint = ""
		return lensStorePlan{Store: private, Before: before()}, nil
	}
	return lensStorePlan{Store: media}, nil
}

// movedStore is the Lens store once it is not the media store. Recordings are written to where they now belong, and the
// ones written before the move are still read from the media store, and deleted from it when their retention runs out
type movedStore struct{ now, before lensBlobs }

type lensBlobs interface {
	PutBytes(ctx context.Context, key string, data []byte, contentType string) error
	GetBytes(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

func (m movedStore) PutBytes(ctx context.Context, key string, data []byte, contentType string) error {
	return m.now.PutBytes(ctx, key, data, contentType)
}

// Only a miss looks further: a store that is down is an error, not a reason to answer from the other
func (m movedStore) GetBytes(ctx context.Context, key string) ([]byte, error) {
	b, err := m.now.GetBytes(ctx, key)
	if errors.Is(err, objstore.ErrObjectNotFound) {
		return m.before.GetBytes(ctx, key)
	}
	return b, err
}

// A key is in one of the two and the caller cannot know which, so both are asked; deleting what is not there is no error
func (m movedStore) Delete(ctx context.Context, key string) error {
	return errors.Join(m.now.Delete(ctx, key), m.before.Delete(ctx, key))
}

func wireLensBlobStore(ctx context.Context, lensSvc *lens.Service, channels *analytics.ChannelRoster) error {
	plan, err := lensStoreConfig(os.Getenv)
	if err != nil {
		return fmt.Errorf("lens store: %w", err)
	}
	cfg := plan.Store
	if cfg.Bucket == "" && cfg.Dir == "" {
		slog.WarnContext(ctx, "object storage not configured - session replays and page snapshots are dropped at ingest, so replay and heatmaps stay empty")
		return nil
	}
	if plan.Warning != "" {
		slog.WarnContext(ctx, plan.Warning)
	}
	if cfg.PublicURLBase != "" && os.Getenv("APP_ENV") == "production" {
		slog.WarnContext(ctx, "Lens recordings share the publicly served media store - their keys are random, but a private store (PRIVATE_S3_BUCKET or PRIVATE_STORAGE_DIR), or LENS_S3_BUCKET or LENS_STORAGE_DIR, keeps them off the public endpoint", "store", cfg.Bucket+cfg.Dir)
	}
	store, err := objstore.New(ctx, cfg)
	if err != nil {
		return err
	}
	var blobs lensBlobs = store
	if plan.Before != nil {
		before, err := objstore.New(ctx, *plan.Before)
		if err != nil {
			return fmt.Errorf("lens store: the media store, for recordings written before they moved: %w", err)
		}
		blobs = movedStore{now: store, before: before}
	}
	lensSvc.SetBlobStore(blobs)
	channels.SetBlobStore(blobs)
	return nil
}
