package review

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// What the database-backed review tests stand on: a channel, a product on a type, and a service with no bus or config - so the policy is the strict default
type reviewFixture struct {
	t    *testing.T
	conn *sql.DB
	svc  *Service
}

func newReviewFixture(t *testing.T) reviewFixture {
	conn := testdb.Require(t)
	return reviewFixture{t: t, conn: conn, svc: NewService(NewRepository(db.New(conn), txrunner.New(conn)), txrunner.New(conn))}
}

func (f reviewFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.conn.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f reviewFixture) id(query string, args ...any) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.conn.QueryRow(query, args...).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f reviewFixture) channel() uuid.UUID {
	return f.id(`INSERT INTO channels (slug, name, currency_code, is_active) VALUES ($1, 'R', 'USD', true) RETURNING id`, "rv-"+uuid.NewString()[:8])
}

func (f reviewFixture) productType() uuid.UUID {
	return f.id(`INSERT INTO catalog_product_types (slug, name) VALUES ($1, 'T') RETURNING id`, "rv-"+uuid.NewString()[:8])
}

func (f reviewFixture) product(typeID uuid.UUID) (uuid.UUID, string) {
	sku := "rv-" + uuid.NewString()[:8]
	return f.id(`INSERT INTO catalog_products (product_type_id, sku, url, kind) VALUES ($1, $2, $2, 'simple') RETURNING id`, typeID, sku), sku
}

func (f reviewFixture) customer(channelID uuid.UUID) uuid.UUID {
	group := f.id(`SELECT id FROM customer_groups LIMIT 1`)
	return f.id(`INSERT INTO customers (email, password_hash, customer_group_id, channel_id) VALUES ($1, 'x', $2, $3) RETURNING id`,
		"rv-"+uuid.NewString()[:8]+"@example.invalid", group, channelID)
}

func (f reviewFixture) question(inputType InputType) uuid.UUID {
	return f.id(`INSERT INTO review_questions (slug, input_type) VALUES ($1, $2) RETURNING id`, "rv-"+uuid.NewString()[:8], string(inputType))
}

// An approved review by a guest, rated when rating is 1-5
func (f reviewFixture) approved(productID, channelID, ratingQuestion uuid.UUID, title string, rating int) uuid.UUID {
	id := f.id(`INSERT INTO reviews (product_id, guest_name, channel_id, locale, title, status) VALUES ($1, 'G', $2, 'en', $3, 'approved') RETURNING id`,
		productID, channelID, title)
	if rating > 0 {
		f.exec(`INSERT INTO review_answers (review_id, question_id, rating_value) VALUES ($1, $2, $3)`, id, ratingQuestion, rating)
	}
	return id
}

func on(channelID uuid.UUID) context.Context {
	return channel.WithChannel(context.Background(), &channel.Channel{ID: channelID, DefaultLocale: "en"})
}
