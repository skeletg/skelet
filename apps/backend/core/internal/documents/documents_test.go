package documents

import (
	"bytes"
	"compress/zlib"
	"image"
	pngenc "image/png"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/order"
)

// fpdf deflates its content streams and writes each string as UTF-16BE inside a (...) Tj literal, so asserting on what a
// document actually SAYS means inflating the streams and decoding those literals - otherwise the tests could only
// check that some bytes came out
func pdfText(t *testing.T, raw []byte) string {
	t.Helper()
	var out strings.Builder
	rest := raw
	for {
		i := bytes.Index(rest, []byte("stream"))
		if i < 0 {
			break
		}
		body := rest[i+len("stream"):]
		body = bytes.TrimLeft(body, "\r\n")
		j := bytes.Index(body, []byte("endstream"))
		if j < 0 {
			break
		}
		if r, err := zlib.NewReader(bytes.NewReader(body[:j])); err == nil {
			if inflated, err := io.ReadAll(r); err == nil {
				for _, lit := range literals(inflated) {
					out.WriteString(utf16be(lit))
					out.WriteByte('\n')
				}
			}
			_ = r.Close()
		}
		rest = body[j:]
	}
	if out.Len() == 0 {
		t.Fatalf("no text could be decoded out of %d bytes of PDF", len(raw))
	}
	return out.String()
}

// The (...) string operands of a content stream, with the PDF escapes undone
func literals(stream []byte) [][]byte {
	var out [][]byte
	for i := 0; i < len(stream); i++ {
		if stream[i] != '(' {
			continue
		}
		var lit []byte
		for i++; i < len(stream) && stream[i] != ')'; i++ {
			if stream[i] == '\\' && i+1 < len(stream) {
				i++
				if stream[i] == 'r' {
					lit = append(lit, '\r')
					continue
				}
			}
			lit = append(lit, stream[i])
		}
		out = append(out, lit)
	}
	return out
}

func utf16be(b []byte) string {
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		units = append(units, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return string(utf16.Decode(units))
}

func str(s string) *string { return &s }

func testOrder() order.Order {
	return order.Order{
		ID:           uuid.New(),
		Number:       "ORD-1001",
		CurrencyCode: "USD",
		CreatedAt:    time.Date(2026, 8, 16, 10, 0, 0, 0, time.UTC),
		BillingAddress: order.OrderAddress{
			FirstName: "Ada", LastName: "Lovelace", Company: str("Analytical"),
			Street1: "1 Bridge St", City: "London", PostalCode: "E1 6AN", CountryCode: "GB",
		},
		ShippingAddress: order.OrderAddress{
			FirstName: "Grace", LastName: "Hopper",
			Street1: "9 Navy Yard", City: "Arlington", PostalCode: "22202", State: str("VA"), CountryCode: "US",
		},
		SubtotalAmount: 20000,
		DiscountAmount: 1500,
		ShippingAmount: 995,
		TaxAmount:      1650,
		GiftCardAmount: 500,
		TotalAmount:    21145, // 20000 - 1500 + 995 + 1650: the gift card pays part of it, it doesn't lower it
		Lines: []order.OrderLine{
			{ID: uuid.New(), ProductSku: "TEE-BLK-M", ProductName: "Classic T-Shirt", Quantity: 4, UnitPrice: 5000, TotalPrice: 20000,
				Options: []order.OrderLineOption{{ID: uuid.New(), OptionTitle: "Mounting", ValueLabel: "Yes"}}},
		},
	}
}

func testStore() StoreInfo {
	return StoreInfo{Name: "Skelet Apparel", Lines: []string{"1 Depot Way", "VAT GB123456789"}}
}

func TestRenderProducesAValidPDFForEveryKind(t *testing.T) {
	o, store := testOrder(), testStore()
	memo := &order.CreditMemo{Number: "CM-1", CreatedAt: o.CreatedAt, TotalCents: 5000}

	for kind, m := range map[Kind]*order.CreditMemo{
		KindInvoice:     nil,
		KindPackingSlip: nil,
		KindCreditMemo:  memo,
	} {
		got, err := Render(Input{Kind: kind, Order: o, Store: store, Memo: m, Decimals: 2})
		if err != nil {
			t.Errorf("Render(%s) = %v", kind, err)
			continue
		}
		if !bytes.HasPrefix(got, []byte("%PDF-")) {
			t.Errorf("Render(%s) did not produce a PDF header", kind)
		}
		if len(got) < 500 {
			t.Errorf("Render(%s) produced only %d bytes, want a real document", kind, len(got))
		}
	}
}

// The memo carries the numbers - rendering a credit memo without one would silently fall back to the
// order's own totals and print a full refund for a partial one
func TestCreditMemoWithoutAMemoIsRefused(t *testing.T) {
	if _, err := Render(Input{Kind: KindCreditMemo, Order: testOrder(), Store: testStore(), Memo: nil, Decimals: 2}); err == nil {
		t.Error("Render(credit_memo, nil memo) = nil, want an error")
	}
	// the other kinds neither need nor read one
	for _, kind := range []Kind{KindInvoice, KindPackingSlip} {
		if _, err := Render(Input{Kind: kind, Order: testOrder(), Store: testStore(), Memo: nil, Decimals: 2}); err != nil {
			t.Errorf("Render(%s) with no memo = %v, want nil", kind, err)
		}
	}
}

func TestInvoiceCarriesTheLetterheadOrderAndMoney(t *testing.T) {
	text := pdfText(t, mustRender(t, KindInvoice, testOrder(), testStore(), nil))

	for _, want := range []string{
		"INVOICE", "Skelet Apparel", "VAT GB123456789",
		"ORD-1001", "TEE-BLK-M", "Classic T-Shirt",
		"Subtotal", "Discount", "Shipping", "Tax", "Gift card", "Total", "Amount due",
		"USD 200.00", // subtotal
		"USD 211.45", // total
		"USD -5.00",  // gift card
		"USD 206.45", // amount due
		"Thank you for your order",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the invoice does not mention %q", want)
		}
	}
}

