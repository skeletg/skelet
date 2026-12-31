package inventory

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/events"
)

// What a channel can sell follows which locations it draws from and whether they are switched on. Neither moves a quantity, so no StockChanged fires - and search's is_in_stock, the cached product pages and the back-in-stock lists kept the old answer until each product happened to sell or be counted again

type availabilitySink struct {
	bus  *events.Bus
	mu   sync.Mutex
	seen []*ChannelAvailabilityChanged
}

// announced runs act against a service over the live connection and returns every availability event it published
func announced(t *testing.T, conn *sql.DB, flat bool, act func(s *Service)) []*ChannelAvailabilityChanged {
	t.Helper()
	sink := &availabilitySink{bus: events.NewBus()}
	sink.bus.Subscribe(EventChannelAvailabilityChanged, func(_ context.Context, e events.Event) error {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		sink.seen = append(sink.seen, e.(*ChannelAvailabilityChanged))
		return nil
	})
	s := reserveSvc(t, conn, nil)
	s.SetEventBus(sink.bus)
	s.SetFlatModeToggle(stubFlatMode{on: flat})
	act(s)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := sink.bus.Drain(ctx); err != nil {
		t.Fatalf("drain bus: %v", err)
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	return sink.seen
}

// A channel of the test's own - SetChannelLocations replaces the whole list, which is not this test's to do to a shared one
func seedChannel(t *testing.T, conn *sql.DB) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	slug := "avail-" + uuid.NewString()[:8]
	if err := conn.QueryRow(`INSERT INTO channels (slug, name, currency_code, default_locale) VALUES ($1, $1, 'USD', 'en') RETURNING id`, slug).Scan(&id); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(`DELETE FROM inventory_channel_locations WHERE channel_id = $1`, id)
		_, _ = conn.Exec(`DELETE FROM channels WHERE id = $1`, id)
	})
	return id
}

func assign(t *testing.T, s *Service, ch uuid.UUID, locations ...uuid.UUID) {
	t.Helper()
	list := make([]LocationAssignment, len(locations))
	for i, id := range locations {
		list[i] = LocationAssignment{LocationID: id, Priority: int32(i)}
	}
	if err := s.SetChannelLocations(context.Background(), ch, list); err != nil {
		t.Fatalf("SetChannelLocations: %v", err)
	}
}

func TestALocationJoiningOrLeavingAChannelIsAnnouncedWithItsProducts(t *testing.T) {
	conn := recomputeDB(t)
	itemID, stocked := seedLevel(t, conn, 5, 0)
	pid := productOf(t, conn, itemID)
	ch := seedChannel(t, conn)

	joined := announced(t, conn, false, func(s *Service) { assign(t, s, ch, stocked) })
	if len(joined) != 1 || joined[0].ChannelID != ch || len(joined[0].ProductIDs) != 1 || joined[0].ProductIDs[0] != pid {
		t.Fatalf("a stocked location joining = %+v, want one event for the channel naming the product", joined)
	}
	left := announced(t, conn, false, func(s *Service) { assign(t, s, ch) })
	if len(left) != 1 || left[0].ChannelID != ch || len(left[0].ProductIDs) != 1 || left[0].ProductIDs[0] != pid {
		t.Fatalf("a stocked location leaving = %+v, want one event for the channel naming the product", left)
	}
}

