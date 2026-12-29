package inventory

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func transferIDs(transfers []Transfer) []uuid.UUID {
	out := make([]uuid.UUID, len(transfers))
	for i, tr := range transfers {
		out[i] = tr.ID
	}
	return out
}

func sameIDs(got []uuid.UUID, want ...uuid.UUID) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// Three transfers between three locations of this test's own, so every filter is asserted against rows nothing else made
func TestTransfersListByStatusLocationAndNumberWithACountThatMatches(t *testing.T) {
	rig := newTransferRig(t, 10, 0)
	ctx := context.Background()
	a, b := rig.source, rig.destination
	c := seedSecondLocation(t, rig.conn, rig.item, 0)
	rig.owns(c)
	_, other := rig.secondProduct(5)

	create := func(source, destination uuid.UUID, status TransferStatus, lines ...TransferLineInput) Transfer {
		t.Helper()
		tr, err := rig.svc.CreateTransfer(ctx, CreateTransferInput{SourceLocationID: source, DestinationLocationID: destination, Lines: lines})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rig.conn.Exec(`UPDATE inventory_transfers SET status = $2 WHERE id = $1`, tr.ID, status); err != nil {
			t.Fatal(err)
		}
		return tr
	}
	first := create(a, b, TransferDraft, TransferLineInput{ProductID: rig.product, Quantity: 1}, TransferLineInput{ProductID: other, Quantity: 2})
	second := create(a, c, TransferInTransit, TransferLineInput{ProductID: rig.product, Quantity: 3})
	third := create(b, c, TransferReceived)

	for name, tc := range map[string]struct {
		search string
		filter TransferFilter
		want   []uuid.UUID // newest first
	}{
		"from a":                               {"", TransferFilter{SourceLocationIDs: []uuid.UUID{a}}, []uuid.UUID{second.ID, first.ID}},
		"to c":                                 {"", TransferFilter{DestinationLocationIDs: []uuid.UUID{c}}, []uuid.UUID{third.ID, second.ID}},
		"from a to c":                          {"", TransferFilter{SourceLocationIDs: []uuid.UUID{a}, DestinationLocationIDs: []uuid.UUID{c}}, []uuid.UUID{second.ID}},
		"from a, draft":                        {"", TransferFilter{SourceLocationIDs: []uuid.UUID{a}, Statuses: []TransferStatus{TransferDraft}}, []uuid.UUID{first.ID}},
		"to c, two statuses":                   {"", TransferFilter{DestinationLocationIDs: []uuid.UUID{c}, Statuses: []TransferStatus{TransferInTransit, TransferReceived}}, []uuid.UUID{third.ID, second.ID}},
		"from a or b":                          {"", TransferFilter{SourceLocationIDs: []uuid.UUID{a, b}}, []uuid.UUID{third.ID, second.ID, first.ID}},
		"from a or b, to b":                    {"", TransferFilter{SourceLocationIDs: []uuid.UUID{a, b}, DestinationLocationIDs: []uuid.UUID{b}}, []uuid.UUID{first.ID}},
		"to c, cancelled":                      {"", TransferFilter{DestinationLocationIDs: []uuid.UUID{c}, Statuses: []TransferStatus{TransferCancelled}}, nil},
		"by number":                            {second.Number, TransferFilter{}, []uuid.UUID{second.ID}},
		"by number, lowercase":                 {" tr-" + third.Number[3:] + " ", TransferFilter{}, []uuid.UUID{third.ID}},
		"number and a filter that excludes it": {first.Number, TransferFilter{SourceLocationIDs: []uuid.UUID{b}}, nil},
	} {
		page, err := rig.svc.ListTransfers(ctx, tc.search, tc.filter, 100, 0)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !sameIDs(transferIDs(page), tc.want...) {
			t.Errorf("%s: got %v, want %v", name, transferIDs(page), tc.want)
		}
		count, err := rig.svc.CountTransfers(ctx, tc.search, tc.filter)
		if err != nil {
			t.Fatalf("%s count: %v", name, err)
		}
		if count != int64(len(tc.want)) {
			t.Errorf("%s: count = %d, page has %d", name, count, len(tc.want))
		}
	}

	// The list carries each transfer's line count, and not its lines
	fromA, err := rig.svc.ListTransfers(ctx, "", TransferFilter{SourceLocationIDs: []uuid.UUID{a}}, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if fromA[0].LineCount != 1 || fromA[1].LineCount != 2 || fromA[0].Lines != nil || fromA[0].Status != TransferInTransit {
		t.Errorf("list rows = %+v, want 1 line in transit then 2 lines", fromA)
	}

	// Pages cut the same order, and the count does not move with the page
	for offset, want := range []uuid.UUID{second.ID, first.ID} {
		page, err := rig.svc.ListTransfers(ctx, "", TransferFilter{SourceLocationIDs: []uuid.UUID{a}}, 1, int32(offset))
		if err != nil {
			t.Fatal(err)
		}
		if !sameIDs(transferIDs(page), want) {
			t.Errorf("page at offset %d = %v, want %v", offset, transferIDs(page), want)
		}
	}
	if page, err := rig.svc.ListTransfers(ctx, "", TransferFilter{SourceLocationIDs: []uuid.UUID{a}}, 1, 2); err != nil || len(page) != 0 {
		t.Errorf("page past the end = %v, %v", transferIDs(page), err)
	}

	// With no filter at all the page and the count still agree, whatever else is in the table
	all, err := rig.svc.ListTransfers(ctx, "", TransferFilter{}, 500, 0)
	if err != nil {
		t.Fatal(err)
	}
	total, err := rig.svc.CountTransfers(ctx, "", TransferFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(all)) != total || total < 3 {
		t.Errorf("unfiltered: page %d, count %d", len(all), total)
	}

	if _, err := rig.svc.ListTransfers(ctx, "", TransferFilter{Statuses: []TransferStatus{"lost"}}, 10, 0); !errors.Is(err, ErrTransferWrongStatus) {
		t.Errorf("an unknown status: err = %v, want it refused", err)
	}
}