// The picker in the warehouse works off this document, so prices must not be on it - a customer
// opening the box would otherwise see the price paid, and gift orders leak
func TestPackingSlipShowsNoPrices(t *testing.T) {
	text := pdfText(t, mustRender(t, KindPackingSlip, testOrder(), testStore(), nil))

	for _, want := range []string{"PACKING SLIP", "TEE-BLK-M", "Classic T-Shirt", "Qty"} {
		if !strings.Contains(text, want) {
			t.Errorf("the packing slip does not mention %q", want)
		}
	}
	for _, unwanted := range []string{"USD", "Subtotal", "Total", "Tax", "Discount", "Unit", "Gift card"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("the packing slip leaks %q, want no money on a warehouse document", unwanted)
		}
	}
	if !strings.Contains(text, "Contents checked by") {
		t.Error("the packing slip is missing its check-off footer")
	}
}

// The slip ships the parcel, so it carries the SHIP TO address and drops the billing one entirely
func TestPackingSlipUsesTheShippingAddressOnly(t *testing.T) {
	text := pdfText(t, mustRender(t, KindPackingSlip, testOrder(), testStore(), nil))

	if !strings.Contains(text, "Grace Hopper") || !strings.Contains(text, "9 Navy Yard") {
		t.Error("the packing slip does not carry the shipping recipient")
	}
	if strings.Contains(text, "Ada Lovelace") || strings.Contains(text, "1 Bridge St") {
		t.Error("the packing slip carries the billing address, want only the shipping one")
	}
	if strings.Contains(text, "BILL TO") {
		t.Error("the packing slip renders a BILL TO block")
	}
}

func TestInvoiceCarriesBothAddresses(t *testing.T) {
	text := pdfText(t, mustRender(t, KindInvoice, testOrder(), testStore(), nil))
	for _, want := range []string{"BILL TO", "SHIP TO", "Ada Lovelace", "Analytical", "Grace Hopper", "Arlington 22202, VA"} {
		if !strings.Contains(text, want) {
			t.Errorf("the invoice does not carry %q", want)
		}
	}
}

