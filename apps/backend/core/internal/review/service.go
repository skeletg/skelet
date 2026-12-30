package review

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/ai"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// Resolves the global default content locale - localized question reads fall back to it when the requested locale has no content row
type DefaultLocaleProvider interface {
	DefaultLocale(ctx context.Context) (string, error)
}

// The slim view of locale.Service a translation write needs - nil skips the pre-check
type LocaleValidator interface {
	EnsureExists(ctx context.Context, code string) error
}

// The languages a channel sells in, its default first - what a product's summaries are written in
type ChannelLocaleProvider interface {
	ChannelLocales(ctx context.Context, channelID uuid.UUID) ([]string, error)
}

// Names a product for a prompt, "" when it can't - a summary reads better when the model knows what the reviews are about
type ProductNamer interface {
	ProductName(ctx context.Context, productID uuid.UUID, locale string) string
}

// Wraps multi-row operations in transactions, so a submit writes header, answers and media atomically, and emits events - optional deps attach through SetX so main.go wiring stays linear
type Service struct {
	repo *postgresRepository
	tx   *txrunner.Manager
	// cfg optional - nil (tests, CLI) uses strict defaults (auth + verified purchase required)
	cfg *config.Service
	// bus optional - nil (CLI, tests) means submit/approve/reject publish nothing
	bus *events.Bus
	// defaultLocale optional - nil skips the default-locale fallback
	defaultLocale DefaultLocaleProvider
	// ai optional - nil (or AI disabled) makes classify/summary/reply-draft inert
	ai *ai.Service
	// remoteAggs sources aggregates from an external platform when wired (remote.go)
	remoteAggs RemoteAggregateSource
	// locales optional - nil accepts any locale code on a translation
	locales LocaleValidator
	// channelLocales optional - nil keeps summaries to the locales that already have one
	channelLocales ChannelLocaleProvider
	// products optional - nil leaves a summary prompt without the product's name
	products ProductNamer
	// media optional - nil (the CLI, most tests) refuses a submission that names files, since nothing could accept them
	media MediaFiles
}

func NewService(repo *postgresRepository, txMgr *txrunner.Manager) *Service {
	return &Service{repo: repo, tx: txMgr}
}

// SetConfigService is optional - omitting it leaves the service on strict defaults
func (s *Service) SetConfigService(c *config.Service) {
	s.cfg = c
}

// SetEventBus is optional - omitting it makes Submit/Approve/Reject silent
func (s *Service) SetEventBus(b *events.Bus) {
	s.bus = b
}

// SetDefaultLocaleProvider is optional - omitting it disables the default-locale fallback
func (s *Service) SetDefaultLocaleProvider(p DefaultLocaleProvider) {
	s.defaultLocale = p
}

// SetAIService is optional - omitting it (or AI disabled) makes the AI features inert
func (s *Service) SetAIService(a *ai.Service) {
	s.ai = a
}

func (s *Service) SetLocaleValidator(v LocaleValidator) { s.locales = v }

func (s *Service) SetChannelLocaleProvider(p ChannelLocaleProvider) { s.channelLocales = p }

func (s *Service) SetProductNamer(p ProductNamer) { s.products = p }

func (s *Service) SetMediaFiles(m MediaFiles) { s.media = m }

// minReviewsForSummary - below this a product gets no AI summary (too few opinions, not worth the cost)
const minReviewsForSummary = 3

func (s *Service) aiReady(ctx context.Context) bool {
	return s.ai != nil && s.ai.Available(ctx)
}

// resolveDefaultLocale returns the global default locale, or "" with no provider / on error
func (s *Service) resolveDefaultLocale(ctx context.Context) string {
	if s.defaultLocale == nil {
		return ""
	}
	code, err := s.defaultLocale.DefaultLocale(ctx)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(code)
}

// Policy is the current review-submission knob state, so resolvers can short-circuit early
type Policy struct {
	RequireAuthentication   bool
	RequireVerifiedPurchase bool
	// RequireAuthenticationToVote - true (default) only signed-in vote, false allows cookie-debounced anon
	RequireAuthenticationToVote bool
}

// Identifies who is voting through the policy chain - customerID is the signed-in customer, rawAnonToken the header token, and a nil secret disables anon voting
// ErrVoteAuthRequired when nothing usable is present and anon voting is off, or the anon token doesn't validate - Centralised so the resolver and dataloader can't drift
func (s *Service) ResolveVoter(ctx context.Context, customerID *uuid.UUID, rawAnonToken string, secret []byte) (Voter, error) {
	if customerID != nil {
		return Voter{CustomerID: customerID}, nil
	}
	if s.ReadPolicy(ctx).RequireAuthenticationToVote {
		return Voter{}, ErrVoteAuthRequired
	}
	if len(secret) == 0 {
		return Voter{}, ErrVoteAuthRequired
	}
	raw := strings.TrimSpace(rawAnonToken)
	if raw == "" {
		return Voter{}, ErrVoteAuthRequired
	}
	tok, err := ParseVoterToken(secret, raw)
	if err != nil {
		return Voter{}, ErrVoteAuthRequired
	}
	return Voter{AnonToken: &tok}, nil
}

// ReadPolicy reads every knob for the request's channel, falling back to strict defaults on any error
func (s *Service) ReadPolicy(ctx context.Context) Policy {
	return s.policyFor(ctx, storeScope(ctx))
}

// The knobs are set per channel, a channel without its own value taking the store-wide one - nil reads the store-wide value
func (s *Service) policyFor(ctx context.Context, channelID *uuid.UUID) Policy {
	p := Policy{RequireAuthentication: true, RequireVerifiedPurchase: true, RequireAuthenticationToVote: true}
	if s.cfg == nil {
		return p
	}
	scope := config.DefaultScope
	if channelID != nil {
		scope = config.Scope{Kind: config.ScopeChannel, ChannelID: channelID}
	}
	if v, err := s.cfg.GetBool(ctx, pathRequireAuthentication, scope); err == nil {
		p.RequireAuthentication = v
	}
	if v, err := s.cfg.GetBool(ctx, pathRequireVerifiedPurchase, scope); err == nil {
		p.RequireVerifiedPurchase = v
	}
	if v, err := s.cfg.GetBool(ctx, pathRequireAuthenticationToVote, scope); err == nil {
		p.RequireAuthenticationToVote = v
	}
	return p
}

