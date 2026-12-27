package notification

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/companyreview"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// Each time a company review becomes pending - new, or changed by its author - the channel's moderators get one item
func TestACompanyReviewReachesTheInboxEachTimeItIsPending(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	var ch uuid.UUID
	if err := conn.QueryRow(`INSERT INTO channels (slug, name, currency_code, is_active) VALUES ($1, 'N', 'USD', true) RETURNING id`, "nt-"+uuid.NewString()[:8]).Scan(&ch); err != nil {
		t.Fatal(err)
	}
	notifier := NewNotifier(New(db.New(conn), nil))
	bus := events.NewBus()
	notifier.Register(bus)

	review := uuid.New()
	said := func(revision int, status companyreview.Status) *companyreview.Submitted {
		return &companyreview.Submitted{ReviewID: review, ChannelID: ch, Subject: companyreview.SubjectCompany, Status: status, Rating: 4, Locale: "en", Revision: revision}
	}
	inbox := func() []db.AdminNotification {
		t.Helper()
		if err := bus.WaitIdle(ctx); err != nil {
			t.Fatal(err)
		}
		rows, err := conn.Query(`SELECT category, severity, title, body, required_permission, channel_id, entity_type, entity_id, action_url, dedupe_key
		                         FROM admin_notifications WHERE entity_type = 'company_review' AND entity_id = $1 ORDER BY dedupe_key`, review.String())
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []db.AdminNotification
		for rows.Next() {
			var n db.AdminNotification
			if err := rows.Scan(&n.Category, &n.Severity, &n.Title, &n.Body, &n.RequiredPermission, &n.ChannelID, &n.EntityType, &n.EntityID, &n.ActionUrl, &n.DedupeKey); err != nil {
				t.Fatal(err)
			}
			out = append(out, n)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// New: one item, for the channel's moderators, leading to the review
	bus.Publish(ctx, said(1, companyreview.StatusPending))
	items := inbox()
	if len(items) != 1 {
		t.Fatalf("a new review put %d items in the inbox, want 1", len(items))
	}
	if n := items[0]; n.Category != CategoryReview || n.RequiredPermission != PermReviews || !n.ChannelID.Valid || n.ChannelID.UUID != ch || n.ActionUrl != "/reviews/company/"+review.String() || n.Severity != SeverityWarning {
		t.Errorf("the item = %+v, want a review notice for the channel's reviews.view holders, linking to the review", n)
	}

	// The same event delivered again is the same item
	bus.Publish(ctx, said(1, companyreview.StatusPending))
	if items = inbox(); len(items) != 1 {
		t.Fatalf("a redelivered event made %d items, want still 1", len(items))
	}

	// Changed by its author: a second item, saying so
	bus.Publish(ctx, said(2, companyreview.StatusPending))
	if items = inbox(); len(items) != 2 {
		t.Fatalf("an edited review left %d items, want 2", len(items))
	}
	if items[0].Body == items[1].Body {
		t.Errorf("the second item says the same as the first: %q", items[1].Body)
	}
	bus.Publish(ctx, said(3, companyreview.StatusPending))
	if items = inbox(); len(items) != 3 {
		t.Errorf("a third time pending left %d items, want 3", len(items))
	}

	// A review that isn't waiting asks nothing of a moderator
	bus.Publish(ctx, said(4, companyreview.StatusApproved))
	if items = inbox(); len(items) != 3 {
		t.Errorf("a review that is not pending left %d items, want still 3", len(items))
	}
}