// Custom-option picks are what the picker needs to pull the right variant, and they belong on both
// the slip and the invoice
func TestLineOptionsAreRendered(t *testing.T) {
	for _, kind := range []Kind{KindInvoice, KindPackingSlip} {
		text := pdfText(t, mustRender(t, kind, testOrder(), testStore(), nil))
		if !strings.Contains(text, "Mounting") || !strings.Contains(text, "Yes") {
			t.Errorf("%s does not render the line's custom option", kind)
		}
	}
}

// An option with no label falls back to the typed value, then to the uploaded file - a blank one is
// skipped rather than printed as an empty bullet
func TestLineOptionValueFallbacks(t *testing.T) {
	o := testOrder()
	o.Lines[0].Options = []order.OrderLineOption{
		{ID: uuid.New(), OptionTitle: "Engraving", TextValue: "For Grace"},
		{ID: uuid.New(), OptionTitle: "Artwork", FileURL: "https://cdn.invalid/art.png"},
		{ID: uuid.New(), OptionTitle: "Blank"},
	}
	text := pdfText(t, mustRender(t, KindPackingSlip, o, testStore(), nil))

	if !strings.Contains(text, "For Grace") {
		t.Error("an option with only a text value did not render it")
	}
	if !strings.Contains(text, "uploaded file") {
		t.Error("an option with only a file did not render the upload")
	}
	if strings.Contains(text, "Blank") {
		t.Error("an option with no value at all was rendered, want it skipped")
	}
}

// This is the documented fix: a memo prints ITS OWN lines and quantities, so a partial refund can't
// come out reading like a full one
func TestCreditMemoRendersTheMemosOwnLinesNotTheOrders(t *testing.T) {
	o := testOrder()
	o.Lines = append(o.Lines, order.OrderLine{
		ID: uuid.New(), ProductSku: "WIPER-A", ProductName: "Wiper Blade", Quantity: 2, UnitPrice: 1500, TotalPrice: 3000,
	})
	memo := &order.CreditMemo{
		Number: "CM-1001", CreatedAt: o.CreatedAt,
		Lines: []order.CreditMemoLine{
			{OrderLineID: o.Lines[0].ID, Quantity: 1, UnitCents: 5000, TotalCents: 5000}, // 1 of the 4 shirts
		},
		LinesTotalCents: 5000,
		TotalCents:      5000,
	}

	text := pdfText(t, mustRender(t, KindCreditMemo, o, testStore(), memo))

	if !strings.Contains(text, "CREDIT MEMO") || !strings.Contains(text, "CM-1001") {
		t.Error("the memo does not carry its own number")
	}
	if !strings.Contains(text, "TEE-BLK-M") {
		t.Error("the credited line is missing")
	}
	if strings.Contains(text, "WIPER-A") {
		t.Error("an order line the memo never credited was rendered, which is exactly the full-refund-looking document this guards against")
	}
	if !strings.Contains(text, "USD 50.00") {
		t.Error("the memo's own line total is missing")
	}
	if strings.Contains(text, "USD 206.45") {
		t.Error("the order's total appears on the memo, want only the memo's own arithmetic")
	}
	if !strings.Contains(text, "Refunded") {
		t.Error("the memo is missing its Refunded total row")
	}
}

// An adjustment-only memo has no lines at all, and an empty table would read as a rendering failure
func TestCreditMemoWithNoLinesSaysSo(t *testing.T) {
	memo := &order.CreditMemo{
		Number: "CM-1002", CreatedAt: testOrder().CreatedAt,
		AdjustmentRefundCents: 2500, TotalCents: 2500,
	}
	text := pdfText(t, mustRender(t, KindCreditMemo, testOrder(), testStore(), memo))

	if !strings.Contains(text, "No items credited") {
		t.Error("an adjustment-only memo does not explain its empty line table")
	}
	if !strings.Contains(text, "Adjustment") || !strings.Contains(text, "USD 25.00") {
		t.Error("the adjustment amount is missing from the totals")
	}
}

