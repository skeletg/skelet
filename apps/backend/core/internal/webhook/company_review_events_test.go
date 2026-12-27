package webhook

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/companyreview"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
)

// An integrator can subscribe to the three company-review events, and to nothing else of a company review's
func TestCompanyReviewEventsCanBeSubscribedTo(t *testing.T) {
	defined := map[string]EventDefinition{}
	for _, d := range AllEvents() {
		if strings.HasPrefix(d.Type, "company_review.") {
			defined[d.Type] = d
		}
	}
	want := []string{companyreview.EventSubmitted, companyreview.EventApproved, companyreview.EventRejected}
	if len(defined) != len(want) {
		t.Errorf("%d company_review.* events are offered, want %d - the bus-only one is not an integrator's", len(defined), len(want))
	}
	for _, eventType := range want {
		d, ok := defined[eventType]
		if !ok || d.Kind != KindAsync || d.Name == "" || d.Description == "" {
			t.Errorf("%s is offered as %+v, want an async event with a name and a description", eventType, d)
		}
		if err := ValidateEventTypes([]string{eventType}, KindAsync); err != nil {
			t.Errorf("a webhook can't subscribe to %s: %v", eventType, err)
		}
	}
	if err := ValidateEventTypes([]string{companyreview.EventChanged}, KindAsync); err == nil {
		t.Errorf("a webhook can subscribe to %s, which is only for core", companyreview.EventChanged)
	}
}

// A channel's webhook receives its channel's company reviews
func TestCompanyReviewEventsReachTheirChannelsWebhooks(t *testing.T) {
	ch := uuid.New()
	said := companyreview.ReviewEvent{ReviewID: uuid.New(), ChannelID: ch}
	for _, e := range []events.Event{&companyreview.Submitted{ReviewEvent: said}, &companyreview.Approved{ReviewEvent: said}, &companyreview.Rejected{ReviewEvent: said}} {
		if got := eventStoreID(e); got == nil || *got != ch {
			t.Errorf("%s scoped to %v, want its channel", e.Type(), got)
		}
	}
}
