package companyreview

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	pgdb "github.com/skeletg/skelet/apps/backend/core/internal/db"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

type postgresRepository struct {
	queries *db.Queries
}

func NewRepository(queries *db.Queries) *postgresRepository {
	return &postgresRepository{queries: queries}
}

func (r *postgresRepository) WithTx(t *sql.Tx) *postgresRepository {
	return &postgresRepository{queries: r.queries.WithTx(t)}
}

// --- Aspects ---

// LockAspects holds the channel's aspects for the rest of the transaction, so one save at a time decides the set
func (r *postgresRepository) LockAspects(ctx context.Context, channelID uuid.UUID) error {
	if err := r.queries.LockCompanyReviewAspects(ctx, channelID); err != nil {
		return fmt.Errorf("lock company review aspects: %w", err)
	}
	return nil
}

// ListAspects returns a channel's aspects in form order, retired ones included, with their labels
func (r *postgresRepository) ListAspects(ctx context.Context, channelID uuid.UUID) ([]Aspect, error) {
	rows, err := r.queries.ListCompanyReviewAspects(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("list company review aspects: %w", err)
	}
	labels, err := r.queries.ListCompanyReviewAspectLabels(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("list company review aspect labels: %w", err)
	}
	byAspect := make(map[uuid.UUID]map[string]string, len(rows))
	for _, l := range labels {
		if byAspect[l.AspectID] == nil {
			byAspect[l.AspectID] = map[string]string{}
		}
		byAspect[l.AspectID][l.Locale] = l.Label
	}
	out := make([]Aspect, 0, len(rows))
	for _, row := range rows {
		a := Aspect{
			ID:          row.ID,
			ChannelID:   row.ChannelID,
			Labels:      byAspect[row.ID],
			IsRequired:  row.IsRequired,
			SortOrder:   int(row.SortOrder),
			RatingCount: int(row.RatingCount),
		}
		if a.Labels == nil {
			a.Labels = map[string]string{}
		}
		if row.RetiredAt.Valid {
			t := row.RetiredAt.Time
			a.RetiredAt = &t
		}
		out = append(out, a)
	}
	return out, nil
}