// A fee reduces what the customer gets back, so it has to print as a negative
func TestCreditMemoRendersAFeeAsADeduction(t *testing.T) {
	memo := &order.CreditMemo{
		Number: "CM-1003", CreatedAt: testOrder().CreatedAt,
		LinesTotalCents: 5000, AdjustmentFeeCents: 750, TotalCents: 4250,
	}
	text := pdfText(t, mustRender(t, KindCreditMemo, testOrder(), testStore(), memo))

	if !strings.Contains(text, "Fee") {
		t.Error("the fee row is missing")
	}
	if !strings.Contains(text, "USD -7.50") {
		t.Errorf("the fee did not render as a deduction, want %q in:\n%s", "USD -7.50", text)
	}
	if !strings.Contains(text, "USD 42.50") {
		t.Error("the net refunded total is missing")
	}
}

// Where the money went is the first thing a customer asks, so the footer has to name it
func TestCreditMemoFooterNamesTheRefundDestination(t *testing.T) {
	base := order.CreditMemo{Number: "CM-1004", CreatedAt: testOrder().CreatedAt, TotalCents: 1000}

	gift := base
	gift.RefundTarget = order.RefundTargetGiftCard
	if text := pdfText(t, mustRender(t, KindCreditMemo, testOrder(), testStore(), &gift)); !strings.Contains(text, "issued as a gift card") {
		t.Error("a gift-card refund does not say so")
	}

	offline := base
	offline.Offline = true
	if text := pdfText(t, mustRender(t, KindCreditMemo, testOrder(), testStore(), &offline)); !strings.Contains(text, "outside the payment gateway") {
		t.Error("an offline refund does not say so")
	}

	gateway := base
	gateway.Reason = "Damaged on arrival"
	text := pdfText(t, mustRender(t, KindCreditMemo, testOrder(), testStore(), &gateway))
	if !strings.Contains(text, "original payment method") {
		t.Error("a gateway refund does not name the destination")
	}
	if !strings.Contains(text, "Damaged on arrival") {
		t.Error("the refund reason is missing from the memo")
	}
}

// Money is stored in minor units, so a currency mix-up or an off-by-100 shows up here first
func TestMoneyFormattingIsMinorUnits(t *testing.T) {
	o := testOrder()
	o.CurrencyCode = "EUR"
	o.SubtotalAmount = 1
	o.DiscountAmount = 0
	o.ShippingAmount = 0
	o.TaxAmount = 0
	o.GiftCardAmount = 0
	o.TotalAmount = 123456789
	o.Lines = []order.OrderLine{{ID: uuid.New(), ProductSku: "S", ProductName: "N", Quantity: 1, UnitPrice: 1, TotalPrice: 1}}

	text := pdfText(t, mustRender(t, KindInvoice, o, testStore(), nil))
	if !strings.Contains(text, "EUR 0.01") {
		t.Error("one cent did not render as 0.01")
	}
	if !strings.Contains(text, "EUR 1234567.89") {
		t.Error("a large total did not render in major units")
	}
	if strings.Contains(text, "USD") {
		t.Error("the document hardcodes USD somewhere, want the order's currency")
	}
}

// A zero discount or gift card must not print a row - "Discount USD 0.00" reads as a failed promo
func TestZeroValuedSummaryRowsAreOmitted(t *testing.T) {
	o := testOrder()
	o.DiscountAmount = 0
	o.GiftCardAmount = 0

	text := pdfText(t, mustRender(t, KindInvoice, o, testStore(), nil))
	if strings.Contains(text, "Discount") {
		t.Error("a zero discount rendered a row")
	}
	if strings.Contains(text, "Gift card") {
		t.Error("a zero gift card rendered a row")
	}
	// shipping and tax always print, even at zero, because their absence is meaningful
	for _, want := range []string{"Shipping", "Tax", "Subtotal", "Total"} {
		if !strings.Contains(text, want) {
			t.Errorf("the summary is missing %q", want)
		}
	}
}

