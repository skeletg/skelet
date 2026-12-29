package front

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/core/lib/ratelimit"
)

// The settings table in memory. The service picks among the rows, so the ladder from a channel's value down to the
// registered default is the real one
type budgetSettings struct {
	rows []config.StoredValue
	down bool
}

func (s *budgetSettings) Upsert(_ context.Context, scope config.Scope, path, value string) (config.StoredValue, error) {
	row := config.StoredValue{Scope: scope, Path: path, Value: value}
	s.rows = append(s.rows, row)
	return row, nil
}
func (s *budgetSettings) Delete(context.Context, config.Scope, string) error { return nil }
func (s *budgetSettings) GetCandidates(_ context.Context, scope config.Scope, path string) ([]config.StoredValue, error) {
	if s.down {
		return nil, errors.New("settings unreachable")
	}
	var out []config.StoredValue
	for _, r := range s.rows {
		sameChannel := r.Scope.ChannelID != nil && scope.ChannelID != nil && *r.Scope.ChannelID == *scope.ChannelID
		if r.Path == path && (r.Scope.Kind == config.ScopeDefault || (r.Scope.Kind == scope.Kind && sameChannel)) {
			out = append(out, r)
		}
	}
	return out, nil
}
func (s *budgetSettings) ListInScopes(context.Context, config.Scope) ([]config.StoredValue, error) {
	return nil, nil
}
func (s *budgetSettings) ListAll(context.Context) ([]config.StoredValue, error) { return s.rows, nil }

// The storefront resolver as it runs with RATE_LIMIT_ENABLED unset: the general limiter has a rate of 0 and admits
// everything, and the upload limiter is there regardless
type budgetRig struct {
	t        *testing.T
	r        *Resolver
	cfg      *config.Service
	settings *budgetSettings
}

func newBudgetRig(t *testing.T) *budgetRig {
	t.Helper()
	settings := &budgetSettings{}
	cfg := config.NewService(settings)
	return &budgetRig{t: t, settings: settings, cfg: cfg, r: &Resolver{
		ConfigSvc:     cfg,
		RateLimiter:   ratelimit.NewMemory(0, time.Minute),
		UploadLimiter: ratelimit.NewMemory(0, time.Hour),
	}}
}

func (b *budgetRig) set(channelID uuid.UUID, path, value string) {
	b.t.Helper()
	if _, err := b.cfg.Set(context.Background(), path, value, config.Scope{Kind: config.ScopeChannel, ChannelID: &channelID}); err != nil {
		b.t.Fatalf("set %s=%s: %v", path, value, err)
	}
}

// A request on a channel from an address
func visitor(channelID uuid.UUID, addr string) context.Context {
	req := httptest.NewRequest("POST", "/api/front/graphql", nil)
	req.RemoteAddr = addr + ":40000"
	ctx := auth.WithRequest(context.Background(), req)
	return channel.WithChannel(ctx, &channel.Channel{ID: channelID})
}

// How many requests in a row are let through before the first refusal, up to tries
func (b *budgetRig) admitted(ctx context.Context, kind uploadKind, tries int) int {
	b.t.Helper()
	for i := range tries {
		err := b.r.checkUploadBudget(ctx, kind)
		if err == nil {
			continue
		}
		if !errors.Is(err, ErrRateLimited) || apperr.CodeOf(err) != "RATE_LIMITED" {
			b.t.Fatalf("request %d refused with %v (%s), want RATE_LIMITED", i+1, err, apperr.CodeOf(err))
		}
		return i
	}
	return tries
}

const anAddress, anotherAddress = "203.0.113.5", "203.0.113.6"

// With RATE_LIMIT_ENABLED unset every budget was 0, and an address could ask for signed uploads without end
func TestUploadBudgetHoldsWithRateLimitingOff(t *testing.T) {
	b := newBudgetRig(t)
	ctx := visitor(uuid.New(), anAddress)

	for i := range 100 {
		if err := b.r.checkRate(ctx, "review_media_upload"); err != nil {
			t.Fatalf("the general budget refused request %d with rate limiting off: %v", i+1, err)
		}
	}
	for _, kind := range []uploadKind{uploadReviewMedia, uploadOptionFile, uploadWebForm} {
		if n := b.admitted(ctx, kind, 40); n != config.DefaultUploadBudget {
			t.Errorf("%s: %d requests admitted in the hour, want the default %d and the next refused", kind, n, config.DefaultUploadBudget)
		}
	}
}

func TestUploadBudgetOfZeroIsNoLimit(t *testing.T) {
	b := newBudgetRig(t)
	shop := uuid.New()
	b.set(shop, config.UploadBudgetWebFormPath, "0")

	if n := b.admitted(visitor(shop, anAddress), uploadWebForm, 200); n != 200 {
		t.Errorf("a budget of 0 refused request %d, want none refused", n+1)
	}
	// Only that one was turned off
	if n := b.admitted(visitor(shop, anAddress), uploadReviewMedia, 40); n != config.DefaultUploadBudget {
		t.Errorf("review uploads: %d admitted, want the default still in force", n)
	}
}

