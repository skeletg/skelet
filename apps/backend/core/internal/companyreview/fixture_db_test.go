package companyreview

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// What the database-backed tests stand on: channels with their languages, and a service reading them from the fixture
type fixture struct {
	t    *testing.T
	conn *sql.DB
	svc  *Service
	// The languages each channel sells in, its default first - what wiring reads from the channel service
	locales map[uuid.UUID][]string
	// The settings, kept in memory and read through the real service
	cfg *config.Service
	bus *events.Bus
	// Every company-review event the bus delivered. Delivery is detached, so the order is not the order of the writes
	mu  sync.Mutex
	log []events.Event
}

func newFixture(t *testing.T) *fixture {
	conn := testdb.Require(t)
	f := &fixture{t: t, conn: conn, locales: map[uuid.UUID][]string{}, cfg: config.NewService(&storedSettings{}), bus: events.NewBus()}
	f.svc = NewService(NewRepository(db.New(conn)), txrunner.New(conn), f, NewBuyers(db.New(conn)))
	f.svc.SetConfig(f.cfg)
	f.svc.SetEventBus(f.bus)
	for _, eventType := range []string{EventSubmitted, EventApproved, EventRejected, EventChanged, EventAspectsChanged} {
		f.bus.Subscribe(eventType, func(_ context.Context, e events.Event) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.log = append(f.log, e)
			return nil
		})
	}
	return f
}

// What the bus has delivered of one type, once it has nothing left to deliver
func (f *fixture) heard(eventType string) []events.Event {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := f.bus.WaitIdle(ctx); err != nil {
		f.t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []events.Event
	for _, e := range f.log {
		if e.Type() == eventType {
			out = append(out, e)
		}
	}
	return out
}

// Every company_review.submitted delivered, lowest revision first
func (f *fixture) events() []Submitted {
	f.t.Helper()
	var out []Submitted
	for _, e := range f.heard(EventSubmitted) {
		out = append(out, *e.(*Submitted))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Revision < out[j].Revision })
	return out
}

// An admin, and an integration with a token, as the moderation calls are told who is acting
func (f *fixture) admin() auth.Actor {
	id := f.id(`INSERT INTO admin_users (email, password_hash, first_name, last_name) VALUES ($1, 'x', 'A', 'B') RETURNING id`,
		"cr-"+uuid.NewString()[:8]+"@example.invalid")
	return auth.Actor{Kind: auth.ActorAdmin, ID: id}
}

func (f *fixture) integration() auth.Actor {
	return auth.Actor{Kind: auth.ActorIntegration, ID: f.id(`INSERT INTO integrations (name, token_hash) VALUES ('ERP sync', $1) RETURNING id`, uuid.NewString())}
}

// A review written straight into the table by a customer of its own, for tests of lists and sums that need many
func (f *fixture) stored(channelID uuid.UUID, status Status, rating int, locale string, at time.Time) uuid.UUID {
	return f.id(`INSERT INTO company_reviews (channel_id, subject, customer_id, rating, locale, status, submitted_at)
	             VALUES ($1, 'company', $2, $3, $4, $5, $6) RETURNING id`, channelID, f.customer(channelID), rating, locale, string(status), at)
}

// Turns company reviews on for a channel under a subject, a purchase required as on a fresh install
func (f *fixture) collect(channelID uuid.UUID, subject Subject) {
	f.set(channelID, PathEnabled, "true")
	f.set(channelID, PathSubject, string(subject))
}

func (f *fixture) set(channelID uuid.UUID, path, value string) {
	f.t.Helper()
	mustSet(f.t, f.cfg, path, value, config.Scope{Kind: config.ScopeChannel, ChannelID: &channelID})
}

func (f *fixture) ChannelLocales(_ context.Context, channelID uuid.UUID) ([]string, error) {
	codes, ok := f.locales[channelID]
	if !ok {
		return nil, errors.New("no such channel")
	}
	return codes, nil
}

func (f *fixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.conn.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) id(query string, args ...any) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.conn.QueryRow(query, args...).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) count(query string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.conn.QueryRow(query, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// A channel selling in the given languages, the first its default - English alone when none is named
func (f *fixture) channel(locales ...string) uuid.UUID {
	if len(locales) == 0 {
		locales = []string{"en"}
	}
	// The test database knows English alone, and a channel's default locale is a key into locales
	f.exec(`INSERT INTO locales (code, name) VALUES ($1, $1) ON CONFLICT (code) DO NOTHING`, locales[0])
	id := f.id(`INSERT INTO channels (slug, name, currency_code, is_active, default_locale) VALUES ($1, 'C', 'USD', true, $2) RETURNING id`,
		"cr-"+uuid.NewString()[:8], locales[0])
	f.locales[id] = locales
	return id
}

func (f *fixture) customer(channelID uuid.UUID) uuid.UUID {
	return f.customerNamed(channelID, "", "")
}

func (f *fixture) customerNamed(channelID uuid.UUID, first, last string) uuid.UUID {
	group := f.id(`SELECT id FROM customer_groups LIMIT 1`)
	return f.id(`INSERT INTO customers (email, password_hash, customer_group_id, channel_id, first_name, last_name) VALUES ($1, 'x', $2, $3, $4, $5) RETURNING id`,
		"cr-"+uuid.NewString()[:8]+"@example.invalid", group, channelID, first, last)
}

// A customer's order on a channel, in the status given
func (f *fixture) order(channelID, customerID uuid.UUID, status string) uuid.UUID {
	return f.id(`INSERT INTO orders (channel_id, customer_id, email, status, currency_code, billing_first_name, billing_last_name)
	             VALUES ($1, $2, 'account@example.invalid', $3, 'USD', 'Billing', 'Name') RETURNING id`, channelID, customerID, status)
}

// An order placed without an account, under the address given
func (f *fixture) guestOrder(channelID uuid.UUID, email, status string) uuid.UUID {
	return f.id(`INSERT INTO orders (channel_id, email, status, currency_code, billing_first_name, billing_last_name)
	             VALUES ($1, $2, $3, 'USD', 'Greta', 'Guest') RETURNING id`, channelID, email, status)
}

func customerAuthor(id uuid.UUID) Author { return Author{CustomerID: &id} }

func guestAuthor(email string) Author { return Author{GuestEmail: email} }

// A review written straight into the table, rating the given aspects - for tests of what the aspects do once rated
func (f *fixture) reviewRating(channelID uuid.UUID, rated map[uuid.UUID]int) uuid.UUID {
	id := f.id(`INSERT INTO company_reviews (channel_id, subject, customer_id, rating, locale) VALUES ($1, 'company', $2, 5, 'en') RETURNING id`,
		channelID, f.customer(channelID))
	for aspectID, rating := range rated {
		f.exec(`INSERT INTO company_review_aspect_ratings (review_id, aspect_id, rating) VALUES ($1, $2, $3)`, id, aspectID, rating)
	}
	return id
}

// The aspects of a saved set, by their default-language label
func byLabel(aspects []Aspect, locale string) map[string]Aspect {
	out := make(map[string]Aspect, len(aspects))
	for _, a := range aspects {
		out[a.Labels[locale]] = a
	}
	return out
}

// The saved set as an admin would send it back: every aspect as it is
func asInput(aspects []Aspect) []AspectInput {
	out := make([]AspectInput, 0, len(aspects))
	for _, a := range aspects {
		out = append(out, AspectInput{ID: a.ID, Labels: a.Labels, IsRequired: a.IsRequired, Retired: !a.Active()})
	}
	return out
}