// Fractional quantities are real for weight-priced goods, and trailing zeros would read as noise
func TestQuantityFormattingTrimsTrailingZeros(t *testing.T) {
	o := testOrder()
	o.Lines = []order.OrderLine{
		{ID: uuid.New(), ProductSku: "WHOLE", ProductName: "Whole", Quantity: 4, UnitPrice: 100, TotalPrice: 400},
		{ID: uuid.New(), ProductSku: "PART", ProductName: "Part", Quantity: 1.5, UnitPrice: 100, TotalPrice: 150},
	}
	text := pdfText(t, mustRender(t, KindPackingSlip, o, testStore(), nil))

	if strings.Contains(text, "4.0000") || strings.Contains(text, "1.5000") {
		t.Errorf("quantities kept their trailing zeros in:\n%s", text)
	}
	if !strings.Contains(text, "1.5") {
		t.Error("a fractional quantity did not render")
	}
}

// An order with no lines still has to produce a document rather than fail the download
func TestRenderHandlesAnEmptyOrder(t *testing.T) {
	o := order.Order{Number: "ORD-EMPTY", CurrencyCode: "USD", CreatedAt: time.Now()}
	for _, kind := range []Kind{KindInvoice, KindPackingSlip} {
		got, err := Render(Input{Kind: kind, Order: o, Store: StoreInfo{Name: "Store"}, Memo: nil, Decimals: 2})
		if err != nil {
			t.Errorf("Render(%s) on an empty order = %v, want a document", kind, err)
			continue
		}
		if !bytes.HasPrefix(got, []byte("%PDF-")) {
			t.Errorf("Render(%s) on an empty order did not produce a PDF", kind)
		}
	}
}

func mustRender(t *testing.T, kind Kind, o order.Order, store StoreInfo, memo *order.CreditMemo) []byte {
	t.Helper()
	got, err := Render(Input{Kind: kind, Order: o, Store: store, Memo: memo, Decimals: 2, Footer: defaultFooters[kind]})
	if err != nil {
		t.Fatalf("Render(%s): %v", kind, err)
	}
	return got
}

func render(t *testing.T, in Input) string {
	t.Helper()
	if in.Store.Name == "" {
		in.Store = testStore()
	}
	return pdfText(t, mustRenderInput(t, in))
}

func mustRenderInput(t *testing.T, in Input) []byte {
	t.Helper()
	got, err := Render(in)
	if err != nil {
		t.Fatalf("Render(%s): %v", in.Kind, err)
	}
	return got
}

// The rows have to add up on paper: the total, then what tenders paid of it, then what the card was asked for
func TestTendersPayTheTotalRatherThanLowerIt(t *testing.T) {
	o := testOrder()
	o.StoreCreditAmount = 1000
	text := render(t, Input{Kind: KindInvoice, Order: o, Decimals: 2})
	for _, want := range []string{"Total\nUSD 211.45", "Gift card\nUSD -5.00", "Store credit\nUSD -10.00", "Amount due\nUSD 196.45"} {
		if !strings.Contains(text, want) {
			t.Errorf("the invoice does not carry %q", strings.ReplaceAll(want, "\n", " "))
		}
	}
	o.GiftCardAmount, o.StoreCreditAmount = 0, 0
	if text := render(t, Input{Kind: KindInvoice, Order: o, Decimals: 2}); strings.Contains(text, "Amount due") {
		t.Error("an order paid by its payment method alone repeats its total as an amount due")
	}
}

// On a tax-inclusive channel the total already holds the tax - adding a Tax row above it reads as charged twice
func TestTaxInclusivePricesShowTheTaxAsAPortion(t *testing.T) {
	o := testOrder()
	o.TotalAmount = o.SubtotalAmount - o.DiscountAmount + o.ShippingAmount
	text := render(t, Input{Kind: KindInvoice, Order: o, Decimals: 2, TaxInclusive: true})
	if strings.Contains(text, "Tax\n") || !strings.Contains(text, "Includes tax\nUSD 16.50") {
		t.Errorf("a tax-inclusive invoice should print the tax as included, got:\n%s", text)
	}
}

