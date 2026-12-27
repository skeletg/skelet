package companyreview

import (
	"context"
	"database/sql"
	"errors"
	"maps"

	"github.com/google/uuid"
)

// admission is the answer to "may this author write here and now": who they are to the review, and about what
type admission struct {
	subject Subject
	// The order under review, or the order a guest proved. Nil for a customer's review of the company
	order *Order
	// Whose review it is: the customer, or for a guest the address of their order, lowercase
	customerID *uuid.UUID
	guestEmail string
	// The author's name as the review shows it
	name string
	// Whether they have a fulfilled order on the channel
	verified bool
}

// admit decides whether the author may write a review on this channel under its subject, and refuses with the one
// sentinel that says why. Nothing here looks at what they wrote
func (s *Service) admit(ctx context.Context, channelID uuid.UUID, settings Settings, author Author, orderID *uuid.UUID) (admission, error) {
	if settings.Subject == SubjectOrder {
		return s.admitToOrder(ctx, channelID, author, orderID)
	}
	if author.CustomerID != nil {
		return s.admitCustomer(ctx, channelID, settings, *author.CustomerID)
	}
	// A visitor who is neither signed in nor holding an order's credential is never let through
	if orderID == nil || author.guestEmail() == "" {
		return admission{}, ErrSignInRequired
	}
	order, err := s.eligibleOrder(ctx, channelID, author, *orderID)
	if err != nil {
		return admission{}, err
	}
	return admission{subject: SubjectCompany, order: &order, guestEmail: author.guestEmail(), name: order.Name, verified: true}, nil
}

// Under the order subject the review belongs to the order: its customer, or for a guest order its address
func (s *Service) admitToOrder(ctx context.Context, channelID uuid.UUID, author Author, orderID *uuid.UUID) (admission, error) {
	if orderID == nil {
		return admission{}, ErrOrderNotEligible
	}
	order, err := s.eligibleOrder(ctx, channelID, author, *orderID)
	if err != nil {
		return admission{}, err
	}
	adm := admission{subject: SubjectOrder, order: &order, customerID: order.CustomerID, name: order.Name, verified: true}
	if order.CustomerID == nil {
		adm.guestEmail = author.guestEmail()
		return adm, nil
	}
	// A customer is named from their account, and from the order only when the account has no name
	name, ok, err := s.buyers.CustomerName(ctx, channelID, *order.CustomerID)
	if err != nil {
		return admission{}, err
	}
	if ok && name != "" {
		adm.name = name
	}
	return adm, nil
}

// Under the company subject a customer writes as themselves, once per channel
func (s *Service) admitCustomer(ctx context.Context, channelID uuid.UUID, settings Settings, customerID uuid.UUID) (admission, error) {
	name, ok, err := s.buyers.CustomerName(ctx, channelID, customerID)
	if err != nil {
		return admission{}, err
	}
	// Another channel's customer is signed in there, not here
	if !ok {
		return admission{}, ErrSignInRequired
	}
	bought, err := s.buyers.HasFulfilledOrder(ctx, channelID, customerID)
	if err != nil {
		return admission{}, err
	}
	if settings.RequirePurchase && !bought {
		return admission{}, ErrPurchaseRequired
	}
	return admission{subject: SubjectCompany, customerID: &customerID, name: name, verified: bought}, nil
}

// eligibleOrder returns the order when it is the author's, on this channel and fulfilled. Every other case - no such
// order included - gets the one answer, so the API never says whether an order exists
func (s *Service) eligibleOrder(ctx context.Context, channelID uuid.UUID, author Author, orderID uuid.UUID) (Order, error) {
	order, found, err := s.buyers.Order(ctx, orderID)
	if err != nil {
		return Order{}, err
	}
	if !found || order.ChannelID != channelID || !order.ownedBy(author) || !order.fulfilled() {
		return Order{}, ErrOrderNotEligible
	}
	return order, nil
}

// A refusal answers "why can't I write" and is part of a form. Anything else is something going wrong
func isRefusal(err error) bool {
	for _, refusal := range []error{ErrDisabled, ErrSignInRequired, ErrOrderNotEligible, ErrPurchaseRequired} {
		if errors.Is(err, refusal) {
			return true
		}
	}
	return false
}

// Form returns what a storefront needs to show this author the form on this channel: whether they may write and why
// not, what the form asks, and the review it would change. orderID is the order under review, or the order a guest
// proves; a customer reviewing the company names none
func (s *Service) Form(ctx context.Context, channelID uuid.UUID, author Author, orderID *uuid.UUID) (Form, error) {
	if channelID == uuid.Nil {
		return Form{}, ErrChannelRequired
	}
	settings := s.Settings(ctx, channelID)
	form := Form{Subject: settings.Subject}
	if !settings.Enabled {
		form.Refusal = ErrDisabled
		return form, nil
	}
	who, err := s.admit(ctx, channelID, settings, author, orderID)
	if isRefusal(err) {
		form.Refusal = err
		return form, nil
	}
	if err != nil {
		return Form{}, err
	}
	if form.Aspects, err = s.ActiveAspects(ctx, channelID); err != nil {
		return Form{}, err
	}
	id, found, err := s.repo.Find(ctx, channelID, who)
	if err != nil {
		return Form{}, err
	}
	form.Editable = found
	if !found {
		// Nothing to change here. What they wrote before the channel changed its subject is shown beside an empty form
		earlier := who.underOtherSubject()
		if who.order == nil && orderID != nil {
			// A customer on one of their own orders: what they said about that order while orders were the subject
			if order, ok, err := s.buyers.Order(ctx, *orderID); err != nil {
				return Form{}, err
			} else if ok && order.ChannelID == channelID && order.ownedBy(author) {
				earlier.order = &order
			}
		}
		if id, found, err = s.repo.Find(ctx, channelID, earlier); err != nil || !found {
			return form, err
		}
	}
	existing, err := s.repo.GetReview(ctx, id)
	if err != nil {
		return Form{}, err
	}
	form.Existing = &existing
	return form, nil
}

