package inventory

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// The checkout shows where a line would ship from before anything is reserved, and an inactive location ships nothing - naming it promised a package the allocation would never make
func TestPlanOriginsLeavesOutAnInactiveLocation(t *testing.T) {
	item := tracked(false)
	locA, locB := loc("a"), loc("b")
	locA.IsActive = false
	levels := []Level{
		{InventoryItemID: item.ID, LocationID: locA.ID, Quantity: 10},
		{InventoryItemID: item.ID, LocationID: locB.ID, Quantity: 10},
	}
	lineID := uuid.New()
	lines := []OriginLine{{LineID: lineID, ProductID: item.ProductID, Quantity: 1}}

	got, err := salableSvc(fakeSalableRepo{item: item, locations: []Location{locA, locB}, levels: levels}).PlanOrigins(context.Background(), uuid.New(), lines)
	if err != nil {
		t.Fatalf("PlanOrigins: %v", err)
	}
	if got[lineID].ID != locB.ID {
		t.Errorf("origin = %q, want the active location %q", got[lineID].Slug, locB.Slug)
	}

	locB.IsActive = false
	got, err = salableSvc(fakeSalableRepo{item: item, locations: []Location{locA, locB}, levels: levels}).PlanOrigins(context.Background(), uuid.New(), lines)
	if err != nil {
		t.Fatalf("PlanOrigins: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("origins with no active location = %+v, want none", got)
	}
}