func TestAmountsUseTheCurrencysDecimals(t *testing.T) {
	o := testOrder()
	o.CurrencyCode, o.SubtotalAmount = "JPY", 5000
	if text := render(t, Input{Kind: KindInvoice, Order: o, Decimals: 0}); !strings.Contains(text, "JPY 5000\n") {
		t.Errorf("a yen subtotal was not printed whole:\n%s", text)
	}
	o.CurrencyCode, o.SubtotalAmount = "KWD", 1234
	if text := render(t, Input{Kind: KindInvoice, Order: o, Decimals: 3}); !strings.Contains(text, "KWD 1.234\n") {
		t.Errorf("a dinar subtotal lost its third decimal:\n%s", text)
	}
}

// The core PDF fonts stop at Windows-1252, which printed every ł, ř and Cyrillic letter as mojibake
func TestNamesOutsideLatin1Survive(t *testing.T) {
	o := testOrder()
	o.BillingAddress.FirstName, o.BillingAddress.LastName = "Łukasz", "Dvořák"
	o.ShippingAddress.City = "София"
	text := render(t, Input{Kind: KindInvoice, Order: o, Decimals: 2})
	for _, want := range []string{"Łukasz Dvořák", "София"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q did not survive rendering", want)
		}
	}
}

// A cell never wraps, so a long name ran across the price columns - it has to stop at its own column
func TestALongNameIsCutToItsColumn(t *testing.T) {
	o := testOrder()
	long := strings.Repeat("Extra-long heavyweight brushed cotton hoodie ", 4)
	o.Lines[0].ProductName = long
	text := render(t, Input{Kind: KindInvoice, Order: o, Decimals: 2})
	if strings.Contains(text, long) || !strings.Contains(text, "…") {
		t.Error("a name wider than its column was printed whole")
	}
	if !strings.Contains(text, "USD 200.00") {
		t.Error("the line's price went missing next to a long name")
	}
}

func TestTheChannelsTextAndTheBuyersCountryNote(t *testing.T) {
	o := testOrder()
	o.BusinessIDs = []order.BusinessID{{Key: "vat", Label: "VAT number", Value: "GB987654321"}}
	o.PONumber = "PO-77"
	in := Input{Kind: KindInvoice, Order: o, Store: testStore(), Decimals: 2,
		Footer: "Payable within 14 days.\nIBAN DE89 3704 0044 0532 0130 00", Note: "Reverse charge: the buyer accounts for the VAT."}
	invoice := pdfText(t, mustRenderInput(t, in))
	for _, want := range []string{"VAT number: GB987654321", "PO number: PO-77", "Payable within 14 days.", "IBAN DE89", "Reverse charge"} {
		if !strings.Contains(invoice, want) {
			t.Errorf("the invoice does not mention %q", want)
		}
	}
	in.Kind, in.Footer = KindPackingSlip, "Packed with care."
	slip := pdfText(t, mustRenderInput(t, in))
	if !strings.Contains(slip, "Packed with care.") || strings.Contains(slip, "Reverse charge") || strings.Contains(slip, "GB987654321") {
		t.Errorf("the slip should carry its own footer and none of the invoice's tax text:\n%s", slip)
	}
}

func TestALogoPrintsAndAnSVGIsLeftOff(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1600, 400))
	var png bytes.Buffer
	if err := pngenc.Encode(&png, img); err != nil {
		t.Fatal(err)
	}
	store := testStore()
	store.Logo = png.Bytes()
	if raw := mustRender(t, KindInvoice, testOrder(), store, nil); !bytes.Contains(raw, []byte("/Subtype /Image")) {
		t.Error("the logo isn't in the invoice")
	}
	store.Logo = []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
	if raw := mustRender(t, KindInvoice, testOrder(), store, nil); bytes.Contains(raw, []byte("/Subtype /Image")) {
		t.Error("an SVG logo was embedded")
	}
}