// The setting is the channel's, and so is the count: one shop's limit is not another's
func TestUploadBudgetIsTheChannels(t *testing.T) {
	b := newBudgetRig(t)
	strict, other := uuid.New(), uuid.New()
	b.set(strict, config.UploadBudgetReviewMediaPath, "2")

	if n := b.admitted(visitor(strict, anAddress), uploadReviewMedia, 10); n != 2 {
		t.Errorf("the channel set to 2 admitted %d", n)
	}
	// The same address, already refused next door, starts from nothing here
	if n := b.admitted(visitor(other, anAddress), uploadReviewMedia, 40); n != config.DefaultUploadBudget {
		t.Errorf("the other channel admitted %d, want its own default %d", n, config.DefaultUploadBudget)
	}
}

// Three budgets, each per address: using one up leaves the other two, and leaves the next visitor theirs
func TestUploadBudgetsAreSeparate(t *testing.T) {
	b := newBudgetRig(t)
	shop := uuid.New()
	ctx := visitor(shop, anAddress)

	if n := b.admitted(ctx, uploadReviewMedia, 40); n != config.DefaultUploadBudget {
		t.Fatalf("review uploads: %d admitted", n)
	}
	if err := b.r.checkUploadBudget(ctx, uploadOptionFile); err != nil {
		t.Errorf("an option file after the review budget was used up: %v", err)
	}
	if err := b.r.checkUploadBudget(ctx, uploadWebForm); err != nil {
		t.Errorf("a form file after the review budget was used up: %v", err)
	}
	if err := b.r.checkUploadBudget(visitor(shop, anotherAddress), uploadReviewMedia); err != nil {
		t.Errorf("another address after this one used its budget up: %v", err)
	}
}

// A settings read that fails must not be the way to no limit
func TestUploadBudgetFallsBackToTheDefaultWhenItsSettingCannotBeRead(t *testing.T) {
	b := newBudgetRig(t)
	b.settings.down = true
	if n := b.admitted(visitor(uuid.New(), anAddress), uploadOptionFile, 40); n != config.DefaultUploadBudget {
		t.Errorf("%d admitted with the settings unreachable, want the default %d", n, config.DefaultUploadBudget)
	}
}

// What it cannot attribute it lets through, as every per-address budget here does
func TestUploadBudgetAdmitsWhatHasNoAddress(t *testing.T) {
	b := newBudgetRig(t)
	for range 40 {
		if err := b.r.checkUploadBudget(context.Background(), uploadWebForm); err != nil {
			t.Fatalf("a call with no HTTP request on it: %v", err)
		}
	}
	unwired := &Resolver{}
	for range 40 {
		if err := unwired.checkUploadBudget(visitor(uuid.New(), anAddress), uploadWebForm); err != nil {
			t.Fatalf("a resolver with no upload limiter: %v", err)
		}
	}
}

// Each of the three mutations spends its own budget before it does anything else. With a budget of 1 the first call
// gets as far as its own refusal - a bad id, nothing configured - and the second is turned away at the door
func TestTheThreeUploadMutationsSpendTheirBudget(t *testing.T) {
	b := newBudgetRig(t)
	shop := uuid.New()
	for _, path := range []string{config.UploadBudgetReviewMediaPath, config.UploadBudgetOptionFilePath, config.UploadBudgetWebFormPath} {
		b.set(shop, path, "1")
	}
	ctx := auth.WithCustomer(visitor(shop, anAddress), &auth.CustomerClaims{CustomerID: uuid.New(), ChannelID: shop})
	m := &mutationResolver{b.r}

	calls := map[string]func() error{
		"requestReviewMediaUpload": func() error {
			_, err := m.RequestReviewMediaUpload(ctx, "not-an-id", "a.jpg", "image/jpeg", 10)
			return err
		},
		"requestProductOptionFileUpload": func() error {
			_, err := m.RequestProductOptionFileUpload(ctx, "SKU", uuid.NewString(), "a.pdf", "application/pdf", 10)
			return err
		},
		"presignWebFormUpload": func() error {
			_, err := m.PresignWebFormUpload(ctx, "not-an-id", "cv", "a.pdf", "application/pdf", 10)
			return err
		},
	}
	for name, call := range calls {
		if err := call(); err == nil || errors.Is(err, ErrRateLimited) {
			t.Errorf("%s, first call: %v, want it through the budget and refused for its own reason", name, err)
		}
		if err := call(); !errors.Is(err, ErrRateLimited) {
			t.Errorf("%s, second call on a budget of 1: %v, want RATE_LIMITED", name, err)
		}
	}
}

// The three settings an admin changes them with: per channel, 30 to begin with, and never a negative number
func TestUploadBudgetSettings(t *testing.T) {
	for _, kind := range []uploadKind{uploadReviewMedia, uploadOptionFile, uploadWebForm} {
		def, ok := config.Find(kind.settingPath())
		if !ok {
			t.Fatalf("%s has no setting at %s", kind, kind.settingPath())
		}
		if def.Default != "30" || config.ScopingFor(def.Path) != config.ScopingChannel || def.Type != config.TypeInt || def.Public {
			t.Errorf("%s: default %q, scoping %q, type %q, public %v - want 30, per channel, a whole number, not public", def.Path, def.Default, config.ScopingFor(def.Path), def.Type, def.Public)
		}
		if def.Check == nil || def.Check("-1") == nil || def.Check("0") != nil || def.Check("500") != nil {
			t.Errorf("%s: takes a negative budget, or refuses 0 or 500", def.Path)
		}
	}
}