// --- Categories ---

func (s *Service) CreateCategory(ctx context.Context, in CreateCategoryInput) (Category, error) {
	in.Slug = strings.TrimSpace(in.Slug)
	if in.Slug == "" {
		return Category{}, apperr.Invalid("review: slug required")
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return Category{}, apperr.Invalid("review: name required")
	}
	return s.repo.CreateCategory(ctx, in)
}

func (s *Service) GetCategory(ctx context.Context, id uuid.UUID) (Category, error) {
	return s.repo.GetCategory(ctx, id)
}

func (s *Service) ListCategories(ctx context.Context) ([]Category, error) {
	return s.repo.ListCategories(ctx)
}

func (s *Service) ListActiveCategories(ctx context.Context) ([]Category, error) {
	return s.repo.ListActiveCategories(ctx)
}

func (s *Service) UpdateCategory(ctx context.Context, in UpdateCategoryInput) (Category, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return Category{}, apperr.Invalid("review: name required")
	}
	return s.repo.UpdateCategory(ctx, in)
}

func (s *Service) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteCategory(ctx, id)
}

// A moderator override of a review's categories, empty clearing them - slugs are validated against the live taxonomy so unknowns can't slip in
func (s *Service) SetReviewCategories(ctx context.Context, reviewID uuid.UUID, slugs []string) (Review, error) {
	cats, err := s.repo.ListCategories(ctx)
	if err != nil {
		return Review{}, err
	}
	known := make(map[string]bool, len(cats))
	for _, c := range cats {
		known[c.Slug] = true
	}
	clean := make([]string, 0, len(slugs))
	seen := map[string]bool{}
	for _, sl := range slugs {
		sl = strings.TrimSpace(sl)
		if sl == "" || seen[sl] || !known[sl] {
			continue
		}
		seen[sl] = true
		clean = append(clean, sl)
	}
	return s.repo.SetReviewCategories(ctx, reviewID, clean)
}

// --- Moderation tags (abstract moderation-concern taxonomy) ---

func (s *Service) CreateModerationTag(ctx context.Context, in CreateModerationTagInput) (ModerationTag, error) {
	in.Slug = strings.TrimSpace(in.Slug)
	if in.Slug == "" {
		return ModerationTag{}, apperr.Invalid("review: slug required")
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return ModerationTag{}, apperr.Invalid("review: name required")
	}
	return s.repo.CreateModerationTag(ctx, in)
}

func (s *Service) GetModerationTag(ctx context.Context, id uuid.UUID) (ModerationTag, error) {
	return s.repo.GetModerationTag(ctx, id)
}

func (s *Service) ListModerationTags(ctx context.Context) ([]ModerationTag, error) {
	return s.repo.ListModerationTags(ctx)
}

func (s *Service) ListActiveModerationTags(ctx context.Context) ([]ModerationTag, error) {
	return s.repo.ListActiveModerationTags(ctx)
}

func (s *Service) UpdateModerationTag(ctx context.Context, in UpdateModerationTagInput) (ModerationTag, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return ModerationTag{}, apperr.Invalid("review: name required")
	}
	return s.repo.UpdateModerationTag(ctx, in)
}

func (s *Service) DeleteModerationTag(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteModerationTag(ctx, id)
}

// A moderator override of a review's tags, empty clearing them, validated against the live taxonomy - independent of the AI label
func (s *Service) SetReviewModerationTags(ctx context.Context, reviewID uuid.UUID, slugs []string) (Review, error) {
	tags, err := s.repo.ListModerationTags(ctx)
	if err != nil {
		return Review{}, err
	}
	known := make(map[string]bool, len(tags))
	for _, t := range tags {
		known[t.Slug] = true
	}
	clean := make([]string, 0, len(slugs))
	seen := map[string]bool{}
	for _, s := range slugs {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] || !known[s] {
			continue
		}
		seen[s] = true
		clean = append(clean, s)
	}
	return s.repo.SetReviewModerationTags(ctx, reviewID, clean)
}

// --- Questions ---

func (s *Service) CreateQuestion(ctx context.Context, in CreateQuestionInput) (Question, error) {
	in.Slug = strings.TrimSpace(in.Slug)
	if in.Slug == "" {
		return Question{}, apperr.Invalid("review: slug required")
	}
	if !in.InputType.IsValid() {
		return Question{}, ErrInvalidInputType
	}
	return s.repo.CreateQuestion(ctx, in)
}

func (s *Service) GetQuestion(ctx context.Context, id uuid.UUID) (Question, error) {
	return s.repo.GetQuestion(ctx, id)
}

// The batched DataLoader lookup - AllContent isn't hydrated, since translations stay on the single-id GetQuestion path
func (s *Service) GetQuestionsByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Question, error) {
	return s.repo.GetQuestionsByIDs(ctx, ids)
}

func (s *Service) ListQuestions(ctx context.Context) ([]Question, error) {
	return s.repo.ListQuestions(ctx)
}

func (s *Service) UpdateQuestion(ctx context.Context, in UpdateQuestionInput) (Question, error) {
	return s.repo.UpdateQuestion(ctx, in)
}

func (s *Service) DeleteQuestion(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteQuestion(ctx, id)
}

// A translation is stored under the locale's canonical code, which must be one the install has - a code in another case would never be read back, and one that doesn't exist would never be asked for
func (s *Service) UpsertQuestionContent(ctx context.Context, in QuestionContentInput) (QuestionContent, error) {
	in.Locale = normalizeLocale(in.Locale)
	if in.Locale == "" {
		return QuestionContent{}, ErrLocaleRequired
	}
	in.Label = strings.TrimSpace(in.Label)
	if in.Label == "" {
		return QuestionContent{}, apperr.Invalid("review: label required")
	}
	if s.locales != nil {
		if err := s.locales.EnsureExists(ctx, in.Locale); err != nil {
			return QuestionContent{}, err
		}
	}
	return s.repo.UpsertQuestionContent(ctx, in)
}

