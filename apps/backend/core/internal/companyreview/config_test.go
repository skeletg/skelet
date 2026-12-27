package companyreview

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/config"
)

// Every stored row for a path, whatever its scope - the service picks among them, so the ladder under test is the real one
type storedSettings struct{ rows []config.StoredValue }

func (s *storedSettings) Upsert(_ context.Context, scope config.Scope, path, value string) (config.StoredValue, error) {
	row := config.StoredValue{Scope: scope, Path: path, Value: value}
	for i, r := range s.rows {
		if r.Path == path && sameScope(r.Scope, scope) {
			s.rows[i] = row
			return row, nil
		}
	}
	s.rows = append(s.rows, row)
	return row, nil
}

func (s *storedSettings) Delete(context.Context, config.Scope, string) error { return nil }

func (s *storedSettings) GetCandidates(_ context.Context, scope config.Scope, path string) ([]config.StoredValue, error) {
	var out []config.StoredValue
	for _, r := range s.rows {
		if r.Path == path && (sameScope(r.Scope, scope) || r.Scope.Kind == config.ScopeDefault) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *storedSettings) ListInScopes(context.Context, config.Scope) ([]config.StoredValue, error) {
	return nil, nil
}

func (s *storedSettings) ListAll(context.Context) ([]config.StoredValue, error) { return s.rows, nil }

func sameScope(a, b config.Scope) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.ChannelID == nil || b.ChannelID == nil {
		return a.ChannelID == b.ChannelID
	}
	return *a.ChannelID == *b.ChannelID
}

func mustSet(t *testing.T, cfg *config.Service, path, value string, scope config.Scope) {
	t.Helper()
	if _, err := cfg.Set(context.Background(), path, value, scope); err != nil {
		t.Fatalf("set %s=%s: %v", path, value, err)
	}
}

// 8.3: an install that never opens the settings page collects nothing, and what it would ask is each order, with a purchase
func TestSettingsDefaultToOff(t *testing.T) {
	want := Settings{Enabled: false, Subject: SubjectOrder, RequirePurchase: true}
	if got := ReadSettings(context.Background(), nil, uuid.New()); got != want {
		t.Errorf("with no settings service = %+v, want %+v", got, want)
	}
	cfg := config.NewService(&storedSettings{})
	if got := ReadSettings(context.Background(), cfg, uuid.New()); got != want {
		t.Errorf("with nothing stored = %+v, want %+v", got, want)
	}
}

// 8.1: each channel decides for itself, and one that hasn't takes the store-wide value
func TestSettingsAreReadPerChannel(t *testing.T) {
	ctx := context.Background()
	cfg := config.NewService(&storedSettings{})
	here, elsewhere := uuid.New(), uuid.New()
	onHere := config.Scope{Kind: config.ScopeChannel, ChannelID: &here}

	mustSet(t, cfg, PathEnabled, "true", config.DefaultScope)
	mustSet(t, cfg, PathSubject, string(SubjectCompany), config.DefaultScope)
	mustSet(t, cfg, PathSubject, string(SubjectOrder), onHere)
	mustSet(t, cfg, PathRequirePurchase, "false", onHere)

	if got, want := ReadSettings(ctx, cfg, here), (Settings{Enabled: true, Subject: SubjectOrder, RequirePurchase: false}); got != want {
		t.Errorf("the channel with its own values = %+v, want %+v", got, want)
	}
	if got, want := ReadSettings(ctx, cfg, elsewhere), (Settings{Enabled: true, Subject: SubjectCompany, RequirePurchase: true}); got != want {
		t.Errorf("a channel without its own = %+v, want the store-wide %+v", got, want)
	}
}

// The subject is a choice of two, and the settings page offers exactly those
func TestSubjectIsOneOfTwo(t *testing.T) {
	cfg := config.NewService(&storedSettings{})
	if _, err := cfg.Set(context.Background(), PathSubject, "product", config.DefaultScope); err == nil {
		t.Error("a subject that is neither order nor company was accepted")
	}
	def, ok := config.Find(PathSubject)
	if !ok || len(def.Options) != 2 {
		t.Fatalf("subject options = %+v, want order and company", def.Options)
	}
	for _, o := range def.Options {
		if !Subject(o.Value).Valid() {
			t.Errorf("option %q is not a subject", o.Value)
		}
	}
}

// The three sit in the reviews section, which is set per channel
func TestSettingsAreChannelScoped(t *testing.T) {
	for _, path := range []string{PathEnabled, PathSubject, PathRequirePurchase} {
		if _, ok := config.Find(path); !ok {
			t.Fatalf("%s is not registered", path)
		}
		if got := config.ScopingFor(path); got != config.ScopingChannel {
			t.Errorf("%s scoping = %q, want channel", path, got)
		}
	}
}
