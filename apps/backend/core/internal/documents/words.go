package documents

import "strings"

// The fixed words of a document in one language. The order's lines, the seller's details and the footers are data and print as stored; these are the headings and labels around them
type words struct {
	titles                         map[Kind]string
	order, generated               string // each takes one %s
	billTo, shipTo, poNumber       string
	sku, item, qty, unit, total    string
	subtotal, discount, shipping   string
	tax, grandTotal, includesTax   string
	giftCard, storeCredit          string
	amountDue                      string
	items, fees, adjustment, fee   string
	refunded                       string
	nothingCredited, uploadedFile  string
	memoNote                       string // the memo's number, then where the money went
	toPayment, asGiftCard, offline string
	date, dateTime                 string // time layouts - numeric where the month's name would need translating too
	decimalComma                   bool
}

var english = words{
	titles: map[Kind]string{KindInvoice: "INVOICE", KindPackingSlip: "PACKING SLIP", KindCreditMemo: "CREDIT MEMO"},
	order:  "Order %s", generated: "Generated %s",
	billTo: "BILL TO", shipTo: "SHIP TO", poNumber: "PO number",
	sku: "SKU", item: "Item", qty: "Qty", unit: "Unit", total: "Total",
	subtotal: "Subtotal", discount: "Discount", shipping: "Shipping",
	tax: "Tax", grandTotal: "Total", includesTax: "Includes tax",
	giftCard: "Gift card", storeCredit: "Store credit", amountDue: "Amount due",
	items: "Items", fees: "Fees", adjustment: "Adjustment", fee: "Fee", refunded: "Refunded",
	nothingCredited: "No items credited - this memo is an adjustment only.",
	uploadedFile:    "uploaded file",
	memoNote:        "Credit memo %s - %s.",
	toPayment:       "refunded to the original payment method",
	asGiftCard:      "issued as a gift card",
	offline:         "refunded outside the payment gateway",
	date:            "2 Jan 2006", dateTime: "2 Jan 2006 15:04 MST",
}

// By language, region dropped - de-AT prints in German. A language with no entry prints in English: add it here, or render the document from a plugin
var wordsByLanguage = map[string]words{
	"en": english,
	"de": {
		titles: map[Kind]string{KindInvoice: "RECHNUNG", KindPackingSlip: "LIEFERSCHEIN", KindCreditMemo: "GUTSCHRIFT"},
		order:  "Bestellung %s", generated: "Erstellt am %s",
		billTo: "RECHNUNGSADRESSE", shipTo: "LIEFERADRESSE", poNumber: "Kundenbestellnummer",
		sku: "Art.-Nr.", item: "Artikel", qty: "Menge", unit: "Einzelpreis", total: "Gesamt",
		subtotal: "Zwischensumme", discount: "Rabatt", shipping: "Versand",
		tax: "Steuer", grandTotal: "Gesamtbetrag", includesTax: "Enthaltene Steuer",
		giftCard: "Geschenkkarte", storeCredit: "Guthaben", amountDue: "Offener Betrag",
		items: "Artikel", fees: "Gebühren", adjustment: "Anpassung", fee: "Gebühr", refunded: "Erstattet",
		nothingCredited: "Keine Artikel gutgeschrieben - diese Gutschrift ist nur eine Anpassung.",
		uploadedFile:    "hochgeladene Datei",
		memoNote:        "Gutschrift %s - %s.",
		toPayment:       "auf die ursprüngliche Zahlungsart erstattet",
		asGiftCard:      "als Geschenkkarte ausgestellt",
		offline:         "außerhalb des Zahlungsanbieters erstattet",
		date:            "02.01.2006", dateTime: "02.01.2006 15:04 MST",
		decimalComma: true,
	},
}

func wordsFor(locale string) words {
	lang, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(locale)), "-")
	if w, ok := wordsByLanguage[lang]; ok {
		return w
	}
	return english
}
