// Package companyreview owns what buyers say about the company itself rather than about a product: a rating, a comment
// and a rating per aspect the channel asks about, written about one order or about shopping there as a whole, and
// moderated before the storefront shows it. It shares nothing with internal/review but the settings section and the
// permissions - a company review has no product, no question library, no media and no votes
package companyreview

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Subject is what a channel asks its buyers to review: each order they placed, or the company once
type Subject string

const (
	SubjectOrder   Subject = "order"
	SubjectCompany Subject = "company"
)

func (s Subject) Valid() bool { return s == SubjectOrder || s == SubjectCompany }

// Status is where a review stands with moderation. Only an approved one is shown
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
)

const (
	// The most aspects a channel can ask about at once - a form with more is one nobody finishes
	MaxActiveAspects = 10
	// The most characters an aspect's label takes, counted as characters and not bytes
	MaxAspectLabelLen = 80
	// The most characters a review's comment takes, counted as characters and not bytes - so Cyrillic or CJK text
	// gets the same room as Latin
	MaxCommentLen = 5000
)

var (
	ErrNotFound         = errors.New("company review not found")
	ErrChannelRequired  = errors.New("store required")
	ErrDisabled         = errors.New("company reviews are not collected here")
	ErrSignInRequired   = errors.New("sign in, or open your order, to write a review")
	ErrOrderNotEligible = errors.New("this order can't be reviewed")
	ErrPurchaseRequired = errors.New("a review can be written once an order has been fulfilled")
	ErrNotApproved      = errors.New("only a published review can be answered")
	ErrRatingRequired   = errors.New("a rating is from 1 to 5")
	ErrAspectRequired   = errors.New("a required aspect has no rating")

	ErrUnknownAspect       = errors.New("this aspect is not one this channel asks about")
	ErrAspectLabelRequired = errors.New("an aspect needs a label in the channel's default language")
	ErrTooManyAspects      = errors.New("a channel can ask about at most 10 aspects at once")
	ErrAspectInUse         = errors.New("this aspect has ratings and can't be deleted - retire it instead")
	ErrFieldTooLong        = errors.New("this text is too long")
)

// Author is who is writing: a signed-in customer, or a guest holding the guest order page's credential - an order's id
// and the address it was placed with. The zero Author is nobody, and is never let through
type Author struct {
	CustomerID *uuid.UUID
	// A guest's, as they gave it. Only ever compared and stored - no API returns it
	GuestEmail string
}

func (a Author) guestEmail() string { return strings.ToLower(strings.TrimSpace(a.GuestEmail)) }

// Order is the little about an order that decides who may review
type Order struct {
	ID         uuid.UUID
	Number     string
	ChannelID  uuid.UUID
	CustomerID *uuid.UUID
	Email      string
	Status     string
	// The buyer's name from the order, as a review shows it
	Name string
}

// The one state an order is reviewed in. A cancelled order never reaches it
const orderFulfilled = "fulfilled"

func (o Order) fulfilled() bool { return o.Status == orderFulfilled }

// ownedBy says whether the order is the author's: their account placed it, or it is a guest order and they hold its address
func (o Order) ownedBy(a Author) bool {
	if a.CustomerID != nil {
		return o.CustomerID != nil && *o.CustomerID == *a.CustomerID
	}
	email := a.guestEmail()
	return o.CustomerID == nil && email != "" && strings.ToLower(strings.TrimSpace(o.Email)) == email
}

// Review is one buyer's say about the company on one channel. It carries no email: a guest's address is matched
// against in the database and never read back out
type Review struct {
	ID        uuid.UUID
	ChannelID uuid.UUID
	// What it was written about - the channel's subject at the time, which the channel may have changed since
	Subject Subject
	// The order under review, or the order a guest proved. Nil for a customer's review of the company
	OrderID     *uuid.UUID
	OrderNumber string
	// Nil for a guest
	CustomerID *uuid.UUID
	AuthorName string
	// Whether the author had a fulfilled order on the channel when this was last written
	VerifiedBuyer bool
	Rating        int
	Comment       string
	// The locale of the page it was written on
	Locale string
	Status Status
	// 1 as first written, one more each time its author changes it
	Revision int
	// Who decided: an admin, or the integration whose token did. Both nil before a decision, and once that one is deleted
	ModeratedBy            *uuid.UUID
	ModeratedByIntegration *uuid.UUID
	ModeratedAt            *time.Time
	ModerationNote         string
	// The company's answer, nil when it gave none, and who gave it
	Reply                *string
	RepliedBy            *uuid.UUID
	RepliedByIntegration *uuid.UUID
	RepliedAt            *time.Time
	SubmittedAt          time.Time
	UpdatedAt            time.Time
	// By aspect, retired aspects' included
	AspectRatings map[uuid.UUID]int
}

