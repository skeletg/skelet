package companyreview

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
)

// Buyers is the little the service asks about orders and customers. It is an interface so the package imports neither
// domain, and what it needs of them stays readable in one place
type Buyers interface {
	// The order by id - false when there is none
	Order(ctx context.Context, id uuid.UUID) (Order, bool, error)
	// Whether the customer has a fulfilled order on the channel
	HasFulfilledOrder(ctx context.Context, channelID, customerID uuid.UUID) (bool, error)
	// The customer's name as a review shows it - false when they are not a customer of this channel
	CustomerName(ctx context.Context, channelID, customerID uuid.UUID) (string, bool, error)
}

type buyers struct{ queries *db.Queries }

// NewBuyers reads orders and customers straight from their tables
func NewBuyers(queries *db.Queries) Buyers { return buyers{queries: queries} }

func (b buyers) Order(ctx context.Context, id uuid.UUID) (Order, bool, error) {
	row, err := b.queries.GetCompanyReviewOrder(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, false, nil
	}
	if err != nil {
		return Order{}, false, fmt.Errorf("company review order: %w", err)
	}
	o := Order{
		ID:        row.ID,
		Number:    row.Number,
		ChannelID: row.ChannelID,
		Email:     row.Email,
		Status:    row.Status,
		Name:      shownName(row.BillingFirstName, row.BillingLastName),
	}
	if row.CustomerID.Valid {
		id := row.CustomerID.UUID
		o.CustomerID = &id
	}
	return o, true, nil
}

func (b buyers) HasFulfilledOrder(ctx context.Context, channelID, customerID uuid.UUID) (bool, error) {
	has, err := b.queries.CustomerHasFulfilledOrder(ctx, db.CustomerHasFulfilledOrderParams{
		CustomerID: uuid.NullUUID{UUID: customerID, Valid: true},
		ChannelID:  channelID,
	})
	if err != nil {
		return false, fmt.Errorf("company review eligibility: %w", err)
	}
	return has, nil
}

func (b buyers) CustomerName(ctx context.Context, channelID, customerID uuid.UUID) (string, bool, error) {
	row, err := b.queries.GetCompanyReviewCustomer(ctx, db.GetCompanyReviewCustomerParams{ID: customerID, ChannelID: channelID})
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("company review author: %w", err)
	}
	return shownName(row.FirstName, row.LastName), true, nil
}

// shownName is how a review names its author: "First L." - a surname is only ever its initial, and "" when the
// buyer gave no name, which the storefront words itself in the page's language. The same rule product reviews follow
func shownName(first, last string) string {
	first, last = strings.TrimSpace(first), strings.TrimSpace(last)
	initial := ""
	if last != "" {
		initial = string([]rune(last)[0]) + "."
	}
	return strings.TrimSpace(first + " " + initial)
}