// The same author as the other subject knows them: by their order under one, by themselves under the other. A
// customer who names no order has no review to be found under the order subject, and Find answers none for a nil id
func (w admission) underOtherSubject() admission {
	other := w
	if w.subject == SubjectOrder {
		other.subject = SubjectCompany
		return other
	}
	other.subject = SubjectOrder
	if other.order == nil {
		other.order = &Order{}
	}
	return other
}

// Submit is the one write path, for a first review and for a change to one alike. It stores the review as pending
// and raises company_review.submitted - unless the author sent back exactly what the review already says, which
// leaves it as it is, published or not
func (s *Service) Submit(ctx context.Context, channelID uuid.UUID, author Author, in SubmitInput) (Review, error) {
	if channelID == uuid.Nil {
		return Review{}, ErrChannelRequired
	}
	settings := s.Settings(ctx, channelID)
	if !settings.Enabled {
		return Review{}, ErrDisabled
	}
	who, err := s.admit(ctx, channelID, settings, author, in.OrderID)
	if err != nil {
		return Review{}, err
	}
	asked, err := s.ActiveAspects(ctx, channelID)
	if err != nil {
		return Review{}, err
	}
	comment, ratings, err := validate(in, asked)
	if err != nil {
		return Review{}, err
	}
	locale, err := s.pageLocale(ctx, channelID, in.Locale)
	if err != nil {
		return Review{}, err
	}
	d := draft{channelID: channelID, who: who, rating: in.Rating, comment: comment, locale: locale}

	var (
		out     Review
		changed bool
		// An edit takes a published review off the storefront until it is moderated again
		wasPublished bool
	)
	err = s.tx.InTransaction(ctx, func(t *sql.Tx) error {
		repo := s.repo.WithTx(t)
		id, inserted, err := repo.Claim(ctx, d)
		if err != nil {
			return err
		}
		changed = inserted
		if !inserted {
			existing, err := repo.GetReview(ctx, id)
			if err != nil {
				return err
			}
			if sameSay(existing, d, ratings, asked) {
				out = existing
				return nil
			}
			changed, wasPublished = true, existing.Status == StatusApproved
			if err := repo.Revise(ctx, id, d); err != nil {
				return err
			}
		}
		if err := repo.SetAspectRatings(ctx, id, ratings, asked); err != nil {
			return err
		}
		out, err = repo.GetReview(ctx, id)
		return err
	})
	if err != nil {
		return Review{}, err
	}
	if changed && s.bus != nil {
		s.bus.Publish(ctx, &Submitted{describe(out)})
		if wasPublished {
			s.bus.Publish(ctx, &Changed{ReviewID: &out.ID, ChannelID: out.ChannelID})
		}
	}
	return out, nil
}

// sameSay tells whether a submission says what the review already says: the same rating, the same comment, and the
// same rating for each aspect the form asks about. What it says about a retired aspect can't differ - the form no
// longer asks
func sameSay(existing Review, d draft, ratings map[uuid.UUID]int, asked []Aspect) bool {
	if existing.Rating != d.rating || existing.Comment != d.comment {
		return false
	}
	before := make(map[uuid.UUID]int, len(asked))
	for _, a := range asked {
		if rating, ok := existing.AspectRatings[a.ID]; ok {
			before[a.ID] = rating
		}
	}
	return maps.Equal(before, ratings)
}

// pageLocale is the locale a review is stored under: the page's, lowercase, and the channel's default when the
// caller named none
func (s *Service) pageLocale(ctx context.Context, channelID uuid.UUID, locale string) (string, error) {
	if locale = normalizeLocale(locale); locale != "" {
		return locale, nil
	}
	locales, err := s.channels.ChannelLocales(ctx, channelID)
	if err != nil {
		return "", err
	}
	if len(locales) == 0 {
		return "", ErrChannelRequired
	}
	return normalizeLocale(locales[0]), nil
}

// PageLocale settles which locale a page is in: the one asked for when the channel sells in it, and otherwise the
// fallback - the request's. A form posted from the browser names its page's locale itself, since the request that
// carries it doesn't reliably do so, and a name the channel doesn't have is not taken on trust
func (s *Service) PageLocale(ctx context.Context, channelID uuid.UUID, asked, fallback string) string {
	asked = normalizeLocale(asked)
	if asked == "" {
		return normalizeLocale(fallback)
	}
	locales, err := s.channels.ChannelLocales(ctx, channelID)
	if err != nil {
		return normalizeLocale(fallback)
	}
	for _, code := range locales {
		if normalizeLocale(code) == asked {
			return asked
		}
	}
	return normalizeLocale(fallback)
}
