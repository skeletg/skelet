package companyreview

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/events"
)

const zeroID = "00000000-0000-0000-0000-000000000000"

func payload(t *testing.T, e events.Event) (map[string]any, string) {
	t.Helper()
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	return fields, string(raw)
}

// 9.1, 9.3, 3.10: what an integrator receives - the review, its channel, subject, rating, language and order, and
// nothing about who wrote it
func TestAnEventsPayloadNamesTheReviewAndItsOrder(t *testing.T) {
	customer, order, moderator := uuid.New(), uuid.New(), uuid.New()
	reply := "Thank you"
	now := time.Now()
	rev := Review{
		ID: uuid.New(), ChannelID: uuid.New(), Subject: SubjectOrder, OrderID: &order, OrderNumber: "ORD-000042",
		CustomerID: &customer, AuthorName: "Mila J.", VerifiedBuyer: true, Rating: 4, Comment: "Arrived early", Locale: "de-at",
		Status: StatusApproved, Revision: 3, ModeratedBy: &moderator, ModeratedAt: &now, ModerationNote: "fine", Reply: &reply,
	}
	want := []string{"ChannelID", "Locale", "OrderID", "OrderNumber", "Rating", "ReviewID", "Revision", "Status", "Subject"}
	for _, e := range []events.Event{&Submitted{describe(rev)}, &Approved{describe(rev)}, &Rejected{describe(rev)}} {
		fields, raw := payload(t, e)
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, want) {
			t.Errorf("%s carries %v, want %v", e.Type(), keys, want)
		}
		if fields["ReviewID"] != rev.ID.String() || fields["ChannelID"] != rev.ChannelID.String() || fields["Subject"] != "order" || fields["Status"] != "approved" ||
			fields["Rating"] != float64(4) || fields["Locale"] != "de-at" || fields["Revision"] != float64(3) || fields["OrderID"] != order.String() || fields["OrderNumber"] != "ORD-000042" {
			t.Errorf("%s payload = %s", e.Type(), raw)
		}
		for _, private := range []string{customer.String(), moderator.String(), "Mila", "Arrived early", "Thank you", "fine"} {
			if strings.Contains(raw, private) {
				t.Errorf("%s payload carries %q: %s", e.Type(), private, raw)
			}
		}
	}
}

// 9.3: a review with no order has null order fields - never an all-zero id or an empty number
func TestAReviewWithNoOrderHasNullOrderFields(t *testing.T) {
	customer := uuid.New()
	rev := Review{ID: uuid.New(), ChannelID: uuid.New(), Subject: SubjectCompany, CustomerID: &customer, Rating: 5, Locale: "en", Status: StatusPending, Revision: 1}
	for _, e := range []events.Event{&Submitted{describe(rev)}, &Approved{describe(rev)}, &Rejected{describe(rev)}} {
		fields, raw := payload(t, e)
		orderID, hasID := fields["OrderID"]
		number, hasNumber := fields["OrderNumber"]
		if !hasID || !hasNumber || orderID != nil || number != nil {
			t.Errorf("%s order fields = %v, %v - want both present and null: %s", e.Type(), orderID, number, raw)
		}
		if strings.Contains(raw, zeroID) {
			t.Errorf("%s payload carries an all-zero id: %s", e.Type(), raw)
		}
	}
	// A guest's review: no customer, and still nothing zero
	guest := rev
	guest.CustomerID = nil
	if _, raw := payload(t, &Submitted{describe(guest)}); strings.Contains(raw, zeroID) || strings.Contains(raw, "@") {
		t.Errorf("a guest's payload = %s", raw)
	}
}

// 9.2: a company review's events are its own - none is a product-review event, and each reaches its channel's webhooks
func TestCompanyReviewEventsAreNotProductReviewEvents(t *testing.T) {
	ch := uuid.New()
	rev := ReviewEvent{ReviewID: uuid.New(), ChannelID: ch}
	for _, e := range []events.Event{&Submitted{rev}, &Approved{rev}, &Rejected{rev}, &Changed{ReviewID: &rev.ReviewID, ChannelID: ch}} {
		if !strings.HasPrefix(e.Type(), "company_review.") {
			t.Errorf("event type %q is not a company review's", e.Type())
		}
		scoped, ok := e.(interface{ EventChannelID() uuid.UUID })
		if !ok || scoped.EventChannelID() != ch {
			t.Errorf("%s is not scoped to its channel - a webhook on that channel would never receive it", e.Type())
		}
	}
}
