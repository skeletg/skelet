package e2e

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/integration"
	"github.com/skeletg/skelet/apps/backend/core/internal/order"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
)

const companyReviewFormQuery = `query { companyReviewForm(%s) { canWrite refusal subject aspects { id label isRequired } existing { id status rating editable orderNumber } } }`

const companyReviewPublicQuery = `query {
	companyReviewSummary { enabled subject count average distribution aspects { aspect { label } average count } }
	companyReviews { total items { rating comment locale authorName verifiedBuyer reply aspectRatings { aspect { label } rating } } }
}`

func (h *harness) companyReviewForm(t *testing.T, ts *httptest.Server, f *store, token, args string) map[string]any {
	t.Helper()
	var headers []map[string]string
	if token != "" {
		headers = append(headers, map[string]string{"Authorization": "Bearer " + token})
	}
	data, errs := h.gqlPostErrors(t, ts, f.Channel.ID.String(), fmt.Sprintf(companyReviewFormQuery, args), headers...)
	if len(errs) > 0 {
		t.Fatalf("companyReviewForm(%s): %v", args, errs)
	}
	form, _ := data["companyReviewForm"].(map[string]any)
	return form
}

// submitCompanyReview answers the review as its author sees it, or the code it was refused with
func (h *harness) submitCompanyReview(t *testing.T, ts *httptest.Server, f *store, token, input string) (map[string]any, string) {
	t.Helper()
	var headers []map[string]string
	if token != "" {
		headers = append(headers, map[string]string{"Authorization": "Bearer " + token})
	}
	data, errs := h.gqlPostErrors(t, ts, f.Channel.ID.String(),
		fmt.Sprintf(`mutation { submitCompanyReview(input: {%s}) { id status rating orderNumber editable aspectRatings { rating } } }`, input), headers...)
	if len(errs) > 0 {
		code, _ := errs[0].Extensions["code"].(string)
		return nil, code
	}
	rev, _ := data["submitCompanyReview"].(map[string]any)
	return rev, ""
}

