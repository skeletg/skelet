// Package review owns the product-review domain - an operator-curated question library, per-product-type assignments, customer reviews with per-question answers and media, and an admin moderation queue
// Question prompts localize through review_question_content, a sparse PK on (question_id, locale); customer-authored answer bodies don't
package review

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/permission"
)

func init() {
	permission.RegisterGroup(permission.Group{
		Slug:      "reviews",
		Name:      "Reviews",
		SortOrder: 75,
	})
	permission.Register(permission.Definition{
		Group: "reviews", Slug: "reviews.view", Name: "View Reviews", SortOrder: 1,
	})
	permission.Register(permission.Definition{
		Group: "reviews", Slug: "reviews.manage", Name: "Manage Review Questions", SortOrder: 2,
	})
	permission.Register(permission.Definition{
		Group: "reviews", Slug: "reviews.moderate", Name: "Moderate Reviews",
		Description: "Approve, reject and edit customer reviews before they reach the storefront. Separate from reviews.manage so a moderator can clear the queue without reaching review settings or questions.",
		SortOrder:   3,
	})
}

// The kind of answer a question asks for - TEXT with a CHECK in Postgres
type InputType string

const (
	InputTypeRating1To5 InputType = "rating_1_5"
	InputTypeYesNo      InputType = "yes_no"
	InputTypeFreeText   InputType = "free_text"
)

func (t InputType) IsValid() bool {
	switch t {
	case InputTypeRating1To5, InputTypeYesNo, InputTypeFreeText:
		return true
	}
	return false
}

// A review's moderation state - new reviews land 'pending' and only 'approved' surfaces on the storefront
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
)

func (s Status) IsValid() bool {
	switch s {
	case StatusPending, StatusApproved, StatusRejected:
		return true
	}
	return false
}

// The order a published list comes in - a rating is the mean of a review's rating answers, and a review with none sorts last
type Sort string

const (
	SortNewest  Sort = "newest"
	SortOldest  Sort = "oldest"
	SortHighest Sort = "highest"
	SortLowest  Sort = "lowest"
)

// A page of a published list - the order and the media filter are applied before the page is cut, so both hold across pages
type ListOptions struct {
	Limit     int32
	Offset    int32
	Sort      Sort
	MediaOnly bool
}

