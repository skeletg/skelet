package front

import (
	"slices"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr/errscan"
)

// The list is only worth keeping while every code on it is one the backend can still answer with: a code that was
// renamed or removed would leave each storefront holding a sentence nobody is ever shown, and the new code unworded
func TestShopperCodesAreDeclared(t *testing.T) {
	tree, err := errscan.Scan("../../internal", "../../lib", "../../graph")
	if err != nil {
		t.Fatal(err)
	}
	// code -> the classes it is declared with, wherever that is
	classes := map[string]map[string]bool{}
	for _, c := range tree.Codes {
		if c.Code == "" {
			continue
		}
		if classes[c.Code] == nil {
			classes[c.Code] = map[string]bool{}
		}
		classes[c.Code][c.Class] = true
	}
	if len(classes) < 500 {
		t.Fatalf("the scan found %d codes - it is not reading the tree it was pointed at", len(classes))
	}

	for _, code := range ShopperCodes() {
		declared := classes[code]
		if len(declared) == 0 {
			t.Errorf("%s is on the shopper list and nothing declares it - take it off the list, or put the code that replaced it on", code)
			continue
		}
		// A fault is answered with the general sentence and its reference, whatever its code: wording it would promise
		// the shopper a reason the storefront API never sends
		if len(declared) == 1 && declared["ClassInternal"] {
			t.Errorf("%s is on the shopper list and only ever answers as INTERNAL - a shopper is not shown a fault's code", code)
		}
	}
}

func TestShopperCodesAreSortedAndListedOnce(t *testing.T) {
	codes := ShopperCodes()
	if len(codes) == 0 {
		t.Fatal("the shopper list is empty")
	}
	if !slices.IsSorted(codes) {
		for i := 1; i < len(codes); i++ {
			if codes[i-1] > codes[i] {
				t.Errorf("%s comes before %s - the list is kept sorted, so two branches adding a code do not collide", codes[i-1], codes[i])
			}
		}
	}
	for i := 1; i < len(codes); i++ {
		if codes[i-1] == codes[i] {
			t.Errorf("%s is listed twice", codes[i])
		}
	}
}

// What a caller is handed is its own copy: the generator sorts and filters it, and must not reorder the list for the next reader
func TestShopperCodesReturnsACopy(t *testing.T) {
	a := ShopperCodes()
	a[0] = "CHANGED"
	if ShopperCodes()[0] == "CHANGED" {
		t.Fatal("ShopperCodes handed out the list itself")
	}
}
