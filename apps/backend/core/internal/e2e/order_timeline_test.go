package e2e

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/internal/order"
)

// Scenario: the buyer reads their own part of the order's timeline. The timeline is the operators' log, and the storefront used to return all of it - a hold's reason included - which the order page printed and the storefront assistant read out
func TestTheBuyerDoesNotReadTheOperatorsTimeline(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 10, 2300)
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()

	placed := h.PlaceGuestCOD(t, f, 1)
	h.Settle(t)
	const reason = "possible fraud - card country mismatch, call customer"
	if _, err := h.D.Order.HoldOrder(h.Ctx, placed.ID, reason); err != nil {
		t.Fatalf("HoldOrder: %v", err)
	}
	if _, err := h.D.Order.ReleaseOrder(h.Ctx, placed.ID); err != nil {
		t.Fatalf("ReleaseOrder: %v", err)
	}
	if _, err := h.D.Order.UpdateStatus(h.Ctx, placed.ID, order.OrderStatusConfirmed); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	h.Settle(t)

	// The dashboard's timeline still has every entry, the reason included
	full, err := h.D.Order.GetByID(h.Ctx, placed.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if !strings.Contains(fmt.Sprint(full.Events), reason) {
		t.Fatalf("the operators' timeline lost the hold reason: %+v", full.Events)
	}

	data, errs := h.gqlPost(t, ts, f.Channel.ID.String(), fmt.Sprintf(
		`{ guestOrder(id: %q, email: %q) { events { type message } } }`, placed.ID, placed.Email))
	if len(errs) > 0 {
		t.Fatalf("guestOrder: %v", errs)
	}
	events, _ := data["guestOrder"].(map[string]any)["events"].([]any)
	var kinds []string
	for _, raw := range events {
		e, _ := raw.(map[string]any)
		kind, _ := e["type"].(string)
		msg, _ := e["message"].(string)
		kinds = append(kinds, kind)
		for _, secret := range []string{"fraud", "mismatch", "hold", "Hold"} {
			if strings.Contains(msg, secret) || strings.Contains(kind, secret) {
				t.Errorf("the buyer's timeline carries the operators' entry %s %q", kind, msg)
			}
		}
	}
	if got, want := strings.Join(kinds, ","), "order_placed,order_confirmed"; got != want {
		t.Errorf("the buyer's timeline = %s, want %s", got, want)
	}
}