func (r *postgresRepository) CreateAspect(ctx context.Context, channelID uuid.UUID, in AspectInput, sortOrder int) (uuid.UUID, error) {
	id, err := r.queries.CreateCompanyReviewAspect(ctx, db.CreateCompanyReviewAspectParams{
		ChannelID:  channelID,
		IsRequired: in.IsRequired,
		SortOrder:  int32(sortOrder),
		Retired:    in.Retired,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("create company review aspect: %w", err)
	}
	return id, nil
}

// UpdateAspect changes an aspect of this channel; one that isn't this channel's is ErrUnknownAspect
func (r *postgresRepository) UpdateAspect(ctx context.Context, channelID uuid.UUID, in AspectInput, sortOrder int) error {
	n, err := r.queries.UpdateCompanyReviewAspect(ctx, db.UpdateCompanyReviewAspectParams{
		ID:         in.ID,
		ChannelID:  channelID,
		IsRequired: in.IsRequired,
		SortOrder:  int32(sortOrder),
		Retired:    in.Retired,
	})
	if err != nil {
		return fmt.Errorf("update company review aspect: %w", err)
	}
	if n == 0 {
		return ErrUnknownAspect
	}
	return nil
}

// DeleteAspect removes an aspect of this channel. One a review has rated is ErrAspectInUse - the ratings' key refuses it
func (r *postgresRepository) DeleteAspect(ctx context.Context, channelID, id uuid.UUID) error {
	n, err := r.queries.DeleteCompanyReviewAspect(ctx, db.DeleteCompanyReviewAspectParams{ID: id, ChannelID: channelID})
	if err != nil {
		if pgdb.IsForeignKeyViolation(err) {
			return ErrAspectInUse
		}
		return fmt.Errorf("delete company review aspect: %w", err)
	}
	if n == 0 {
		return ErrUnknownAspect
	}
	return nil
}

// SetAspectLabels makes the aspect's labels exactly the ones given, keyed by lowercase locale
func (r *postgresRepository) SetAspectLabels(ctx context.Context, aspectID uuid.UUID, labels map[string]string) error {
	keep := make([]string, 0, len(labels))
	for locale, label := range labels {
		if err := r.queries.UpsertCompanyReviewAspectLabel(ctx, db.UpsertCompanyReviewAspectLabelParams{
			AspectID: aspectID, Locale: locale, Label: label,
		}); err != nil {
			return fmt.Errorf("save company review aspect label: %w", err)
		}
		keep = append(keep, locale)
	}
	if err := r.queries.DeleteCompanyReviewAspectLabelsExcept(ctx, db.DeleteCompanyReviewAspectLabelsExceptParams{
		AspectID: aspectID, Keep: keep,
	}); err != nil {
		return fmt.Errorf("remove company review aspect labels: %w", err)
	}
	return nil
}

// --- Reviews ---

// The row a write is about to make: who wrote it and what about, as admission worked it out, with the content as validated
type draft struct {
	channelID uuid.UUID
	who       admission
	rating    int
	comment   string
	locale    string
}

// Claim writes the review when its author has none where this one goes, and otherwise changes nothing. Either way the
// row is held until the transaction ends, so of two submissions arriving together the second waits here and then finds
// the first's row. It reports the review's id and whether this call wrote it
func (r *postgresRepository) Claim(ctx context.Context, d draft) (uuid.UUID, bool, error) {
	var (
		id       uuid.UUID
		inserted bool
		err      error
	)
	switch {
	case d.who.subject == SubjectOrder:
		var row db.ClaimOrderCompanyReviewRow
		row, err = r.queries.ClaimOrderCompanyReview(ctx, db.ClaimOrderCompanyReviewParams{
			ChannelID:     d.channelID,
			OrderID:       d.who.order.ID,
			CustomerID:    nullUUID(d.who.customerID),
			AuthorEmail:   sql.NullString{String: d.who.guestEmail, Valid: d.who.guestEmail != ""},
			AuthorName:    d.who.name,
			VerifiedBuyer: d.who.verified,
			Rating:        int16(d.rating), //nolint:gosec // validated 1 to 5
			Comment:       d.comment,
			Locale:        d.locale,
		})
		id, inserted = row.ID, row.Inserted
	case d.who.customerID != nil:
		var row db.ClaimCustomerCompanyReviewRow
		row, err = r.queries.ClaimCustomerCompanyReview(ctx, db.ClaimCustomerCompanyReviewParams{
			ChannelID:     d.channelID,
			CustomerID:    *d.who.customerID,
			AuthorName:    d.who.name,
			VerifiedBuyer: d.who.verified,
			Rating:        int16(d.rating), //nolint:gosec // validated 1 to 5
			Comment:       d.comment,
			Locale:        d.locale,
		})
		id, inserted = row.ID, row.Inserted
	default:
		var row db.ClaimGuestCompanyReviewRow
		row, err = r.queries.ClaimGuestCompanyReview(ctx, db.ClaimGuestCompanyReviewParams{
			ChannelID:     d.channelID,
			OrderID:       d.who.order.ID,
			AuthorEmail:   d.who.guestEmail,
			AuthorName:    d.who.name,
			VerifiedBuyer: d.who.verified,
			Rating:        int16(d.rating), //nolint:gosec // validated 1 to 5
			Comment:       d.comment,
			Locale:        d.locale,
		})
		id, inserted = row.ID, row.Inserted
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("claim company review: %w", err)
	}
	return id, inserted, nil
}

// Find returns the review this author has where a new one would go: the order's under the order subject, their one
// review of the company on this channel under the other. False when they have none
func (r *postgresRepository) Find(ctx context.Context, channelID uuid.UUID, who admission) (uuid.UUID, bool, error) {
	var (
		id  uuid.UUID
		err error
	)
	switch {
	case who.subject == SubjectOrder:
		id, err = r.queries.FindOrderCompanyReview(ctx, who.order.ID)
	case who.customerID != nil:
		id, err = r.queries.FindCustomerCompanyReview(ctx, db.FindCustomerCompanyReviewParams{ChannelID: channelID, CustomerID: *who.customerID})
	default:
		id, err = r.queries.FindGuestCompanyReview(ctx, db.FindGuestCompanyReviewParams{ChannelID: channelID, AuthorEmail: who.guestEmail})
	}
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("find company review: %w", err)
	}
	return id, true, nil
}

