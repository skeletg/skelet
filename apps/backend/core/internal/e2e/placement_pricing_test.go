package e2e

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/internal/order"
)

// A tax provider that notes whether the placing chain - the first thing inside the placement transaction - had run when it was asked
type recordingTax struct {
	mu      sync.Mutex
	inTx    *bool
	cents   int64
	err     error
	asked   []order.RemoteTaxInput
	askedIn []bool
}

func (r *recordingTax) Tax(_ context.Context, in order.RemoteTaxInput) (int64, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, in)
	r.askedIn = append(r.askedIn, *r.inTx)
	if r.err != nil {
		return 0, false, r.err
	}
	return r.cents, true, nil
}

// Scenario: a channel taxed by a provider over HTTP. The provider is asked before the placement transaction opens, once,
// and its answer is the order's tax. It is asked again inside only when a plugin on the placing chain moved what the
// tax is worked out on, and a failing fail-closed provider still refuses the order - unless a plugin taxed it
func TestTheTaxProviderIsAskedBeforeThePlacementTransaction(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 20, 10_000)

	var inTx bool
	var onPlacing func(*order.OrderPlacing)
	h.D.Bus.SubscribeSync(order.EventPlacing, 0, func(_ context.Context, e events.Event) error {
		p := e.(*order.OrderPlacing)
		if p.ChannelID != f.Channel.ID { // the harness outlives this test, and so does this subscriber
			return nil
		}
		if p.Tx != nil {
			inTx = true
		}
		if onPlacing != nil {
			onPlacing(p)
		}
		return nil
	})
	t.Cleanup(func() {
		onPlacing = nil
		h.D.Order.SetRemoteTax(nil)
	})
	place := func(t *testing.T, provider *recordingTax, hook func(*order.OrderPlacing)) (order.Order, error) {
		t.Helper()
		inTx, onPlacing = false, hook
		provider.inTx = &inTx
		h.D.Order.SetRemoteTax(provider)
		c, err := h.D.Cart.CreateGuestCart(h.Ctx, f.Channel.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.D.Cart.AddToCart(h.Ctx, c.ID, nil, f.Product.SKU, 1); err != nil {
			t.Fatalf("add: %v", err)
		}
		o, err := h.TryPlace(t, f.Channel, c.ID)
		h.Settle(t)
		if !inTx {
			t.Fatal("the placing chain never ran inside a transaction - the test can't tell before from inside")
		}
		return o, err
	}

	t.Run("asked once, ahead of the transaction", func(t *testing.T) {
		provider := &recordingTax{cents: 777}
		o, err := place(t, provider, nil)
		if err != nil {
			t.Fatalf("place: %v", err)
		}
		if len(provider.asked) != 1 || provider.askedIn[0] {
			t.Fatalf("the provider was asked %d times, inside the transaction: %v - want once, before it", len(provider.asked), provider.askedIn)
		}
		if o.TaxAmount != 777 {
			t.Errorf("the order's tax is %d, want the provider's 777", o.TaxAmount)
		}
	})

	t.Run("asked again when a plugin moves the discount", func(t *testing.T) {
		provider := &recordingTax{cents: 777}
		o, err := place(t, provider, func(p *order.OrderPlacing) { p.DiscountCents += 1_000 })
		if err != nil {
			t.Fatalf("place: %v", err)
		}
		if len(provider.asked) != 2 || provider.askedIn[0] || !provider.askedIn[1] {
			t.Fatalf("asked %d times, inside: %v - want before, then inside on the new figures", len(provider.asked), provider.askedIn)
		}
		if got := provider.asked[1].DiscountCents; got != provider.asked[0].DiscountCents+1_000 {
			t.Errorf("the second ask carried a discount of %d, want the plugin's 1000 more than %d", got, provider.asked[0].DiscountCents)
		}
		if o.DiscountAmount != provider.asked[1].DiscountCents || o.TaxAmount != 777 {
			t.Errorf("the order: discount %d, tax %d", o.DiscountAmount, o.TaxAmount)
		}
	})

	t.Run("a failing fail-closed provider refuses the order, asked once", func(t *testing.T) {
		provider := &recordingTax{err: errors.New("tax provider down")}
		if _, err := place(t, provider, nil); err == nil {
			t.Fatal("the order was placed without its tax")
		}
		if len(provider.asked) != 1 {
			t.Errorf("the provider was asked %d times, want once", len(provider.asked))
		}
		if reserved := h.ReservedFor(t, f); reserved != 2 { // the two orders placed above
			t.Errorf("%v reserved after a refused order, want the 2 of the orders that were placed", reserved)
		}
	})

	t.Run("a plugin's tax stands where the provider failed", func(t *testing.T) {
		provider := &recordingTax{err: errors.New("tax provider down")}
		o, err := place(t, provider, func(p *order.OrderPlacing) { cents := int64(321); p.TaxCents = &cents })
		if err != nil {
			t.Fatalf("place: %v", err)
		}
		if o.TaxAmount != 321 {
			t.Errorf("the order's tax is %d, want the plugin's 321", o.TaxAmount)
		}
	})
}