// One operator-curated question assigned to product types - the locale-sensitive label and help_text live in QuestionContent, the rest is invariant
type Question struct {
	ID           uuid.UUID
	Slug         string
	InputType    InputType
	IsRequired   bool
	AllowComment bool
	SortOrder    int32
	// Content is the prompt for one requested locale and AllContent holds every translation - both can be empty on a raw row read
	Content    *QuestionContent
	AllContent []QuestionContent
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type QuestionContent struct {
	QuestionID uuid.UUID
	Locale     string
	Label      string
	HelpText   string
	UpdatedAt  time.Time
}

// One (product_type, question) junction row - SortOrder orders the questions in the storefront review form
type Assignment struct {
	ProductTypeID uuid.UUID
	QuestionID    uuid.UUID
	SortOrder     int32
}

// The customer-authored review header, with answers and media loaded separately - the author is exactly one of CustomerID or GuestName, enforced by reviews_author_present_chk
type Review struct {
	ID         uuid.UUID
	ProductID  uuid.UUID
	CustomerID *uuid.UUID
	// Guest submissions only - GuestEmail is admin-visible and never reaches the storefront
	GuestName              string
	GuestEmail             string
	ChannelID              uuid.UUID
	Locale                 string
	Title                  string
	Body                   string
	IsVerifiedPurchase     bool
	Status                 Status
	SubmittedAt            time.Time
	ModeratedAt            *time.Time
	ModeratedBy            *uuid.UUID
	ModeratedByIntegration *uuid.UUID
	ModeratorNote          string
	// The AI moderation verdict, a suggestion that never changes Status - a coarse flag where "" is unchecked, then "genuine" or "flagged"
	ModerationLabel     string
	ModerationReason    string
	ModerationCheckedAt *time.Time
	// AI-assigned or moderator-overridden topic slugs, empty meaning uncategorized - a review can carry several, set in the same pass as moderation
	CategorySlugs []string
	// AI-assigned or overridden concern slugs like profanity and spam, empty for none
	ModerationTags  []string
	MerchantReply   string
	MerchantReplyAt *time.Time
	MerchantReplyBy *uuid.UUID
	// Answers and Media are hydrated by GetReviewWithDetails or the front resolver, empty on a raw row
	Answers []Answer
	Media   []Media
}

// One (review, question) cell - which of RatingValue, BoolValue or TextValue is meaningful depends on InputType, though comment-allowing questions carry text too
type Answer struct {
	ReviewID    uuid.UUID
	QuestionID  uuid.UUID
	RatingValue *int16
	BoolValue   *bool
	TextValue   string
}

// One review attachment - ObjectKey and MimeType are denormalized from the media asset for cheap reads
type Media struct {
	ID        uuid.UUID
	ReviewID  uuid.UUID
	AssetID   uuid.UUID
	SortOrder int32
	CreatedAt time.Time
	ObjectKey string
	MimeType  string
	Width     *int32
	Height    *int32
	SizeBytes int64
	// Out of public reach: the review was rejected, and the file has no address
	Private bool
}

type CreateQuestionInput struct {
	Slug         string
	InputType    InputType
	IsRequired   bool
	AllowComment bool
	SortOrder    int32
}

type UpdateQuestionInput struct {
	ID           uuid.UUID
	IsRequired   bool
	AllowComment bool
	SortOrder    int32
}

type QuestionContentInput struct {
	QuestionID uuid.UUID
	Locale     string
	Label      string
	HelpText   string
}

// An operator-curated topic the AI classifies reviews into, separate from the moderation label - global, and the Description steers the classifier
type Category struct {
	ID          uuid.UUID
	Slug        string
	Name        string
	Description string
	IsActive    bool
	SortOrder   int32
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type CreateCategoryInput struct {
	Slug        string
	Name        string
	Description string
	IsActive    bool
	SortOrder   int32
}

type UpdateCategoryInput struct {
	ID          uuid.UUID
	Name        string
	Description string
	IsActive    bool
	SortOrder   int32
}

// An operator-curated moderation concern the AI can flag - profanity, off-topic, spam - Global, several per review, and the Description steers the classifier
type ModerationTag struct {
	ID          uuid.UUID
	Slug        string
	Name        string
	Description string
	IsActive    bool
	SortOrder   int32
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type CreateModerationTagInput struct {
	Slug        string
	Name        string
	Description string
	IsActive    bool
	SortOrder   int32
}

type UpdateModerationTagInput struct {
	ID          uuid.UUID
	Name        string
	Description string
	IsActive    bool
	SortOrder   int32
}

type AnswerInput struct {
	QuestionID  uuid.UUID
	RatingValue *int16
	BoolValue   *bool
	TextValue   string
}

type SubmitReviewInput struct {
	ProductID uuid.UUID
	// Exactly one of CustomerID or GuestName - a nil CustomerID under require_authentication=true is rejected with ErrGuestNotAllowed
	CustomerID    *uuid.UUID
	GuestName     string
	GuestEmail    string
	ChannelID     uuid.UUID
	Locale        string
	Title         string
	Body          string
	Answers       []AnswerInput
	MediaAssetIDs []uuid.UUID
}

type ListReviewsFilter struct {
	Status    []Status
	ProductID *uuid.UUID
	// Scopes to an admin's permitted channels - nil is no filter while a non-nil, even empty, slice restricts, so no permitted channels yields an empty page
	// Set from the resolver's PermittedChannels, never from client input
	ChannelIDs []uuid.UUID
	// Filters to reviews in any of these categories, client-supplied, with nil or empty meaning no filter
	CategorySlugs []string
	// The language a review was written in, "" for any
	Locale string
}

// The storefront review summary card - count, overall mean, the 5-bucket distribution and per-question means
type Aggregates struct {
	// Every approved review, rated or not, so it agrees with the list under the card
	Count int
	// Over the reviews that carry a rating - nil when none does
	OverallAverage *float64
	// Distribution[i] counts reviews whose own rating rounds to i+1 stars, so [0] is 1 star and [4] is 5 - always 5 entries, and only rated reviews are in it
	Distribution [5]int
	PerQuestion  []QuestionAverage
}

type QuestionAverage struct {
	QuestionID uuid.UUID
	Average    float64
	Count      int
}

// The cached AI "what customers say" summary, served verbatim with no AI call at render - one per language the channel sells in
type SummaryKey struct {
	ProductID uuid.UUID
	ChannelID uuid.UUID
	Locale    string
}

type ProductReviewSummary struct {
	ProductID   uuid.UUID
	Locale      string
	Summary     string
	ReviewCount int
	IsStale     bool
	GeneratedAt *time.Time
	UpdatedAt   time.Time
}

var (
	ErrNotFound          = errors.New("review: not found")
	ErrQuestionNotFound  = errors.New("review: question not found")
	ErrCategoryNotFound  = errors.New("review: category not found")
	ErrTagNotFound       = errors.New("review: moderation tag not found")
	ErrSlugTaken         = errors.New("review: slug already exists")
	ErrInvalidInputType  = errors.New("review: invalid input type")
	ErrInvalidStatus     = errors.New("review: invalid status")
	ErrAlreadyReviewed   = errors.New("review: customer already reviewed this product")
	ErrNotPurchased      = errors.New("review: customer has not purchased this product")
	ErrGuestNotAllowed   = errors.New("review: guest submissions are disabled")
	ErrGuestNameRequired = errors.New("review: guest reviewers must supply a name")
	ErrAnswerOutOfRange  = errors.New("review: rating must be between 1 and 5")
	ErrMissingRequired   = errors.New("review: a required question is missing an answer")
	ErrUnknownQuestion   = errors.New("review: answer references a question not assigned to this product type")
	ErrInvalidVote       = errors.New("review: vote value must be -1, 0, or 1")
	ErrInvalidVoter      = errors.New("review: vote requires exactly one of customer or anon token")
	ErrVoteAuthRequired  = errors.New("review: voting is restricted to signed-in customers")
	ErrFieldTooLong      = errors.New("review: a text field exceeds its maximum length")
	ErrAnswerMissing     = errors.New("review: an answer carries no value for its question")
	ErrLocaleRequired    = errors.New("review: a translation needs a locale")
	ErrLastTranslation   = errors.New("review: a question keeps at least one translation")
	ErrTooManyFiles      = errors.New("review: a review carries at most ten files")
	// Under the media library's own code for a file that was not uploaded for this: to the shopper it is the same refusal,
	// whichever side found it
	ErrMediaHeldElsewhere = errors.New("review: that file belongs to another review")
)

// How many files one review carries. Each one named costs a database read and a read of the stored file, so the list is
// bounded before any of them is looked at
const MaxMediaFiles = 10

// MediaFiles is what a review asks of the media library. Accept takes a file uploaded for productID's reviews out of
// staging: it has arrived, it is the type it was declared as, and from here on it has an address. A file accepted before is
// accepted again. Its refusals carry the library's own codes and reach the shopper as they are
// Place puts a file where its review's standing calls for: out of public reach when private, back at its address
// otherwise. Nothing to do, and no error, on an install with no private store
type MediaFiles interface {
	Accept(ctx context.Context, productID, assetID uuid.UUID) error
	Place(ctx context.Context, assetID uuid.UUID, private bool) error
}

// MediaPlacement is where one of a review's files is, and where it belongs
type MediaPlacement struct {
	AssetID      uuid.UUID
	Private      bool
	WantsPrivate bool
}

// MediaHolder is a review that has a file attached
type MediaHolder struct {
	AssetID    uuid.UUID
	ReviewID   uuid.UUID
	ProductID  uuid.UUID
	CustomerID *uuid.UUID
}

// Server-side length caps, the backstop against a client bypassing the storefront form's limits and abusing storage with oversized payloads
// Counted in characters, as the form counts them - a byte count would cut a Cyrillic or CJK title at half or a third of what the form allows
const (
	MaxReviewTitleLen = 200
	MaxReviewBodyLen  = 5000
	MaxGuestNameLen   = 120
	MaxGuestEmailLen  = 254
	MaxAnswerTextLen  = 2000
)

// Enforces the caps above - pure, so it's unit-tested directly
func validateFieldLengths(in SubmitReviewInput) error {
	if utf8.RuneCountInString(in.Title) > MaxReviewTitleLen ||
		utf8.RuneCountInString(in.Body) > MaxReviewBodyLen ||
		utf8.RuneCountInString(in.GuestName) > MaxGuestNameLen ||
		utf8.RuneCountInString(in.GuestEmail) > MaxGuestEmailLen {
		return ErrFieldTooLong
	}
	for _, a := range in.Answers {
		if utf8.RuneCountInString(a.TextValue) > MaxAnswerTextLen {
			return ErrFieldTooLong
		}
	}
	return nil
}

type VoteCounts struct {
	Helpful    int
	NotHelpful int
}

// A vote's identity, exactly one of CustomerID or AnonToken or else ErrInvalidVoter - AnonToken is a storefront cookie, not authenticated, just stable enough to debounce double-clicks from one browser
type Voter struct {
	CustomerID *uuid.UUID
	AnonToken  *uuid.UUID
}

func (v Voter) IsAnon() bool      { return v.CustomerID == nil && v.AnonToken != nil }
func (v Voter) IsCustomer() bool  { return v.CustomerID != nil && v.AnonToken == nil }
func (v Voter) IsValid() bool     { return v.IsAnon() != v.IsCustomer() }
func (v Voter) IsAnonymous() bool { return v.IsAnon() }

// The review persistence boundary, returning domain types rather than DB rows - service callers compose these into transactions through lib/txrunner.Manager