// GetReview returns one review with its aspect ratings
func (r *postgresRepository) GetReview(ctx context.Context, id uuid.UUID) (Review, error) {
	row, err := r.queries.GetCompanyReview(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Review{}, ErrNotFound
	}
	if err != nil {
		return Review{}, fmt.Errorf("get company review: %w", err)
	}
	out := []Review{toReview(row.CompanyReview, row.OrderNumber)}
	if err := r.withAspectRatings(ctx, out); err != nil {
		return Review{}, err
	}
	return out[0], nil
}

// withAspectRatings fills in what each review says about each aspect, in one read for all of them
func (r *postgresRepository) withAspectRatings(ctx context.Context, reviews []Review) error {
	if len(reviews) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(reviews))
	at := make(map[uuid.UUID]int, len(reviews))
	for i, rev := range reviews {
		ids[i], at[rev.ID] = rev.ID, i
	}
	ratings, err := r.queries.ListCompanyReviewAspectRatings(ctx, ids)
	if err != nil {
		return fmt.Errorf("company review aspect ratings: %w", err)
	}
	for _, ar := range ratings {
		reviews[at[ar.ReviewID]].AspectRatings[ar.AspectID] = int(ar.Rating)
	}
	return nil
}

// Revise replaces what a review says and sends it back to moderation, taking the admin's decision and answer with it
func (r *postgresRepository) Revise(ctx context.Context, id uuid.UUID, d draft) error {
	// A guest's review of the company points at the order they proved, which may be another one this time
	var order uuid.NullUUID
	if d.who.order != nil {
		order = uuid.NullUUID{UUID: d.who.order.ID, Valid: true}
	}
	err := r.queries.ReviseCompanyReview(ctx, db.ReviseCompanyReviewParams{
		ID:            id,
		Rating:        int16(d.rating), //nolint:gosec // validated 1 to 5
		Comment:       d.comment,
		Locale:        d.locale,
		AuthorName:    d.who.name,
		VerifiedBuyer: d.who.verified,
		OrderID:       order,
	})
	if err != nil {
		return fmt.Errorf("revise company review: %w", err)
	}
	return nil
}

// SetAspectRatings stores the ratings given and takes the review's rating off every other aspect the form asked
// about. An aspect the form didn't ask about - a retired one - keeps what was said about it
func (r *postgresRepository) SetAspectRatings(ctx context.Context, reviewID uuid.UUID, ratings map[uuid.UUID]int, asked []Aspect) error {
	var unrated []uuid.UUID
	for _, a := range asked {
		rating, ok := ratings[a.ID]
		if !ok {
			unrated = append(unrated, a.ID)
			continue
		}
		err := r.queries.UpsertCompanyReviewAspectRating(ctx, db.UpsertCompanyReviewAspectRatingParams{
			ReviewID: reviewID,
			AspectID: a.ID,
			Rating:   int16(rating), //nolint:gosec // validated 1 to 5
		})
		if err != nil {
			return fmt.Errorf("rate company review aspect: %w", err)
		}
	}
	if len(unrated) == 0 {
		return nil
	}
	if err := r.queries.DeleteCompanyReviewAspectRatings(ctx, db.DeleteCompanyReviewAspectRatingsParams{ReviewID: reviewID, AspectIds: unrated}); err != nil {
		return fmt.Errorf("clear company review aspect ratings: %w", err)
	}
	return nil
}