// Removes one locale's wording of a question, which then reads in whatever that locale falls back to - false when there was none
// The last wording stays: without one the question would show its slug to shoppers
func (s *Service) DeleteQuestionContent(ctx context.Context, questionID uuid.UUID, locale string) (bool, error) {
	locale = normalizeLocale(locale)
	if locale == "" {
		return false, ErrLocaleRequired
	}
	all, err := s.repo.ListQuestionContent(ctx, questionID)
	if err != nil {
		return false, err
	}
	has := slices.ContainsFunc(all, func(c QuestionContent) bool { return normalizeLocale(c.Locale) == locale })
	if !has {
		return false, nil
	}
	if len(all) == 1 {
		return false, ErrLastTranslation
	}
	// A row written before locales were stored canonically may carry another case
	for _, c := range all {
		if normalizeLocale(c.Locale) == locale {
			if _, err := s.repo.DeleteQuestionContent(ctx, questionID, c.Locale); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

func normalizeLocale(code string) string { return strings.ToLower(strings.TrimSpace(code)) }

// --- Assignments ---

func (s *Service) AssignQuestionToProductType(ctx context.Context, productTypeID, questionID uuid.UUID, sortOrder int32) error {
	return s.repo.AssignQuestion(ctx, productTypeID, questionID, sortOrder)
}

func (s *Service) UnassignQuestionFromProductType(ctx context.Context, productTypeID, questionID uuid.UUID) error {
	_, err := s.repo.UnassignQuestion(ctx, productTypeID, questionID)
	return err
}

func (s *Service) ListAssignedQuestions(ctx context.Context, productTypeID uuid.UUID) ([]Question, error) {
	questions, err := s.repo.ListAssignedQuestions(ctx, productTypeID)
	if err != nil {
		return nil, err
	}
	return questions, nil
}

// Loads the assigned questions and hydrates each with its label and help_text in the locale, down the fallback order of localeChain
// A question worded in none of them falls back to its slug, so the storefront never renders a blank prompt
func (s *Service) ListAssignedQuestionsLocalized(ctx context.Context, productTypeID uuid.UUID, locale string) ([]Question, error) {
	questions, err := s.repo.ListAssignedQuestions(ctx, productTypeID)
	if err != nil {
		return nil, err
	}
	return s.LocalizeQuestions(ctx, questions, locale)
}

// Where a locale's wording is looked for, in order: the locale itself, its language ("de" for "de-at"), the request channel's default, then the install's - the same ladder the rest of a storefront page reads its content down
func (s *Service) localeChain(ctx context.Context, locale string) []string {
	var chain []string
	add := func(code string) {
		if code = normalizeLocale(code); code != "" && !slices.Contains(chain, code) {
			chain = append(chain, code)
		}
	}
	add(locale)
	if language, _, regional := strings.Cut(normalizeLocale(locale), "-"); regional {
		add(language)
	}
	if sv, ok := channel.FromContext(ctx); ok && sv != nil {
		add(sv.DefaultLocale)
	}
	add(s.resolveDefaultLocale(ctx))
	return chain
}

// Sets Content on each question to its wording in the first locale of the chain that has one
func (s *Service) LocalizeQuestions(ctx context.Context, questions []Question, locale string) ([]Question, error) {
	if len(questions) == 0 {
		return questions, nil
	}
	ids := make([]uuid.UUID, len(questions))
	for i, q := range questions {
		ids[i] = q.ID
	}
	chain := s.localeChain(ctx, locale)
	contents, err := s.repo.ListQuestionContentInLocales(ctx, ids, chain)
	if err != nil {
		return nil, err
	}
	for i := range questions {
		questions[i].Content = pickContent(contents[questions[i].ID], chain)
		if questions[i].Content == nil {
			questions[i].Content = &QuestionContent{
				QuestionID: questions[i].ID,
				Locale:     normalizeLocale(locale),
				Label:      questions[i].Slug, // fallback so prompts are never blank
			}
		}
	}
	return questions, nil
}

func pickContent(have []QuestionContent, chain []string) *QuestionContent {
	for _, code := range chain {
		for i := range have {
			if normalizeLocale(have[i].Locale) == code {
				return &have[i]
			}
		}
	}
	return nil
}

// --- Reviews ---

// Creates or replaces a review in one transaction, flushing header, answers and media together
// With a CustomerID it's authenticated and replaces on resubmit through the unique partial index, and verified-purchase is computed and persisted regardless of policy, so a later toggle has a correct discriminator Without one it's a guest, allowed only when require_authentication is false - never verified, and with no stable identity, so resubmits are new rows
func (s *Service) SubmitReview(ctx context.Context, productTypeID uuid.UUID, in SubmitReviewInput) (Review, error) {
	policy := s.policyFor(ctx, &in.ChannelID)
	isGuest := in.CustomerID == nil

	if isGuest {
		if policy.RequireAuthentication {
			return Review{}, ErrGuestNotAllowed
		}
		in.GuestName = strings.TrimSpace(in.GuestName)
		if in.GuestName == "" {
			return Review{}, ErrGuestNameRequired
		}
		in.GuestEmail = strings.TrimSpace(in.GuestEmail)
	}

	// Server-side length backstop against the bypass-the-form path - trim again so direct callers are covered, not just the resolver edge
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	in.Locale = strings.TrimSpace(in.Locale)
	for i := range in.Answers {
		in.Answers[i].TextValue = strings.TrimSpace(in.Answers[i].TextValue)
	}
	if err := validateFieldLengths(in); err != nil {
		return Review{}, err
	}
	// The same file named twice is named once, and the count is taken before any file is looked up
	in.MediaAssetIDs = distinctIDs(in.MediaAssetIDs)
	if len(in.MediaAssetIDs) > MaxMediaFiles {
		return Review{}, ErrTooManyFiles
	}

	// Verified-purchase only applies to the authenticated path - guests are always !purchased
	var purchased bool
	if !isGuest {
		var err error
		purchased, err = s.repo.HasCustomerPurchased(ctx, *in.CustomerID, in.ProductID)
		if err != nil {
			return Review{}, err
		}
		if policy.RequireVerifiedPurchase && !purchased {
			return Review{}, ErrNotPurchased
		}
	}

	// Validate answers against the questions this review is asked - unknown IDs are rejected so a customer can't answer questions not on the form
	assigned, err := s.repo.ListAssignedQuestions(ctx, productTypeID)
	if err != nil {
		return Review{}, err
	}
	allowed := make(map[uuid.UUID]Question, len(assigned))
	for _, q := range assigned {
		allowed[q.ID] = q
	}
	provided := make(map[uuid.UUID]struct{}, len(in.Answers))
	for _, a := range in.Answers {
		q, ok := allowed[a.QuestionID]
		if !ok {
			return Review{}, ErrUnknownQuestion
		}
		provided[a.QuestionID] = struct{}{}
		// Type-specific shape check
		switch q.InputType {
		case InputTypeRating1To5:
			if a.RatingValue == nil || *a.RatingValue < 1 || *a.RatingValue > 5 {
				return Review{}, ErrAnswerOutOfRange
			}
		case InputTypeYesNo:
			if a.BoolValue == nil {
				return Review{}, fmt.Errorf("%w: %s", ErrAnswerMissing, q.Slug)
			}
		case InputTypeFreeText:
			if a.TextValue == "" {
				return Review{}, fmt.Errorf("%w: %s", ErrAnswerMissing, q.Slug)
			}
		}
	}
	// Required questions must all be answered
	for _, q := range assigned {
		if !q.IsRequired {
			continue
		}
		if _, ok := provided[q.ID]; !ok {
			return Review{}, fmt.Errorf("%w: %s", ErrMissingRequired, q.Slug)
		}
	}

	// Pre-commit hook, sync and able to abort or auto-moderate - status starts pending, a spam plugin can flip it through the pointer, and the mutated values flow into the row below
	proposedStatus := StatusPending
	var proposedTags []string
	if s.bus != nil {
		submitting := &Submitting{
			ProductID:  in.ProductID,
			ChannelID:  in.ChannelID,
			CustomerID: in.CustomerID,
			GuestEmail: in.GuestEmail,
			Locale:     in.Locale,
			Title:      in.Title,
			Body:       in.Body,
			Status:     &proposedStatus,
			Tags:       &proposedTags,
		}
		if err := s.bus.PublishSync(ctx, submitting); err != nil {
			return Review{}, fmt.Errorf("review rejected: %w", err)
		}
	}

	// Last before the write, so a submission refused for anything above publishes nothing
	if err := s.acceptMedia(ctx, in); err != nil {
		return Review{}, err
	}

	var out Review
	// A rewrite takes a published review off the storefront until it is moderated again, which changes what the summary was written from
	var wasPublished bool
	err = s.tx.InTransaction(ctx, func(t *sql.Tx) error {
		repo := s.repo.WithTx(t)
		var rev Review
		var err error
		if isGuest {
			// Guests can't be deduped (no stable identity) - each submission is a fresh row
			rev, err = repo.CreateReview(ctx, Review{
				ProductID:          in.ProductID,
				CustomerID:         nil,
				GuestName:          in.GuestName,
				GuestEmail:         in.GuestEmail,
				ChannelID:          in.ChannelID,
				Locale:             in.Locale,
				Title:              in.Title,
				Body:               in.Body,
				IsVerifiedPurchase: false,
				Status:             proposedStatus,
			})
			if err != nil {
				return err
			}
		} else {
			// Replace-on-resubmit - the header takes the new words, the language they are now in and the status the hook settled on, moderation starts over, and the old answers and media are wiped so the new submission is the only state
			existing, lookupErr := repo.GetReviewByCustomerAndProduct(ctx, *in.CustomerID, in.ProductID)
			switch {
			case lookupErr == nil:
				wasPublished = existing.Status == StatusApproved
				rev, err = repo.UpdateReviewHeader(ctx, existing.ID, Review{
					Title:              in.Title,
					Body:               in.Body,
					Locale:             in.Locale,
					IsVerifiedPurchase: purchased,
					Status:             proposedStatus,
				})
				if err != nil {
					return err
				}
				if err := repo.DeleteAnswers(ctx, rev.ID); err != nil {
					return err
				}
				if err := repo.DeleteMedia(ctx, rev.ID); err != nil {
					return err
				}
			case errors.Is(lookupErr, ErrNotFound):
				rev, err = repo.CreateReview(ctx, Review{
					ProductID:          in.ProductID,
					CustomerID:         in.CustomerID,
					ChannelID:          in.ChannelID,
					Locale:             in.Locale,
					Title:              in.Title,
					Body:               in.Body,
					IsVerifiedPurchase: purchased,
					Status:             proposedStatus,
				})
				if err != nil {
					return err
				}
			default:
				return lookupErr
			}
		}
		for _, a := range in.Answers {
			if err := repo.UpsertAnswer(ctx, Answer{
				ReviewID:    rev.ID,
				QuestionID:  a.QuestionID,
				RatingValue: a.RatingValue,
				BoolValue:   a.BoolValue,
				TextValue:   a.TextValue,
			}); err != nil {
				return err
			}
		}
		for i, assetID := range in.MediaAssetIDs {
			if _, err := repo.InsertMedia(ctx, rev.ID, assetID, int32(i)); err != nil {
				return err
			}
		}
		out = rev
		return nil
	})
	if err != nil {
		return Review{}, err
	}
	if wasPublished || out.Status == StatusApproved {
		applog.Survived(ctx, s.MarkSummaryStale(ctx, out.ProductID, out.ChannelID), "review summary not marked stale", "product_id", out.ProductID, "channel_id", out.ChannelID)
	}
	// A submission the hook rejected outright never passes a moderator, so nothing else would take its files down
	if out.Status == StatusRejected && len(in.MediaAssetIDs) > 0 {
		if err := s.PlaceMedia(ctx, out.ID); err != nil {
			slog.WarnContext(ctx, "review: a rejected submission's media is still public", "review_id", out.ID, "err", err)
		}
	}
	if s.bus != nil {
		s.bus.Publish(ctx, &Submitted{
			ReviewID:   out.ID,
			ProductID:  out.ProductID,
			ChannelID:  out.ChannelID,
			CustomerID: out.CustomerID,
			Status:     out.Status,
			Tags:       proposedTags,
		})
	}
	return out, nil
}

// A list of ids with each one once, in the order first named
func distinctIDs(ids []uuid.UUID) []uuid.UUID {
	if len(ids) < 2 {
		return ids
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

var errNoMediaFiles = apperr.Unavailable("review: this service was built without a media library, so a review cannot carry files")

// What a submission's files have to pass before any of them is attached. Nobody else's review may hold one: a file on
// another customer's review, on a guest's, or on a review of another product is not this submission's to name, however
// its id was come by. A file on the review being rewritten stays where it is. Then each is accepted out of staging - and
// one accepted on an earlier try, by a submission that was then refused for something else, is accepted again
func (s *Service) acceptMedia(ctx context.Context, in SubmitReviewInput) error {
	if len(in.MediaAssetIDs) == 0 {
		return nil
	}
	if s.media == nil {
		return errNoMediaFiles
	}
	holders, err := s.repo.MediaHolders(ctx, in.MediaAssetIDs)
	if err != nil {
		return err
	}
	for _, h := range holders {
		own := in.CustomerID != nil && h.CustomerID != nil && *h.CustomerID == *in.CustomerID && h.ProductID == in.ProductID
		if !own {
			return ErrMediaHeldElsewhere
		}
	}
	for _, id := range in.MediaAssetIDs {
		if err := s.media.Accept(ctx, in.ProductID, id); err != nil {
			return err
		}
	}
	return nil
}

// A rejected review's media leaves the media store, and an approved one's comes back, before the decision is answered:
// whoever made it is told where the files now are, and a rejected photo is not at its address a moment longer. The
// decision is already recorded and stands whatever happens here - a file that could not be moved is logged, and the
// review-media-placement job moves it
func (s *Service) placeAfterDecision(ctx context.Context, reviewID uuid.UUID) {
	if err := s.PlaceMedia(ctx, reviewID); err != nil {
		slog.WarnContext(ctx, "review: media left where the decision does not put it, for the placement job", "review_id", reviewID, "err", err)
	}
}

// PlaceMedia puts a review's files where its standing calls for: out of the media store while it is rejected, back at
// their addresses when it is not. It never undoes a decision: whatever it could not move it leaves for
// PlaceMediaOutOfPlace
func (s *Service) PlaceMedia(ctx context.Context, reviewID uuid.UUID) error {
	if s.media == nil {
		return nil
	}
	files, err := s.repo.MediaPlacement(ctx, reviewID)
	if err != nil {
		return err
	}
	var failed []error
	for _, f := range files {
		if f.Private == f.WantsPrivate {
			continue
		}
		if err := s.media.Place(ctx, f.AssetID, f.WantsPrivate); err != nil {
			failed = append(failed, fmt.Errorf("file %s: %w", f.AssetID, err))
		}
	}
	return errors.Join(failed...)
}

const mediaPlacementBatch = 200

// PlaceMediaOutOfPlace finishes what PlaceMedia could not: every file that is still public under a rejected review, or
// still private under one that is not. A file that will not move is logged and passed over, so the ones after it are not
// kept waiting on it. Reports how many it moved
func (s *Service) PlaceMediaOutOfPlace(ctx context.Context) (int, error) {
	if s.media == nil {
		return 0, nil
	}
	moved, failed := 0, 0
	var after uuid.UUID
	for {
		files, err := s.repo.MediaOutOfPlace(ctx, after, mediaPlacementBatch)
		if err != nil {
			return moved, err
		}
		for _, f := range files {
			after = f.AssetID
			if err := s.media.Place(ctx, f.AssetID, f.WantsPrivate); err != nil {
				failed++
				slog.WarnContext(ctx, "review: a file is not where its review puts it", "asset_id", f.AssetID, "wants_private", f.WantsPrivate, "err", err)
				continue
			}
			moved++
		}
		if len(files) < mediaPlacementBatch {
			break
		}
		if err := ctx.Err(); err != nil {
			return moved, err
		}
	}
	if failed > 0 {
		return moved, apperr.Internalf("review media placement: %d files could not be moved", failed)
	}
	return moved, nil
}

func (s *Service) GetReview(ctx context.Context, id uuid.UUID) (Review, error) {
	return s.repo.GetReview(ctx, id)
}

// GetReviewWithDetails returns the header plus answers + media in three round-trips
// The media is what has an address: a file taken out of public reach - the review was rejected - is not in it
func (s *Service) GetReviewWithDetails(ctx context.Context, id uuid.UUID) (Review, error) {
	return s.reviewWithDetails(ctx, id, false)
}

// GetReviewForModeration is the same review as a moderator has it: every file it holds, the private ones marked. Only a
// caller that has checked the reader may view the review should ask for it
func (s *Service) GetReviewForModeration(ctx context.Context, id uuid.UUID) (Review, error) {
	return s.reviewWithDetails(ctx, id, true)
}

func (s *Service) reviewWithDetails(ctx context.Context, id uuid.UUID, includePrivate bool) (Review, error) {
	rev, err := s.repo.GetReview(ctx, id)
	if err != nil {
		return Review{}, err
	}
	answers, err := s.repo.ListAnswers(ctx, id)
	if err != nil {
		return Review{}, err
	}
	media, err := s.repo.ListMedia(ctx, id, includePrivate)
	if err != nil {
		return Review{}, err
	}
	rev.Answers = answers
	rev.Media = media
	return rev, nil
}

// MediaChannels is the channels of the reviews holding a file, for the gate on reading it: none when no review holds it
func (s *Service) MediaChannels(ctx context.Context, assetID uuid.UUID) ([]uuid.UUID, error) {
	return s.repo.MediaChannels(ctx, assetID)
}

// Looks up the (customer, product) row, ErrNotFound when there is none - the storefront uses it for eligibility
func (s *Service) GetReviewByCustomerAndProduct(ctx context.Context, customerID, productID uuid.UUID) (Review, error) {
	return s.repo.GetReviewByCustomerAndProduct(ctx, customerID, productID)
}

// A customer's own review with its answers and media, whatever its status - what the edit form starts from
func (s *Service) GetCustomerReviewWithDetails(ctx context.Context, customerID, productID uuid.UUID) (Review, error) {
	rev, err := s.repo.GetReviewByCustomerAndProduct(ctx, customerID, productID)
	if err != nil {
		return Review{}, err
	}
	rows, _, err := s.hydrate(ctx, []Review{rev}, 1, false)
	if err != nil {
		return Review{}, err
	}
	return rows[0], nil
}

// A review as the request's storefront may show it: approved, and on the request's channel - anything else is ErrNotFound, so an id from another channel or still in moderation reads as one that doesn't exist
func (s *Service) GetPublishedReview(ctx context.Context, id uuid.UUID) (Review, error) {
	rev, err := s.GetReviewWithDetails(ctx, id)
	if err != nil {
		return Review{}, err
	}
	if !publishedHere(ctx, rev) {
		return Review{}, ErrNotFound
	}
	return rev, nil
}

func publishedHere(ctx context.Context, rev Review) bool {
	if rev.Status != StatusApproved {
		return false
	}
	ch := storeScope(ctx)
	return ch == nil || *ch == rev.ChannelID
}

// Every published read is scoped to the request's store, since a review belongs to one channel - without one (admin tooling) they span channels
func storeScope(ctx context.Context) *uuid.UUID {
	if sv, ok := channel.FromContext(ctx); ok && sv != nil {
		id := sv.ID
		return &id
	}
	return nil
}

// ListReviewsForProduct returns a page of a product's approved reviews, hydrated with answers + media (no N+1)
func (s *Service) ListReviewsForProduct(ctx context.Context, productID uuid.UUID, opts ListOptions) ([]Review, int64, error) {
	return s.listApproved(ctx, productID, storeScope(ctx), opts)
}

func (s *Service) listApproved(ctx context.Context, productID uuid.UUID, channelID *uuid.UUID, opts ListOptions) ([]Review, int64, error) {
	rows, total, err := s.repo.ListApproved(ctx, productID, channelID, opts)
	if err != nil {
		return nil, 0, err
	}
	return s.hydrate(ctx, rows, total, false)
}

// The batched form - the same page of approved reviews for many products in one windowed query, hydrated in a round-trip each, for the storefront DataLoader
// No per-product totals, since single-product paging uses ListReviewsForProduct
func (s *Service) ListReviewsForProductIDs(ctx context.Context, productIDs []uuid.UUID, opts ListOptions) (map[uuid.UUID][]Review, error) {
	byProduct, err := s.repo.ListApprovedForProductIDs(ctx, productIDs, storeScope(ctx), opts)
	if err != nil {
		return nil, err
	}
	if len(byProduct) == 0 {
		return byProduct, nil
	}
	// Collect every review id, hydrate answers + media in one batch each, attach back
	var ids []uuid.UUID
	for _, rows := range byProduct {
		for _, rv := range rows {
			ids = append(ids, rv.ID)
		}
	}
	answers, err := s.repo.ListAnswersByReviewIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	media, err := s.repo.ListMediaByReviewIDs(ctx, ids, false)
	if err != nil {
		return nil, err
	}
	for pid, rows := range byProduct {
		for i := range rows {
			rows[i].Answers = answers[rows[i].ID]
			rows[i].Media = media[rows[i].ID]
		}
		byProduct[pid] = rows
	}
	return byProduct, nil
}

func (s *Service) ListReviewsForModeration(ctx context.Context, filter ListReviewsFilter, limit, offset int32) ([]Review, int64, error) {
	filter.Locale = normalizeLocale(filter.Locale) // a review's locale is stored as the channel spells it, lowercase
	rows, total, err := s.repo.ListForModeration(ctx, filter, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	return s.hydrate(ctx, rows, total, true) // the moderation queue is a moderator's read: a rejected review's files are in it, marked private
}

// Per-status tallies for the moderation tiles, channel-scoped with nil for all - exact regardless of paging, so the tiles don't drift
func (s *Service) CountReviewsByStatus(ctx context.Context, channelIDs []uuid.UUID, productID *uuid.UUID) (map[Status]int64, error) {
	return s.repo.CountByStatus(ctx, channelIDs, productID)
}

func (s *Service) hydrate(ctx context.Context, rows []Review, total int64, includePrivate bool) ([]Review, int64, error) {
	if len(rows) == 0 {
		return rows, total, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	answers, err := s.repo.ListAnswersByReviewIDs(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	media, err := s.repo.ListMediaByReviewIDs(ctx, ids, includePrivate)
	if err != nil {
		return nil, 0, err
	}
	for i := range rows {
		rows[i].Answers = answers[rows[i].ID]
		rows[i].Media = media[rows[i].ID]
	}
	return rows, total, nil
}

func (s *Service) ApproveReview(ctx context.Context, id uuid.UUID, by auth.Actor, note string) (Review, error) {
	rev, err := s.repo.SetReviewStatus(ctx, id, StatusApproved, by, note)
	if err != nil {
		return Review{}, err
	}
	s.placeAfterDecision(ctx, rev.ID)
	if s.bus != nil {
		s.bus.Publish(ctx, &Approved{
			ReviewID:               rev.ID,
			ProductID:              rev.ProductID,
			ChannelID:              rev.ChannelID,
			ModeratorID:            by.AdminID().UUID,
			ModeratorIntegrationID: by.IntegrationID().UUID,
		})
	}
	return rev, nil
}

func (s *Service) RejectReview(ctx context.Context, id uuid.UUID, by auth.Actor, note string) (Review, error) {
	rev, err := s.repo.SetReviewStatus(ctx, id, StatusRejected, by, note)
	if err != nil {
		return Review{}, err
	}
	s.placeAfterDecision(ctx, rev.ID)
	if s.bus != nil {
		s.bus.Publish(ctx, &Rejected{
			ReviewID:               rev.ID,
			ProductID:              rev.ProductID,
			ChannelID:              rev.ChannelID,
			ModeratorID:            by.AdminID().UUID,
			ModeratorIntegrationID: by.IntegrationID().UUID,
			Note:                   note,
		})
	}
	return rev, nil
}

// ---- AI: moderation, summary, reply (all suggestion-only + config-gated) ----

// Runs AI moderation and stores the verdict, which NEVER changes status - it's a hint for the human moderator
// No-op when AI is unavailable or the verdict is unparseable - Called async off review.Submitted and from the re-check mutation
func (s *Service) ClassifyReview(ctx context.Context, reviewID uuid.UUID) (Review, error) {
	if !s.aiReady(ctx) {
		return Review{}, ai.ErrNotConfigured
	}
	rev, err := s.GetReviewWithDetails(ctx, reviewID)
	if err != nil {
		return Review{}, err
	}
	// Active categories steer the classifier
	cats, err := s.repo.ListActiveCategories(ctx)
	if err != nil {
		return Review{}, err
	}
	opts := make([]ai.ReviewCategoryOption, len(cats))
	for i, c := range cats {
		opts[i] = ai.ReviewCategoryOption{Slug: c.Slug, Name: c.Name, Description: c.Description}
	}
	// Active moderation tags steer concern flagging (profanity, spam, …)
	tags, err := s.repo.ListActiveModerationTags(ctx)
	if err != nil {
		return Review{}, err
	}
	tagOpts := make([]ai.ModerationTagOption, len(tags))
	for i, t := range tags {
		tagOpts[i] = ai.ModerationTagOption{Slug: t.Slug, Name: t.Name, Description: t.Description}
	}
	verdict, err := s.ai.ModerateReview(ctx, rev.Title, ReviewBodyText(rev), opts, tagOpts)
	if err != nil {
		return Review{}, err
	}
	if !verdict.Parsed {
		return rev, nil // unparseable - leave as-is
	}
	// Coarse label from the flags - no concerns → "genuine", any flag → "flagged"
	label := "genuine"
	if len(verdict.Tags) > 0 {
		label = "flagged"
	}
	return s.repo.SetReviewModeration(ctx, reviewID, label, verdict.Reason, verdict.Categories, verdict.Tags)
}

// SetMerchantReply stores the merchant's reply (empty body clears it), shown on the storefront
func (s *Service) SetMerchantReply(ctx context.Context, reviewID uuid.UUID, body string, by auth.Actor) (Review, error) {
	return s.repo.SetMerchantReply(ctx, reviewID, body, by)
}

// GetProductSummary returns the request store's cached AI summary in the locale, or in its language when the locale has none ("" when there is neither, or without a store) - Pure read, no AI call
// It never falls further: a summary in another language than the page would read as a mistake, where none reads as nothing
func (s *Service) GetProductSummary(ctx context.Context, productID uuid.UUID, locale string) (string, error) {
	// AI_ENABLED=false hides even cached summaries - no "AI summary" branding on an AI-free deploy
	if s.ai != nil && !s.ai.Enabled() {
		return "", nil
	}
	ch := storeScope(ctx)
	if ch == nil {
		return "", nil
	}
	locales := []string{normalizeLocale(locale)}
	if language, _, regional := strings.Cut(locales[0], "-"); regional {
		locales = append(locales, language)
	}
	if locales[0] == "" {
		return "", nil
	}
	sum, ok, err := s.repo.GetProductSummary(ctx, productID, *ch, locales)
	if err != nil || !ok {
		return "", err
	}
	return sum.Summary, nil
}

// Marks a product's summaries on a channel for another pass, one per language the channel sells in
func (s *Service) MarkSummaryStale(ctx context.Context, productID, channelID uuid.UUID) error {
	return s.repo.MarkSummaryStale(ctx, productID, channelID, s.localesOf(ctx, channelID))
}

// nil when they can't be named, which callers read as "the locales that already have a summary"
func (s *Service) localesOf(ctx context.Context, channelID uuid.UUID) []string {
	if s.channelLocales == nil {
		return nil
	}
	codes, err := s.channelLocales.ChannelLocales(ctx, channelID)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(codes))
	for _, c := range codes {
		if c = normalizeLocale(c); c != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func (s *Service) ReviewChannels(ctx context.Context, productID uuid.UUID) ([]uuid.UUID, error) {
	return s.repo.ListReviewChannels(ctx, productID)
}

// Writes the product's summary on a channel in every language it sells in, returning how many were written - what the dashboard's "regenerate" runs
func (s *Service) GenerateProductSummaries(ctx context.Context, productID, channelID uuid.UUID) (int, error) {
	if !s.aiReady(ctx) {
		return 0, ai.ErrNotConfigured
	}
	n := 0
	for _, locale := range s.localesOf(ctx, channelID) {
		summary, err := s.GenerateProductSummary(ctx, SummaryKey{ProductID: productID, ChannelID: channelID, Locale: locale})
		if err != nil {
			return n, err
		}
		if summary != "" {
			n++
		}
	}
	return n, nil
}

// Writes one summary in the key's language from the channel's approved reviews, whatever languages those are in
// Under minReviewsForSummary approved reviews there is nothing to summarize: the text is cleared, so the storefront stops quoting reviews that are no longer there, and the row is left fresh so the job stops rescanning
func (s *Service) GenerateProductSummary(ctx context.Context, key SummaryKey) (string, error) {
	if !s.aiReady(ctx) {
		return "", ai.ErrNotConfigured
	}
	key.Locale = normalizeLocale(key.Locale)
	if key.ProductID == uuid.Nil || key.Locale == "" {
		return "", nil
	}
	rows, _, err := s.listApproved(ctx, key.ProductID, &key.ChannelID, ListOptions{Limit: 50})
	if err != nil {
		return "", err
	}
	if len(rows) < minReviewsForSummary {
		return "", s.repo.ClearProductSummary(ctx, key, len(rows))
	}
	texts := make([]string, 0, len(rows))
	for _, rv := range rows {
		if t := reviewText(rv); t != "" {
			texts = append(texts, t)
		}
	}
	if len(texts) == 0 {
		return "", s.repo.ClearProductSummary(ctx, key, len(rows))
	}
	name := ""
	if s.products != nil {
		name = s.products.ProductName(ctx, key.ProductID, key.Locale)
	}
	summary, err := s.ai.SummarizeReviews(ctx, name, key.Locale, texts)
	if err != nil {
		return "", err
	}
	if err := s.repo.UpsertProductSummary(ctx, key, summary, len(rows)); err != nil {
		return "", err
	}
	return summary, nil
}

// Regenerates up to `batch` stale summaries for the scheduler job - no-op when AI is unavailable, and best-effort per product
// A summary in a language the channel stopped selling in is dropped instead of rewritten
func (s *Service) RefreshDueSummaries(ctx context.Context, batch int32) (int, error) {
	if !s.aiReady(ctx) {
		return 0, nil
	}
	keys, err := s.repo.ListStaleSummaryIDs(ctx, batch)
	if err != nil {
		return 0, err
	}
	sold := map[uuid.UUID][]string{}
	n := 0
	for _, k := range keys {
		locales, seen := sold[k.ChannelID]
		if !seen {
			locales = s.localesOf(ctx, k.ChannelID)
			sold[k.ChannelID] = locales
		}
		if locales != nil && !slices.Contains(locales, normalizeLocale(k.Locale)) {
			if err := s.repo.DeleteProductSummary(ctx, k); err != nil {
				slog.ErrorContext(ctx, "review: summary not dropped", "product_id", k.ProductID, "channel_id", k.ChannelID, "locale", k.Locale, "err", err)
			}
			continue
		}
		if _, err := s.GenerateProductSummary(ctx, k); err != nil {
			slog.ErrorContext(ctx, "review: summary not refreshed", "product_id", k.ProductID, "channel_id", k.ChannelID, "locale", k.Locale, "err", err)
			continue
		}
		n++
	}
	return n, nil
}

// A review's full text - title, body and free-text answers
func reviewText(rv Review) string {
	return strings.TrimSpace(rv.Title + " " + ReviewBodyText(rv))
}

// What the customer wrote beyond the title: the body and every free-text answer or comment - what a prompt about the review should read
func ReviewBodyText(rv Review) string {
	parts := []string{rv.Body}
	for _, a := range rv.Answers {
		if strings.TrimSpace(a.TextValue) != "" {
			parts = append(parts, a.TextValue)
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// GetAggregates and GetAggregatesByProductIDs live in remote.go (remote-first, falling back to s.repo) - The batch form
// omits products with no data, so callers treat a missing key as the empty Aggregates value

// --- Votes ---

// VoteReview records or clears a vote - value 1 (helpful), -1 (not), 0 (clear) voter carries exactly one identity; anonymous is rejected
// when the policy locks voting to signed-in - Returns the new totals so the caller skips a follow-up read
// Only a review the request's storefront shows can be voted on: one still in moderation, rejected, or on another channel is ErrNotFound, as if it weren't there
func (s *Service) VoteReview(ctx context.Context, voter Voter, reviewID uuid.UUID, value int16) (VoteCounts, error) {
	if value < -1 || value > 1 {
		return VoteCounts{}, ErrInvalidVote
	}
	if !voter.IsValid() {
		return VoteCounts{}, ErrInvalidVoter
	}
	if voter.IsAnonymous() && s.ReadPolicy(ctx).RequireAuthenticationToVote {
		return VoteCounts{}, ErrVoteAuthRequired
	}
	rev, err := s.repo.GetReview(ctx, reviewID)
	if err != nil {
		return VoteCounts{}, err
	}
	if !publishedHere(ctx, rev) {
		return VoteCounts{}, ErrNotFound
	}
	if value == 0 {
		if err := s.repo.DeleteVote(ctx, reviewID, voter); err != nil {
			return VoteCounts{}, err
		}
	} else {
		if err := s.repo.UpsertVote(ctx, reviewID, voter, value); err != nil {
			return VoteCounts{}, err
		}
	}
	counts, err := s.repo.GetVoteCountsByReviewIDs(ctx, []uuid.UUID{reviewID})
	if err != nil {
		return VoteCounts{}, err
	}
	return counts[reviewID], nil
}

func (s *Service) GetVoteCountsByReviewIDs(ctx context.Context, reviewIDs []uuid.UUID) (map[uuid.UUID]VoteCounts, error) {
	return s.repo.GetVoteCountsByReviewIDs(ctx, reviewIDs)
}

// GetMyVotesByReviewIDs returns the caller's own vote per review id (missing =
// not voted) - Anon by voter_token, signed-in by customer_id
func (s *Service) GetMyVotesByReviewIDs(ctx context.Context, voter Voter, reviewIDs []uuid.UUID) (map[uuid.UUID]int16, error) {
	if !voter.IsValid() {
		return map[uuid.UUID]int16{}, nil
	}
	return s.repo.GetMyVotesByReviewIDs(ctx, voter, reviewIDs)
}

// --- Eligibility ---

// Eligibility answers "can this customer review this product now?" - a structured outcome for the UI
type Eligibility struct {
	CanReview        bool
	Reason           EligibilityReason
	ExistingReviewID *uuid.UUID
}

type EligibilityReason string

const (
	EligibilityNotAuthenticated EligibilityReason = "not_authenticated"
	EligibilityNotPurchased     EligibilityReason = "not_purchased"
	EligibilityAlreadyReviewed  EligibilityReason = "already_reviewed"
)

// CheckEligibility decides whether the caller can post a new review, reading the live policy knobs - Order: anon+auth-required → NOT_AUTHENTICATED; anon+auth-off → eligible; already reviewed → ALREADY_REVIEWED (+ id); verified-required+not purchased → NOT_PURCHASED; else eligible
func (s *Service) CheckEligibility(ctx context.Context, customerID, productID uuid.UUID) (Eligibility, error) {
	policy := s.ReadPolicy(ctx)

	if customerID == uuid.Nil {
		if policy.RequireAuthentication {
			return Eligibility{CanReview: false, Reason: EligibilityNotAuthenticated}, nil
		}
		// Guest-eligible - skip the purchase check (no customer id), storefront still routes through sign-in to save
		return Eligibility{CanReview: true}, nil
	}

	existing, err := s.repo.GetReviewByCustomerAndProduct(ctx, customerID, productID)
	if err == nil {
		id := existing.ID
		return Eligibility{
			CanReview:        false,
			Reason:           EligibilityAlreadyReviewed,
			ExistingReviewID: &id,
		}, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Eligibility{}, err
	}

	if policy.RequireVerifiedPurchase {
		purchased, err := s.repo.HasCustomerPurchased(ctx, customerID, productID)
		if err != nil {
			return Eligibility{}, err
		}
		if !purchased {
			return Eligibility{CanReview: false, Reason: EligibilityNotPurchased}, nil
		}
	}
	return Eligibility{CanReview: true}, nil
}
