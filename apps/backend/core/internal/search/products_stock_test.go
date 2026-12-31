package search

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fakeStock struct {
	salable       float64
	backorderable bool
	err           error
}

func (f fakeStock) StockByProductIDs(_ context.Context, ids []uuid.UUID, _ uuid.UUID) (map[uuid.UUID]float64, map[uuid.UUID]bool, error) {
	if f.err != nil {
		return nil, nil, f.err
	}
	return map[uuid.UUID]float64{ids[0]: f.salable}, map[uuid.UUID]bool{ids[0]: f.backorderable}, nil
}

// The flag listings filter on has to agree with the product page: a backorderable product at zero takes orders, so hiding it from "in stock" hid something buyable - and an oversold one that can't be ordered is out, where its negative figure used to index as in stock
func TestProductInStockAgreesWithTheProductPage(t *testing.T) {
	for name, tc := range map[string]struct {
		stock fakeStock
		want  bool
	}{
		"no inventory item is always in stock":   {fakeStock{salable: -1}, true},
		"units left":                             {fakeStock{salable: 3}, true},
		"none left":                              {fakeStock{salable: 0}, false},
		"none left but backorderable":            {fakeStock{salable: 0, backorderable: true}, true},
		"an inventory blip degrades to in stock": {fakeStock{err: errors.New("down")}, true},
		"units left on a backorderable product":  {fakeStock{salable: 2, backorderable: true}, true},
	} {
		t.Run(name, func(t *testing.T) {
			i := &ProductIndexer{inventory: tc.stock}
			if got := i.productInStock(context.Background(), uuid.New(), uuid.New()); got != tc.want {
				t.Errorf("productInStock = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestProductInStockWithoutAnInventorySource(t *testing.T) {
	if !(&ProductIndexer{}).productInStock(context.Background(), uuid.New(), uuid.New()) {
		t.Error("with no inventory wired every product is in stock")
	}
}
