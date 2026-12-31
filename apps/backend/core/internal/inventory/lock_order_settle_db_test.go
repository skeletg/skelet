package inventory

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/cart"
)

// Resolves the SKUs an edited cart names - an edit reads its new line set from the cart, not from product ids
type skuMap map[string]uuid.UUID

func (m skuMap) GetProductIDBySKU(_ context.Context, sku string) (uuid.UUID, error) {
	if id, ok := m[sku]; ok {
		return id, nil
	}
	return uuid.Nil, ErrItemNotFound
}

func (skuMap) ProductSKUs(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, nil
}

func (skuMap) KitComponents(context.Context, uuid.UUID) ([]KitComponentRef, error) {
	return nil, nil
}

// A return walks the cells an order shipped from in map order, and an edit releases one line set and reserves another in the same transaction - each against a placement holding the same products
func TestAPlacementAndAReturnOrAnEditOfTheSameProductsDoNotDeadlock(t *testing.T) {
	conn := recomputeDB(t)
	ch, pidA, pidB, _, _ := twoProductsOneChannel(t, conn)
	s := reserveSvc(t, conn, nil)
	s.SetProductLookup(skuMap{"lock-a": pidA, "lock-b": pidB})
	ctx := context.Background()

	for round := range 40 {
		earlier := seedOrder(t, conn, ch)
		lineA, lineB := seedOrderLine(t, conn, earlier, 1), seedOrderLine(t, conn, earlier, 1)
		if _, err := s.Reserve(ctx, ch, earlier, []ReserveLine{
			{ProductID: pidB, OrderLineID: lineB, Quantity: 1},
			{ProductID: pidA, OrderLineID: lineA, Quantity: 1},
		}); err != nil {
			t.Fatalf("round %d: reserve the earlier order: %v", round, err)
		}
		var settle func() error
		if round%2 == 0 {
			if err := s.FulfillLines(ctx, earlier, []FulfillLineQty{{OrderLineID: lineA, Quantity: 1}, {OrderLineID: lineB, Quantity: 1}}); err != nil {
				t.Fatalf("round %d: ship the earlier order: %v", round, err)
			}
			returnID := uuid.New()
			settle = func() error {
				return s.RestockReturn(ctx, earlier, returnID, []RestockLineQty{{OrderLineID: lineB, Quantity: 1}, {OrderLineID: lineA, Quantity: 1}})
			}
		} else {
			edited := cart.Cart{Lines: []cart.CartLine{
				{ID: lineB, ProductSku: "lock-b", Quantity: 2},
				{ID: lineA, ProductSku: "lock-a", Quantity: 2},
			}}
			settle = func() error {
				return s.tx.InTransaction(ctx, func(t2 *sql.Tx) error {
					return s.ReReserveForEditTx(ctx, t2, ch, earlier, edited)
				})
			}
		}
		var settleErr error
		done := make(chan struct{})
		go func() {
			defer close(done)
			settleErr = settle()
		}()
		_, errs := placeTogether(t, s, conn, togetherOrder{ch, []uuid.UUID{pidA, pidB}, 1})
		<-done
		if settleErr != nil || errs[0] != nil {
			t.Fatalf("round %d: return or edit = %v, placement = %v", round, settleErr, errs[0])
		}
	}
}
