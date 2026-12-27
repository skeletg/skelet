package companyreview

import (
	"context"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/customer"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
)

const (
	EventSubmitted = "company_review.submitted"
	EventApproved  = "company_review.approved"
	EventRejected  = "company_review.rejected"
	// Never a webhook. It tells the rest of core that what a storefront shows of a review changed in a way the three
	// above don't say: the company answered or took its answer back, or the author changed a published review
	EventChanged = "company_review.changed"
	// Never a webhook either: the aspects a channel asks about changed, and with them what its storefront shows
	EventAspectsChanged = "company_review.aspects_changed"
)

// ReviewEvent is what each of the three integrator events says of its review, and so what a webhook delivers. It
// carries no customer id and no email, and a review with no order has null order fields - never a zero id
type ReviewEvent struct {
	ReviewID  uuid.UUID
	ChannelID uuid.UUID
	Subject   Subject
	Status    Status
	Rating    int
	Locale    string
	// 1 as first written, one more each time the author changed it
	Revision    int
	OrderID     *uuid.UUID
	OrderNumber *string
}

func (e ReviewEvent) EventChannelID() uuid.UUID { return e.ChannelID }

// Submitted fires once a review is stored and waiting for moderation: when it is first written, and again each time
// its author changes it, with the higher Revision
type Submitted struct{ ReviewEvent }

func (*Submitted) Type() string { return EventSubmitted }

// Approved fires when an admin's decision publishes a review that was not published
type Approved struct{ ReviewEvent }

func (*Approved) Type() string { return EventApproved }

// Rejected fires when an admin's decision turns a review down that was not already turned down
type Rejected struct{ ReviewEvent }

func (*Rejected) Type() string { return EventRejected }

// Changed is the bus-only event - see EventChanged
type Changed struct {
	// The review that changed. nil when it is an author who went and took their reviews along: the rows are deleted
	// with the customer, so which ones they were is not known afterwards - see RegisterSubscribers
	ReviewID  *uuid.UUID
	ChannelID uuid.UUID
}

func (*Changed) Type() string                { return EventChanged }
func (e *Changed) EventChannelID() uuid.UUID { return e.ChannelID }

// AspectsChanged is the other bus-only event - see EventAspectsChanged
type AspectsChanged struct{ ChannelID uuid.UUID }

func (*AspectsChanged) Type() string                { return EventAspectsChanged }
func (e *AspectsChanged) EventChannelID() uuid.UUID { return e.ChannelID }

// RegisterSubscribers has the package hear what becomes of its authors. Erasing or deleting a customer deletes their
// company reviews in that same transaction (customer's scrubPersonalData), and the storefront still shows the rating
// it cached before - so once the customer is gone this announces a change on their channel. Whether they had written
// anything can't be told from here, so it is announced for every customer who goes
func RegisterSubscribers(bus *events.Bus) {
	if bus == nil {
		return
	}
	gone := func(ctx context.Context, e events.Event) error {
		var channelID uuid.UUID
		switch ev := e.(type) {
		case *customer.CustomerErased:
			channelID = ev.ChannelID
		case *customer.CustomerDeleted:
			channelID = ev.ChannelID
		default:
			return nil
		}
		bus.Publish(ctx, &Changed{ChannelID: channelID})
		return nil
	}
	bus.Subscribe(customer.EventErased, gone)
	bus.Subscribe(customer.EventDeleted, gone)
}

func describe(r Review) ReviewEvent {
	e := ReviewEvent{
		ReviewID:  r.ID,
		ChannelID: r.ChannelID,
		Subject:   r.Subject,
		Status:    r.Status,
		Rating:    r.Rating,
		Locale:    r.Locale,
		Revision:  r.Revision,
	}
	if r.OrderID != nil {
		id, number := *r.OrderID, r.OrderNumber
		e.OrderID, e.OrderNumber = &id, &number
	}
	return e
}