// toReview leaves the row's author_email behind: a guest's address is matched against, never read back out
func toReview(row db.CompanyReview, orderNumber string) Review {
	out := Review{
		ID:             row.ID,
		ChannelID:      row.ChannelID,
		Subject:        Subject(row.Subject),
		OrderID:        uuidPtr(row.OrderID),
		OrderNumber:    orderNumber,
		CustomerID:     uuidPtr(row.CustomerID),
		AuthorName:     row.AuthorName,
		VerifiedBuyer:  row.VerifiedBuyer,
		Rating:         int(row.Rating),
		Comment:        row.Comment,
		Locale:         row.Locale,
		Status:         Status(row.Status),
		Revision:       int(row.Revision),
		ModeratedBy:    uuidPtr(row.ModeratedBy),
		ModerationNote: row.ModerationNote,
		RepliedBy:      uuidPtr(row.RepliedBy),
		SubmittedAt:    row.SubmittedAt,
		UpdatedAt:      row.UpdatedAt,
		AspectRatings:  map[uuid.UUID]int{},

		ModeratedByIntegration: uuidPtr(row.ModeratedByIntegrationID),
		RepliedByIntegration:   uuidPtr(row.RepliedByIntegrationID),
	}
	if row.ModeratedAt.Valid {
		out.ModeratedAt = &row.ModeratedAt.Time
	}
	if row.Reply.Valid {
		out.Reply = &row.Reply.String
	}
	if row.RepliedAt.Valid {
		out.RepliedAt = &row.RepliedAt.Time
	}
	return out
}

func uuidPtr(v uuid.NullUUID) *uuid.UUID {
	if !v.Valid {
		return nil
	}
	id := v.UUID
	return &id
}

func nullUUID(v *uuid.UUID) uuid.NullUUID {
	if v == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *v, Valid: true}
}

// --- The dashboard's list, moderation and the company's answer ---

func (f ListFilter) rating() sql.NullInt16 {
	if f.Rating == nil {
		return sql.NullInt16{}
	}
	return sql.NullInt16{Int16: int16(*f.Rating), Valid: true} //nolint:gosec // a rating nobody gave matches nothing, whatever its size
}

func (f ListFilter) locale() sql.NullString {
	locale := normalizeLocale(f.Locale)
	return sql.NullString{String: locale, Valid: locale != ""}
}

// ListReviews returns one page of the reviews a filter matches, newest first, with their aspect ratings
func (r *postgresRepository) ListReviews(ctx context.Context, f ListFilter, limit, offset int) ([]Review, error) {
	params := db.ListCompanyReviewsParams{
		ChannelIds: f.ChannelIDs,
		Rating:     f.rating(),
		Locale:     f.locale(),
		RowLimit:   int32(limit),  //nolint:gosec // held to a page by the service
		RowOffset:  int32(offset), //nolint:gosec // an offset past the list returns nothing
	}
	if f.Status != nil {
		params.Status = sql.NullString{String: string(*f.Status), Valid: true}
	}
	rows, err := r.queries.ListCompanyReviews(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list company reviews: %w", err)
	}
	out := make([]Review, 0, len(rows))
	for _, row := range rows {
		out = append(out, toReview(row.CompanyReview, row.OrderNumber))
	}
	return out, r.withAspectRatings(ctx, out)
}

// CountByStatus counts what the filter's channels, rating and locale match in each status. Its status is not looked at
func (r *postgresRepository) CountByStatus(ctx context.Context, f ListFilter) (Counts, error) {
	rows, err := r.queries.CountCompanyReviewsByStatus(ctx, db.CountCompanyReviewsByStatusParams{
		ChannelIds: f.ChannelIDs,
		Rating:     f.rating(),
		Locale:     f.locale(),
	})
	if err != nil {
		return Counts{}, fmt.Errorf("count company reviews: %w", err)
	}
	var out Counts
	for _, row := range rows {
		switch Status(row.Status) {
		case StatusPending:
			out.Pending = int(row.Count)
		case StatusApproved:
			out.Approved = int(row.Count)
		case StatusRejected:
			out.Rejected = int(row.Count)
		}
	}
	return out, nil
}