func TestAChangeThatMovesNothingAChannelCanSellIsNotAnnounced(t *testing.T) {
	conn := recomputeDB(t)
	itemID, stocked := seedLevel(t, conn, 5, 0)
	other := seedSecondLocation(t, conn, itemID, 5)
	empty := seedSecondLocation(t, conn, itemID, 0)
	off := seedSecondLocation(t, conn, itemID, 5)
	setLocationActive(t, conn, off, false)
	ch := seedChannel(t, conn)
	announced(t, conn, false, func(s *Service) { assign(t, s, ch, stocked, other) })

	for name, to := range map[string][]uuid.UUID{
		"the same locations in another order": {other, stocked},
		"an inactive location joining":        {other, stocked, off},
		"that inactive location leaving":      {other, stocked},
		"a location with nothing on it":       {other, stocked, empty},
	} {
		if got := announced(t, conn, false, func(s *Service) { assign(t, s, ch, to...) }); len(got) != 0 {
			t.Errorf("%s announced %+v, want nothing", name, got)
		}
	}
	// flat mode sells the item's own quantity, whatever the list says
	if got := announced(t, conn, true, func(s *Service) { assign(t, s, ch) }); len(got) != 0 {
		t.Errorf("flat mode announced %+v, want nothing", got)
	}
}

func TestSwitchingALocationOnOrOffIsAnnouncedToEveryChannelItSellsOn(t *testing.T) {
	conn := recomputeDB(t)
	itemID, locID := seedLevel(t, conn, 5, 0)
	pid := productOf(t, conn, itemID)
	chA, chB := seedChannel(t, conn), seedChannel(t, conn)
	attachLocation(t, conn, chA, locID, 0)
	attachLocation(t, conn, chB, locID, 0)
	ctx := context.Background()
	off, on := false, true
	renamed := "renamed"

	steps := []struct {
		name  string
		input UpdateLocationInput
		flat  bool
		want  int
	}{
		{"switched off", UpdateLocationInput{ID: locID, IsActive: &off}, false, 2},
		{"saved off again", UpdateLocationInput{ID: locID, IsActive: &off}, false, 0},
		{"renamed", UpdateLocationInput{ID: locID, Name: &renamed}, false, 0},
		{"switched on", UpdateLocationInput{ID: locID, IsActive: &on}, false, 2},
		{"switched off in flat mode", UpdateLocationInput{ID: locID, IsActive: &off}, true, 0},
	}
	for _, step := range steps {
		got := announced(t, conn, step.flat, func(s *Service) {
			if _, err := s.UpdateLocation(ctx, step.input); err != nil {
				t.Fatalf("%s: UpdateLocation: %v", step.name, err)
			}
		})
		if len(got) != step.want {
			t.Fatalf("%s announced %d events, want %d: %+v", step.name, len(got), step.want, got)
		}
		channels := map[uuid.UUID]bool{}
		for _, e := range got {
			channels[e.ChannelID] = true
			if len(e.ProductIDs) != 1 || e.ProductIDs[0] != pid {
				t.Errorf("%s: products = %v, want the one stocked there", step.name, e.ProductIDs)
			}
		}
		if step.want == 2 && (!channels[chA] || !channels[chB]) {
			t.Errorf("%s: channels = %v, want both the location is assigned to", step.name, channels)
		}
	}
}

type failingProductsRepo struct {
	Repository
	lists [][]Location // what ListChannelLocations answers, call by call
	saved bool
}

func (f *failingProductsRepo) ListChannelLocations(context.Context, uuid.UUID) ([]Location, error) {
	next := f.lists[0]
	f.lists = f.lists[1:]
	return next, nil
}

func (f *failingProductsRepo) SetChannelLocations(context.Context, uuid.UUID, []LocationAssignment) error {
	f.saved = true
	return nil
}

func (f *failingProductsRepo) ListProductIDsStockedAt(context.Context, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, errors.New("database went away")
}

// The refresh is a courtesy to the storefront - failing to work out who needs it must not fail a save that is already committed
func TestAFailedProductReadLeavesTheAssignmentSaved(t *testing.T) {
	repo := &failingProductsRepo{lists: [][]Location{nil, {loc("a")}}}
	s := &Service{repo: repo}
	s.SetEventBus(events.NewBus())

	if err := s.SetChannelLocations(context.Background(), uuid.New(), []LocationAssignment{{LocationID: uuid.New()}}); err != nil {
		t.Fatalf("SetChannelLocations = %v, want the save to stand", err)
	}
	if !repo.saved {
		t.Error("the assignment was not written")
	}
}