// SubmitInput is what the form sends, for a first review and for a change to one alike
type SubmitInput struct {
	// The order under review, or the order a guest proves. A customer reviewing the company names none
	OrderID *uuid.UUID
	Rating  int
	Comment string
	// By aspect. An aspect the form asked about and this leaves out has no rating afterwards
	AspectRatings map[uuid.UUID]int
	// The locale of the page the form is on
	Locale string
}

// Form is what a storefront needs to show the form to one author, or to say why it can't
type Form struct {
	Subject Subject
	// Why this author can't write here and now - nil when they can
	Refusal error
	// What the form asks beside the overall rating, in order
	Aspects []Aspect
	// The author's review where this form would write, to fill the form with. When Editable is false it is one they
	// wrote under the subject the channel no longer uses: shown, never changed, and the form starts empty
	Existing *Review
	Editable bool
}

func (f Form) CanWrite() bool { return f.Refusal == nil }

// Aspect is one thing a channel asks its buyers to rate beside the overall score - delivery, packaging, support
type Aspect struct {
	ID        uuid.UUID
	ChannelID uuid.UUID
	// Its name per locale, keyed by the lowercase locale code
	Labels     map[string]string
	IsRequired bool
	SortOrder  int
	// Set once the channel stops asking it. The ratings it collected stay on their reviews
	RetiredAt *time.Time
	// How many reviews have rated it - with any, it can be retired but not deleted
	RatingCount int
}

func (a Aspect) Active() bool { return a.RetiredAt == nil }

// Label is the aspect's name for a page in locale, on a channel whose default is defaultLocale
func (a Aspect) Label(locale, defaultLocale string) string {
	return pickLabel(a.Labels, locale, defaultLocale)
}

// AspectInput is one row of the set an admin saves for a channel. A zero ID adds an aspect
type AspectInput struct {
	ID uuid.UUID
	// Every label the aspect is to have. A locale left out, or given blank, is removed
	Labels     map[string]string
	IsRequired bool
	Retired    bool
}

// Locales returns the locales the aspect has a label in, in code order
func (a Aspect) Locales() []string { return sortedKeys(a.Labels) }

// pickLabel words an aspect for a page: in the page's locale, else in its language, else in the channel's default
// locale. An aspect always has the default's label when it is saved, so the last step - any label at all, the same one
// each time - only answers for a channel whose default locale changed afterwards
func pickLabel(labels map[string]string, locale, defaultLocale string) string {
	locale, defaultLocale = normalizeLocale(locale), normalizeLocale(defaultLocale)
	for _, code := range []string{locale, language(locale), defaultLocale, language(defaultLocale)} {
		if label := labels[code]; code != "" && label != "" {
			return label
		}
	}
	for _, code := range sortedKeys(labels) {
		if labels[code] != "" {
			return labels[code]
		}
	}
	return ""
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Locale codes are compared and stored lowercase, so "DE-at" and "de-AT" are one locale
func normalizeLocale(code string) string { return strings.ToLower(strings.TrimSpace(code)) }

// language is the part of a locale code before its region: "de" for "de-at"
func language(locale string) string {
	lang, _, _ := strings.Cut(locale, "-")
	return lang
}

// ListFilter narrows the dashboard's list. The zero filter is every review on every channel
type ListFilter struct {
	// The channels to list from: nil is every channel, an empty list is none - an admin with no channel sees nothing
	ChannelIDs []uuid.UUID
	Status     *Status
	Rating     *int
	// The locale a review was written in, as stored
	Locale string
}

// Counts is how many reviews stand in each status under a filter's channels, rating and locale
type Counts struct {
	Pending, Approved, Rejected int
}

func (c Counts) Total() int { return c.Pending + c.Approved + c.Rejected }

// In is how many reviews a list filtered to the status holds - all of them when it names none
func (c Counts) In(status *Status) int {
	if status == nil {
		return c.Total()
	}
	switch *status {
	case StatusPending:
		return c.Pending
	case StatusApproved:
		return c.Approved
	case StatusRejected:
		return c.Rejected
	}
	return 0
}

// Summary is what a storefront says of a channel's company reviews. With the channel's reviews off it says nothing:
// Enabled false and every number zero
type Summary struct {
	Enabled bool
	Subject Subject
	// Approved reviews on the channel, in every language and under either subject
	Count int
	// Nil with no approved review - never a zero that would read as a rating
	Average *float64
	// How many gave 1, 2, 3, 4 and 5 stars
	Distribution [5]int
	// Each aspect the channel asks about, in form order
	Aspects []AspectAverage
}

// AspectAverage is how a channel's approved reviews rate one aspect
type AspectAverage struct {
	Aspect Aspect
	// Nil while nobody has rated it
	Average *float64
	Count   int
}

const (
	// A page of the dashboard's list, when the caller names no size, and the most it gives at once
	defaultAdminPage, maxAdminPage = 20, 100
	// A page of the storefront's list
	defaultPublicPage, maxPublicPage = 10, 50
)

// page holds a caller's paging to what a list serves
func page(limit, offset, fallback, most int) (int, int) {
	if limit <= 0 {
		limit = fallback
	}
	return min(limit, most), max(offset, 0)
}