// Scenario: a channel asks its buyers about their orders. A customer and a guest each review a fulfilled order, an
// integration's token approves and answers them through the admin API, and the storefront then shows the rating
func TestCompanyReviewsFromOrderToStorefront(t *testing.T) {
	h := newHarness(t)
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	f := h.NewStore(t, 10, 2000)
	chID := f.Channel.ID.String()

	// Off until the channel turns it on
	if form := h.companyReviewForm(t, ts, f, "", `orderId: "`+uuid.NewString()+`", guestEmail: "x@e2e.test"`); form["canWrite"] != false || form["refusal"] != "COMPANY_REVIEWS_DISABLED" {
		t.Fatalf("form before the channel turns reviews on = %v, want the disabled refusal", form)
	}
	if _, err := h.D.Config.Set(h.Ctx, "reviews/company/enabled", "true", config.Scope{Kind: config.ScopeChannel, ChannelID: &f.Channel.ID}); err != nil {
		t.Fatalf("enable company reviews: %v", err)
	}

	bot, err := h.D.Integration.Create(h.Ctx, integration.CreateIntegrationInput{
		Name: "e2e company review bot", Permissions: []string{"reviews.view", "reviews.moderate", "reviews.manage"}, ChannelID: &f.Channel.ID,
	})
	if err != nil {
		t.Fatalf("create integration: %v", err)
	}
	defer func() { _ = h.D.Integration.Delete(h.Ctx, bot.Integration.ID) }()
	tok := bot.RawToken

	// The channel asks about delivery beside the overall rating
	data, errs := h.adminGqlPost(t, ts, tok, fmt.Sprintf(
		`mutation { saveCompanyReviewAspects(channelId: %q, aspects: [{labels: [{locale: "en", label: "Delivery"}], isRequired: true, retired: false}]) { id label isRequired ratingCount } }`, chID))
	if len(errs) > 0 {
		t.Fatalf("save aspects as a token: %v", errs)
	}
	saved, _ := data["saveCompanyReviewAspects"].([]any)
	if len(saved) != 1 {
		t.Fatalf("saved aspects = %v, want the one", data)
	}
	aspectID, _ := saved[0].(map[string]any)["id"].(string)

	// A customer's order: not reviewable until it has been fulfilled
	buyer, email, token := h.registeredBuyer(t, f)
	mine := h.placeUnpaidFor(t, f, buyer, email, 1)
	h.Settle(t)
	orderArg := fmt.Sprintf(`orderId: %q`, mine.ID)
	if form := h.companyReviewForm(t, ts, f, token, orderArg); form["canWrite"] != false || form["refusal"] != "COMPANY_REVIEW_ORDER_NOT_ELIGIBLE" {
		t.Errorf("form for an unfulfilled order = %v, want it refused as not eligible", form)
	}
	if _, code := h.submitCompanyReview(t, ts, f, token, orderArg+`, rating: 5`); code != "COMPANY_REVIEW_ORDER_NOT_ELIGIBLE" {
		t.Errorf("reviewing an unfulfilled order: code = %q, want COMPANY_REVIEW_ORDER_NOT_ELIGIBLE", code)
	}
	h.shipEverything(t, mine.ID)

	form := h.companyReviewForm(t, ts, f, token, orderArg)
	aspects, _ := form["aspects"].([]any)
	if form["canWrite"] != true || form["subject"] != "ORDER" || form["existing"] != nil || len(aspects) != 1 || aspects[0].(map[string]any)["label"] != "Delivery" {
		t.Fatalf("form for the fulfilled order = %v, want it open with the Delivery aspect", form)
	}
	if _, code := h.submitCompanyReview(t, ts, f, token, orderArg+`, rating: 5, comment: "Fast"`); code != "COMPANY_REVIEW_ASPECT_REQUIRED" {
		t.Errorf("leaving out the required aspect: code = %q, want COMPANY_REVIEW_ASPECT_REQUIRED", code)
	}
	rated := fmt.Sprintf(`, aspectRatings: [{aspectId: %q, rating: 4}]`, aspectID)
	rev, code := h.submitCompanyReview(t, ts, f, token, orderArg+`, rating: 5, comment: "Fast and friendly"`+rated)
	if code != "" {
		t.Fatalf("the customer's review was refused: %s", code)
	}
	if rev["status"] != "PENDING" || rev["rating"] != float64(5) || rev["orderNumber"] != mine.Number || rev["editable"] != true {
		t.Errorf("the customer's review = %v, want it pending on order %s", rev, mine.Number)
	}
	customerReview, _ := rev["id"].(string)

	// Somebody else's order is nobody's to review
	other, _, otherToken := h.registeredBuyer(t, f)
	_ = other
	if _, code := h.submitCompanyReview(t, ts, f, otherToken, orderArg+`, rating: 1`+rated); code != "COMPANY_REVIEW_ORDER_NOT_ELIGIBLE" {
		t.Errorf("another customer reviewing this order: code = %q, want COMPANY_REVIEW_ORDER_NOT_ELIGIBLE", code)
	}

	// A guest proves their order with the address it was placed under
	guestEmail := "guest-" + uuid.NewString()[:8] + "@e2e.test"
	guestOrder, err := h.TryPlace(t, f.Channel, h.NewGuestCart(t, f, 1), func(in *order.PlaceOrderInput) {
		in.Email = guestEmail
		in.BillingAddress.FirstName, in.BillingAddress.LastName = "Ana", "Petrovic"
	})
	if err != nil {
		t.Fatalf("place guest order: %v", err)
	}
	h.shipEverything(t, guestOrder.ID)
	guestArg := fmt.Sprintf(`orderId: %q, guestEmail: %q`, guestOrder.ID, guestEmail)
	if _, code := h.submitCompanyReview(t, ts, f, "", fmt.Sprintf(`orderId: %q, guestEmail: "someone-else@e2e.test", rating: 1`, guestOrder.ID)+rated); code != "COMPANY_REVIEW_ORDER_NOT_ELIGIBLE" {
		t.Errorf("a guest with the wrong address: code = %q, want COMPANY_REVIEW_ORDER_NOT_ELIGIBLE", code)
	}
	guestRev, code := h.submitCompanyReview(t, ts, f, "", guestArg+`, rating: 3, comment: "Late, but it arrived"`+fmt.Sprintf(`, aspectRatings: [{aspectId: %q, rating: 2}]`, aspectID))
	if code != "" || guestRev["status"] != "PENDING" || guestRev["orderNumber"] != guestOrder.Number {
		t.Fatalf("the guest's review = %v (%s), want it pending on order %s", guestRev, code, guestOrder.Number)
	}
	guestReview, _ := guestRev["id"].(string)
	if again := h.companyReviewForm(t, ts, f, "", guestArg); again["canWrite"] != true || again["existing"] == nil {
		t.Errorf("the guest's form afterwards = %v, want their review offered for editing", again)
	}
	h.Settle(t)

	// Nothing is public while both wait, and each raised an inbox item for the moderators
	public, perrs := h.gqlPost(t, ts, chID, companyReviewPublicQuery)
	if len(perrs) > 0 {
		t.Fatalf("public read: %v", perrs)
	}
	if s, _ := public["companyReviewSummary"].(map[string]any); s["enabled"] != true || s["count"] != float64(0) || s["average"] != nil {
		t.Errorf("summary while both are pending = %v, want enabled with no rating", s)
	}
	var inbox int
	if err := h.D.DB.QueryRowContext(h.Ctx, `SELECT count(*) FROM admin_notifications WHERE entity_type = 'company_review' AND entity_id IN ($1, $2)`, customerReview, guestReview).Scan(&inbox); err != nil {
		t.Fatalf("read inbox: %v", err)
	}
	if inbox != 2 {
		t.Errorf("inbox items for the two pending reviews = %d, want 2", inbox)
	}

	// The moderator's list, then both approved and one answered
	data, errs = h.adminGqlPost(t, ts, tok, `query { companyReviews(filter: {status: PENDING}) { totalCount counts { pending approved rejected total } items { id rating orderNumber verifiedBuyer authorName customerId aspectRatings { aspect { label } rating } } } }`)
	if len(errs) > 0 {
		t.Fatalf("list as a token: %v", errs)
	}
	page, _ := data["companyReviews"].(map[string]any)
	counts, _ := page["counts"].(map[string]any)
	items, _ := page["items"].([]any)
	if page["totalCount"] != float64(2) || counts["pending"] != float64(2) || counts["total"] != float64(2) || len(items) != 2 {
		t.Fatalf("the pending list = %v, want both reviews", page)
	}
	for _, it := range items {
		m, _ := it.(map[string]any)
		ratings, _ := m["aspectRatings"].([]any)
		if m["verifiedBuyer"] != true || len(ratings) != 1 || m["orderNumber"] == nil {
			t.Errorf("a listed review = %v, want a verified buyer's with its order number and aspect rating", m)
		}
		if m["id"] == guestReview && (m["customerId"] != nil || m["authorName"] != "Ana P.") {
			t.Errorf("the guest's review = %v, want no customer and the name shortened to Ana P.", m)
		}
	}
	for _, id := range []string{customerReview, guestReview} {
		data, errs = h.adminGqlPost(t, ts, tok, fmt.Sprintf(`mutation { approveCompanyReview(id: %q) { status moderatedBy moderatedByIntegration } }`, id))
		approved, _ := data["approveCompanyReview"].(map[string]any)
		if len(errs) > 0 || approved["status"] != "APPROVED" || approved["moderatedBy"] != nil || approved["moderatedByIntegration"] != bot.Integration.ID.String() {
			t.Fatalf("approve %s as a token = %v (%v), want it approved by the integration", id, approved, errs)
		}
	}
	data, errs = h.adminGqlPost(t, ts, tok, fmt.Sprintf(`mutation { replyToCompanyReview(id: %q, reply: "Sorry about the wait.") { reply repliedByIntegration } }`, guestReview))
	if answered, _ := data["replyToCompanyReview"].(map[string]any); len(errs) > 0 || answered["reply"] != "Sorry about the wait." || answered["repliedByIntegration"] != bot.Integration.ID.String() {
		t.Fatalf("answer as a token = %v (%v)", data, errs)
	}
	h.Settle(t)

	// The storefront: the rating, its spread, the aspect's average and both reviews, newest first
	public, perrs = h.gqlPost(t, ts, chID, companyReviewPublicQuery)
	if len(perrs) > 0 {
		t.Fatalf("public read: %v", perrs)
	}
	summary, _ := public["companyReviewSummary"].(map[string]any)
	if summary["count"] != float64(2) || summary["average"] != float64(4) || fmt.Sprint(summary["distribution"]) != "[0 0 1 0 1]" {
		t.Errorf("summary = %v, want 2 reviews averaging 4 with one 3 and one 5", summary)
	}
	if avgs, _ := summary["aspects"].([]any); len(avgs) != 1 || avgs[0].(map[string]any)["average"] != float64(3) || avgs[0].(map[string]any)["count"] != float64(2) {
		t.Errorf("aspect averages = %v, want Delivery averaging 3 over 2", summary["aspects"])
	}
	list, _ := public["companyReviews"].(map[string]any)
	shown, _ := list["items"].([]any)
	if list["total"] != float64(2) || len(shown) != 2 {
		t.Fatalf("public list = %v, want both reviews", list)
	}
	first, _ := shown[0].(map[string]any)
	if first["rating"] != float64(3) || first["authorName"] != "Ana P." || first["verifiedBuyer"] != true || first["reply"] != "Sorry about the wait." || first["locale"] != "en" {
		t.Errorf("the newest public review = %v, want the guest's with the company's answer", first)
	}

	// Another channel's storefront sees none of it
	elsewhere := h.NewStore(t, 1, 100)
	away, aerrs := h.gqlPost(t, ts, elsewhere.Channel.ID.String(), companyReviewPublicQuery)
	if s, _ := away["companyReviewSummary"].(map[string]any); len(aerrs) > 0 || s["enabled"] != false || s["count"] != float64(0) {
		t.Errorf("another channel's summary = %v (%v), want nothing", s, aerrs)
	}

	// An edit takes the review off the storefront until it is approved again
	if again, code := h.submitCompanyReview(t, ts, f, token, orderArg+`, rating: 2, comment: "Changed my mind"`+rated); code != "" || again["status"] != "PENDING" || again["id"] != customerReview {
		t.Fatalf("the customer's edit = %v (%s), want the same review pending again", again, code)
	}
	public, _ = h.gqlPost(t, ts, chID, companyReviewPublicQuery)
	if s, _ := public["companyReviewSummary"].(map[string]any); s["count"] != float64(1) || s["average"] != float64(3) {
		t.Errorf("summary after the edit = %v, want only the guest's review counted", s)
	}
}