// Moderate records a decision with who made it, and returns where the review stood before
func (r *postgresRepository) Moderate(ctx context.Context, id uuid.UUID, status Status, by auth.Actor, note string) (Status, error) {
	previous, err := r.queries.ModerateCompanyReview(ctx, db.ModerateCompanyReviewParams{
		ID:                       id,
		Status:                   string(status),
		ModeratedBy:              by.AdminID(),
		ModeratedByIntegrationID: by.IntegrationID(),
		ModerationNote:           note,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("moderate company review: %w", err)
	}
	return Status(previous), nil
}

// SetReply stores the company's answer to an approved review. False when the review is not approved, or is not there
func (r *postgresRepository) SetReply(ctx context.Context, id uuid.UUID, by auth.Actor, reply string) (bool, error) {
	n, err := r.queries.SetCompanyReviewReply(ctx, db.SetCompanyReviewReplyParams{
		ID:                     id,
		Reply:                  reply,
		RepliedBy:              by.AdminID(),
		RepliedByIntegrationID: by.IntegrationID(),
	})
	if err != nil {
		return false, fmt.Errorf("answer company review: %w", err)
	}
	return n > 0, nil
}

// ClearReply takes the company's answer back. False when there was none to take
func (r *postgresRepository) ClearReply(ctx context.Context, id uuid.UUID) (bool, error) {
	n, err := r.queries.ClearCompanyReviewReply(ctx, id)
	if err != nil {
		return false, fmt.Errorf("clear company review answer: %w", err)
	}
	return n > 0, nil
}

// --- What the storefront shows ---

// totals is the overall half of a channel's summary: its approved reviews, counted and averaged
type totals struct {
	count        int
	average      float64
	distribution [5]int
}

func (r *postgresRepository) Totals(ctx context.Context, channelID uuid.UUID) (totals, error) {
	row, err := r.queries.CompanyReviewSummary(ctx, channelID)
	if err != nil {
		return totals{}, fmt.Errorf("company review summary: %w", err)
	}
	return totals{
		count:        int(row.Count),
		average:      row.Average,
		distribution: [5]int{int(row.Stars1), int(row.Stars2), int(row.Stars3), int(row.Stars4), int(row.Stars5)},
	}, nil
}

// AspectAverages returns the average and the number of ratings of each active aspect that approved reviews rated
func (r *postgresRepository) AspectAverages(ctx context.Context, channelID uuid.UUID) (map[uuid.UUID]AspectAverage, error) {
	rows, err := r.queries.CompanyReviewAspectAverages(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("company review aspect averages: %w", err)
	}
	out := make(map[uuid.UUID]AspectAverage, len(rows))
	for _, row := range rows {
		average := row.Average
		out[row.AspectID] = AspectAverage{Average: &average, Count: int(row.Count)}
	}
	return out, nil
}

// ListApproved returns one page of a channel's approved reviews, newest first, with their aspect ratings
func (r *postgresRepository) ListApproved(ctx context.Context, channelID uuid.UUID, limit, offset int) ([]Review, error) {
	rows, err := r.queries.ListApprovedCompanyReviews(ctx, db.ListApprovedCompanyReviewsParams{
		ChannelID: channelID,
		RowLimit:  int32(limit),  //nolint:gosec // held to a page by the service
		RowOffset: int32(offset), //nolint:gosec // an offset past the list returns nothing
	})
	if err != nil {
		return nil, fmt.Errorf("list approved company reviews: %w", err)
	}
	out := make([]Review, 0, len(rows))
	for _, row := range rows {
		out = append(out, toReview(row.CompanyReview, row.OrderNumber))
	}
	return out, r.withAspectRatings(ctx, out)
}