// A document prints in the language its order was placed in: the headings, the labels, the dates and the decimal mark. The buyer of a German order used to get an English invoice
func TestDocumentsPrintInTheOrdersLanguage(t *testing.T) {
	text := render(t, Input{Kind: KindInvoice, Order: testOrder(), Decimals: 2, Locale: "de"})
	// the order is in dollars - the language moves the decimal mark, never the currency
	for _, want := range []string{"RECHNUNG", "RECHNUNGSADRESSE", "LIEFERADRESSE", "Zwischensumme", "Gesamtbetrag", "Offener Betrag", "Bestellung ORD-1001", "USD 200,00"} {
		if !strings.Contains(text, want) {
			t.Errorf("a de invoice does not say %q", want)
		}
	}
	for _, unwanted := range []string{"INVOICE", "BILL TO", "Subtotal", "Amount due", "USD 200.00"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("a de invoice still says %q", unwanted)
		}
	}
	if slip := render(t, Input{Kind: KindPackingSlip, Order: testOrder(), Decimals: 2, Locale: "de"}); !strings.Contains(slip, "LIEFERSCHEIN") || !strings.Contains(slip, "Menge") {
		t.Error("a de packing slip is not in German")
	}
	memo := &order.CreditMemo{Number: "CM-1", TotalCents: 500, CreatedAt: time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)}
	if text := render(t, Input{Kind: KindCreditMemo, Order: testOrder(), Memo: memo, Decimals: 2, Locale: "de"}); !strings.Contains(text, "GUTSCHRIFT") || !strings.Contains(text, "09.03.2026") || !strings.Contains(text, "auf die ursprüngliche Zahlungsart erstattet") {
		t.Errorf("a de credit memo is not in German: %s", text)
	}
}

// A regional variant prints in its language, and a language with no wording here prints in English rather than half of each
func TestDocumentLanguageFallsBack(t *testing.T) {
	if text := render(t, Input{Kind: KindInvoice, Order: testOrder(), Decimals: 2, Locale: "de-AT"}); !strings.Contains(text, "RECHNUNG") {
		t.Error("de-AT did not print in German")
	}
	for _, loc := range []string{"", "ja", "EN"} {
		if text := render(t, Input{Kind: KindInvoice, Order: testOrder(), Decimals: 2, Locale: loc}); !strings.Contains(text, "INVOICE") || !strings.Contains(text, "Subtotal") {
			t.Errorf("locale %q did not print in English", loc)
		}
	}
}

// Every language carries every word - an empty label would print a blank heading on a legal document
func TestEveryDocumentLanguageIsComplete(t *testing.T) {
	for lang, w := range wordsByLanguage {
		for name, s := range map[string]string{
			"order": w.order, "generated": w.generated, "billTo": w.billTo, "shipTo": w.shipTo, "poNumber": w.poNumber,
			"sku": w.sku, "item": w.item, "qty": w.qty, "unit": w.unit, "total": w.total,
			"subtotal": w.subtotal, "discount": w.discount, "shipping": w.shipping, "tax": w.tax, "grandTotal": w.grandTotal,
			"includesTax": w.includesTax, "giftCard": w.giftCard, "storeCredit": w.storeCredit, "amountDue": w.amountDue,
			"items": w.items, "fees": w.fees, "adjustment": w.adjustment, "fee": w.fee, "refunded": w.refunded,
			"nothingCredited": w.nothingCredited, "uploadedFile": w.uploadedFile, "memoNote": w.memoNote,
			"toPayment": w.toPayment, "asGiftCard": w.asGiftCard, "offline": w.offline, "date": w.date, "dateTime": w.dateTime,
			"invoice": w.titles[KindInvoice], "packingSlip": w.titles[KindPackingSlip], "creditMemo": w.titles[KindCreditMemo],
		} {
			if s == "" {
				t.Errorf("%s has no %s", lang, name)
			}
		}
		if strings.Count(w.order, "%s") != 1 || strings.Count(w.generated, "%s") != 1 || strings.Count(w.memoNote, "%s") != 2 {
			t.Errorf("%s: order and generated take one %%s each, memoNote two", lang)
		}
	}
}
