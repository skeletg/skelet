package campaign

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/email"
	"github.com/skeletg/skelet/apps/backend/core/lib/emailtrack"
	"github.com/skeletg/skelet/apps/backend/core/signalsapi"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
	"github.com/skeletg/skelet/apps/backend/signals/internal/emailtemplate"
	"github.com/skeletg/skelet/apps/backend/signals/internal/engagement"
	"github.com/skeletg/skelet/apps/backend/signals/internal/sendlog"
)

const (
	perRunSendCap = 500 // recipients one send pass handles per campaign - the rest resume next pass
	claimLimit    = 10  // due campaigns leased per claim
)

// Orchestrates campaign CRUD, audience resolution and the scheduled send pipeline - the scheduler job lease serializes ProcessDue, so recipient processing needs no extra cross-replica locking
type Service struct {
	repo     Repository
	tmpl     *emailtemplate.Service
	contacts audienceReader
	segments segmentAudience
	stores   storeReader
	bounces  bounceCapturer
	sender   email.Sender
	recorder sendTracker
	track    *emailtrack.Signer
	suppress suppressionChecker
}

type suppressionChecker interface { // the slice of the suppression service the send loop needs
	SuppressedSet(ctx context.Context, emails []string) map[string]bool // one query for a whole recipient page, keyed by the caller's original email strings
}

// The record of what this service sends: the send log the tracking token names, the spine event
// beside it, and the per-variant tallies the winner decision reads. Satisfied by *engagement.Tracker
type sendTracker interface {
	Sent(ctx context.Context, spec sendlog.Spec) error
	Open(ctx context.Context, sendID uuid.UUID, hit analytics.Hit) (engagement.Resolved, error)
	Click(ctx context.Context, sendID uuid.UUID, url string, linkIndex int, hit analytics.Hit) (engagement.Resolved, error)
	VariantStats(ctx context.Context, campaignID uuid.UUID) ([]sendlog.VariantStat, error)
}

// The audience a scheduled send mails - declared here so campaigns name the question, not the suite
type segmentAudience interface {
	SegmentMemberIDs(ctx context.Context, segmentID uuid.UUID) ([]uuid.UUID, error)
}

// links signs unsubscribe and tracking links with the key core verifies them with
func NewService(repo Repository, tmpl *emailtemplate.Service, contacts audienceReader, segments segmentAudience, stores storeReader, bounces bounceCapturer, sender email.Sender, recorder sendTracker, suppress suppressionChecker, links *emailtrack.Signer) *Service {
	return &Service{repo: repo, tmpl: tmpl, contacts: contacts, segments: segments, stores: stores, bounces: bounces, sender: sender, recorder: recorder, suppress: suppress, track: links}
}

// The deliverability loop a failed send feeds - satisfied by *suppression.Bounces, nil captures nothing
type bounceCapturer interface {
	Capture(ctx context.Context, addr string, sendErr error)
}

func (s *Service) captureBounce(ctx context.Context, addr string, sendErr error) {
	if s.bounces != nil {
		s.bounces.Capture(ctx, addr, sendErr)
	}
}

type Input struct {
	ChannelID      uuid.UUID
	Name           string
	EmailID        *uuid.UUID
	Subject        string
	Blocks         []emailtemplate.Block
	Styles         emailtemplate.EmailStyles
	AudienceKind   string
	AudienceID     *uuid.UUID
	ABEnabled      bool
	ABSubjectB     string
	ABTestPercent  int
	ABWinnerMetric string
	ABTestMinutes  int
	ScheduledFor   *time.Time // when a draft plans to go out - nothing sends until Schedule
}

func (in *Input) normalizeAB() { // fills A/B defaults so a half-specified test still runs sensibly
	if !in.ABEnabled {
		return
	}
	if in.ABTestPercent <= 0 {
		in.ABTestPercent = 20
	}
	if in.ABTestMinutes <= 0 {
		in.ABTestMinutes = 240
	}
	if in.ABWinnerMetric == "" {
		in.ABWinnerMetric = ABMetricOpen
	}
}

func (s *Service) validate(in Input) error {
	if strings.TrimSpace(in.Name) == "" {
		return fmt.Errorf("%w: name is required", ErrInvalid)
	}
	if !validAudience(in.AudienceKind) {
		return fmt.Errorf("%w: unknown audience %q", ErrInvalid, in.AudienceKind)
	}
	if (in.AudienceKind == AudienceGroup || in.AudienceKind == AudienceSegment) && in.AudienceID == nil {
		return fmt.Errorf("%w: a %s audience requires a target id", ErrInvalid, in.AudienceKind)
	}
	if in.ABEnabled { // subject-line A/B only - variant A keeps the email's own subject, library or inline, while B overrides it with ab_subject_b, and the content is the same either way
		if strings.TrimSpace(in.ABSubjectB) == "" {
			return fmt.Errorf("%w: A/B test needs a subject B", ErrInvalid)
		}
		if in.ABWinnerMetric != ABMetricOpen && in.ABWinnerMetric != ABMetricClick {
			return fmt.Errorf("%w: A/B winner metric must be 'open' or 'click'", ErrInvalid)
		}
		if in.ABTestPercent < signalsapi.CampaignABShareMin || in.ABTestPercent > signalsapi.CampaignABShareMax {
			return fmt.Errorf("%w: A/B test percent must be between %d and %d", ErrInvalid, signalsapi.CampaignABShareMin, signalsapi.CampaignABShareMax)
		}
	}
	if err := s.tmpl.ValidateContent(in.Blocks, in.Styles); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return nil
}

// A campaign sends only a library email of its own channel - another channel's would carry that store's content and branding
func (s *Service) libraryEmail(ctx context.Context, channelID uuid.UUID, emailID *uuid.UUID) (*emailtemplate.LibraryEmail, error) {
	if emailID == nil {
		return nil, nil
	}
	le, ok, err := s.tmpl.GetLibraryEmail(ctx, *emailID)
	if err != nil {
		return nil, err
	}
	if !ok || le.ChannelID != channelID {
		return nil, fmt.Errorf("%w: library email %s not found", ErrInvalid, *emailID)
	}
	return &le, nil
}

func (s *Service) Create(ctx context.Context, in Input) (Campaign, error) {
	in.normalizeAB()
	if err := s.validate(in); err != nil {
		return Campaign{}, err
	}
	if _, err := s.libraryEmail(ctx, in.ChannelID, in.EmailID); err != nil {
		return Campaign{}, err
	}
	return s.repo.Create(ctx, Campaign{
		ChannelID: in.ChannelID, Name: in.Name, EmailID: in.EmailID, Subject: in.Subject,
		Blocks: in.Blocks, Styles: in.Styles, AudienceKind: in.AudienceKind, AudienceID: in.AudienceID,
		ABEnabled: in.ABEnabled, ABSubjectB: in.ABSubjectB, ABTestPercent: in.ABTestPercent,
		ABWinnerMetric: in.ABWinnerMetric, ABTestMinutes: in.ABTestMinutes, ScheduledFor: in.ScheduledFor,
	})
}

func (s *Service) Update(ctx context.Context, id uuid.UUID, in Input) (Campaign, error) {
	in.normalizeAB()
	if err := s.validate(in); err != nil {
		return Campaign{}, err
	}
	if _, err := s.libraryEmail(ctx, in.ChannelID, in.EmailID); err != nil {
		return Campaign{}, err
	}
	ok, err := s.repo.Update(ctx, Campaign{
		ID: id, Name: in.Name, EmailID: in.EmailID, Subject: in.Subject, Blocks: in.Blocks, Styles: in.Styles,
		AudienceKind: in.AudienceKind, AudienceID: in.AudienceID,
		ABEnabled: in.ABEnabled, ABSubjectB: in.ABSubjectB, ABTestPercent: in.ABTestPercent,
		ABWinnerMetric: in.ABWinnerMetric, ABTestMinutes: in.ABTestMinutes, ScheduledFor: in.ScheduledFor,
	})
	if err != nil {
		return Campaign{}, err
	}
	if !ok {
		return Campaign{}, fmt.Errorf("%w: only draft campaigns can be edited", ErrWrongState)
	}
	c, _, err := s.repo.Get(ctx, id)
	return c, err
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (Campaign, bool, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) List(ctx context.Context, channelID uuid.UUID, includeDeleted bool) ([]Campaign, error) {
	return s.repo.List(ctx, channelID, includeDeleted)
}

func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID) error { // a sent campaign keeps its recipient rows and engagement stats, and the scheduler skips deleted rows so a deleted scheduled campaign never goes out
	return s.repo.SoftDelete(ctx, id)
}

func (s *Service) Restore(ctx context.Context, id uuid.UUID) error {
	return s.repo.Restore(ctx, id)
}

func (s *Service) Schedule(ctx context.Context, id uuid.UUID, when *time.Time) error { // a nil `when` means send now, which the scheduler picks up on its next tick, within about a minute
	c, ok, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	if c.Status != StatusDraft && c.Status != StatusScheduled {
		return fmt.Errorf("%w: only draft or scheduled campaigns can be (re)scheduled", ErrWrongState)
	}
	if c.EmailID == nil && len(c.Blocks) == 0 {
		return fmt.Errorf("%w: no email - pick a library email or add content", ErrInvalid)
	}
	at := time.Now()
	if when != nil {
		at = *when
	}
	done, err := s.repo.Schedule(ctx, id, at)
	if err != nil {
		return err
	}
	if !done {
		return fmt.Errorf("%w: it could not be scheduled", ErrWrongState)
	}
	return nil
}

func (s *Service) Cancel(ctx context.Context, id uuid.UUID) error {
	ok, err := s.repo.Cancel(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: only scheduled, sending or testing campaigns can be cancelled", ErrWrongState)
	}
	return nil
}

// --- audience resolution ---

type candidate struct {
	customerID uuid.UUID
	email      string
	firstName  string
}

// How much of the roster one audience read holds at a time
const audiencePage = 1000

// eachAudiencePage walks the channel's roster a keyset page at a time and hands fn each page's audience members, so neither an
// estimate nor a send holds the whole roster
func (s *Service) eachAudiencePage(ctx context.Context, channelID uuid.UUID, kind string, audienceID *uuid.UUID, fn func([]candidate) error) error {
	var segSet map[uuid.UUID]bool
	if kind == AudienceSegment && audienceID != nil {
		ids, err := s.segments.SegmentMemberIDs(ctx, *audienceID)
		if err != nil {
			return err
		}
		segSet = make(map[uuid.UUID]bool, len(ids))
		for _, id := range ids {
			segSet[id] = true
		}
	}
	after := uuid.Nil
	for {
		page, err := s.contacts.ListForChannel(ctx, channelID, after, audiencePage)
		if err != nil {
			return err
		}
		if len(page) == 0 {
			return nil
		}
		after = page[len(page)-1].ID
		out := make([]candidate, 0, len(page))
		for _, cust := range page {
			if !cust.Active || strings.TrimSpace(cust.Email) == "" {
				continue
			}
			switch kind {
			case AudienceGroup:
				if audienceID == nil || cust.GroupID != *audienceID {
					continue
				}
			case AudienceSegment:
				if segSet == nil || !segSet[cust.ID] {
					continue
				}
			}
			out = append(out, candidate{customerID: cust.ID, email: cust.Email, firstName: cust.FirstName})
		}
		if len(out) > 0 {
			if err := fn(out); err != nil {
				return err
			}
		}
		if len(page) < audiencePage {
			return nil
		}
	}
}

func (s *Service) EstimateAudience(ctx context.Context, channelID uuid.UUID, kind string, audienceID *uuid.UUID) (total, eligible int, err error) { // eligible = after the marketing-consent gate, surfaced in the composer before sending
	if !validAudience(kind) {
		return 0, 0, fmt.Errorf("%w: unknown audience %q", ErrInvalid, kind)
	}
	err = s.eachAudiencePage(ctx, channelID, kind, audienceID, func(cands []candidate) error {
		ids := make([]uuid.UUID, len(cands))
		for i, c := range cands {
			ids[i] = c.customerID
		}
		optedIn, err := s.contacts.OptedInByIDs(ctx, ids)
		if err != nil {
			return err
		}
		total += len(cands)
		for _, id := range ids {
			if optedIn[id] {
				eligible++
			}
		}
		return nil
	})
	return total, eligible, err
}

// --- send pipeline (scheduler-driven) ---

// ProcessDue is one pass of the pipeline, for callers that tick it by hand
func (s *Service) ProcessDue(ctx context.Context) error {
	_, err := s.Drain(ctx, 0)
	return err
}

func (s *Service) PruneRecipients(ctx context.Context, before time.Time) (int64, error) {
	return s.repo.PruneSentRecipients(ctx, before)
}

// Drain leases and materializes what is due, then runs send passes until nothing is pending or the budget is spent
// Answers how many recipient rows the passes handled - a pass that errored ends the drain, the next tick retries
func (s *Service) Drain(ctx context.Context, budget time.Duration) (int, error) {
	deadline := time.Now().Add(budget)
	more := func() bool { return budget > 0 && time.Now().Before(deadline) && ctx.Err() == nil }
	s.resolveABWinners(ctx) // first, so a test whose window elapsed flips back to 'sending' and the passes below pick up the winner's holdout send
	// One bad campaign never stops the others, but the failures ride back to the scheduler instead of only reaching stdout - returning nil here marked the run `success`, which reset the retry ladder, cleared the alert and left the jobs panel green while no campaign email was going out
	var errs []error
	for {
		claimed, err := s.repo.ClaimDue(ctx, claimLimit)
		if err != nil {
			return 0, err
		}
		s.materializeAll(ctx, claimed, &errs)
		if len(claimed) < claimLimit || !more() {
			break // a claim that came back short has nothing behind it
		}
	}
	// Audiences an earlier tick never finished writing stay out of the send passes until complete
	unfinished, err := s.repo.ListUnmaterialized(ctx)
	if err != nil {
		return 0, err
	}
	s.materializeAll(ctx, unfinished, &errs)
	materializeErrs := len(errs) // reported, but they don't cut the other campaigns' passes short
	total := 0
	for {
		sending, err := s.repo.ListSending(ctx)
		if err != nil {
			return total, errors.Join(append(errs, err)...)
		}
		handled := 0
		for _, c := range sending {
			n, err := s.send(ctx, c)
			handled += n
			if err != nil {
				slog.ErrorContext(ctx, "campaign: send failed", "campaign_id", c.ID, "err", err)
				errs = append(errs, fmt.Errorf("send %s: %w", c.ID, err))
			}
			if budget > 0 && !more() {
				return total + handled, errors.Join(errs...) // the rest lead the next pass, having advanced least recently
			}
		}
		total += handled
		if handled == 0 || len(errs) > materializeErrs || !more() {
			return total, errors.Join(errs...)
		}
	}
}

var recipientInsertBatch = 1000

// A run cut off partway leaves the campaign unmarked, and the next one writes the whole audience again
func (s *Service) materialize(ctx context.Context, c Campaign) error {
	if c.MaterializedAt != nil {
		return nil
	}
	toRecipients := func(cands []candidate) []NewRecipient {
		rows := make([]NewRecipient, len(cands))
		for i, cand := range cands {
			rows[i] = NewRecipient{CustomerID: cand.customerID, Email: cand.email, FirstName: cand.firstName, Phase: PhaseSend}
		}
		return rows
	}
	if !c.ABEnabled { // written as the roster is read, a page at a time
		if err := s.eachAudiencePage(ctx, c.ChannelID, c.AudienceKind, c.AudienceID, func(cands []candidate) error {
			return s.insertRecipients(ctx, c.ID, toRecipients(cands))
		}); err != nil {
			return err
		}
		return s.repo.MarkMaterialized(ctx, c.ID)
	}
	// The A/B split ranks the whole audience, so only an A/B campaign holds it - members only, never the rest of the roster
	var rows []NewRecipient
	if err := s.eachAudiencePage(ctx, c.ChannelID, c.AudienceKind, c.AudienceID, func(cands []candidate) error {
		rows = append(rows, toRecipients(cands)...)
		return nil
	}); err != nil {
		return err
	}
	if len(rows) >= 2 { // carve a test slice for the A/B split and hold the rest back for whichever subject wins
		// Ordered by a per-customer hash, so a restarted materialization deals nearly the same test slice even if the roster moved
		rank := func(id uuid.UUID) uint64 {
			h := fnv.New64a()
			h.Write(c.ID[:])
			h.Write(id[:])
			return h.Sum64()
		}
		slices.SortFunc(rows, func(a, b NewRecipient) int { return cmp.Compare(rank(a.CustomerID), rank(b.CustomerID)) })
		testN := min(max(len(rows)*c.ABTestPercent/100, 2), len(rows)) // floor of 2 - a meaningful test needs at least one recipient per variant
		for i := range rows {
			rows[i].Phase = PhaseHoldout
			if i < testN {
				rows[i].Phase, rows[i].Variant = PhaseTest, VariantA
				if i%2 == 1 {
					rows[i].Variant = VariantB
				}
			}
		}
	}
	if err := s.insertRecipients(ctx, c.ID, rows); err != nil {
		return err
	}
	return s.repo.MarkMaterialized(ctx, c.ID)
}

func (s *Service) insertRecipients(ctx context.Context, campaignID uuid.UUID, rows []NewRecipient) error {
	for start := 0; start < len(rows); start += recipientInsertBatch {
		if err := s.repo.InsertRecipients(ctx, campaignID, rows[start:min(start+recipientInsertBatch, len(rows))]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) materializeAll(ctx context.Context, campaigns []Campaign, errs *[]error) {
	for _, c := range campaigns {
		if err := s.materialize(ctx, c); err != nil {
			slog.ErrorContext(ctx, "campaign: recipients not materialized", "campaign_id", c.ID, "err", err)
			*errs = append(*errs, fmt.Errorf("materialize %s: %w", c.ID, err))
		}
	}
}

// send is one pass over a campaign's pending recipients, capped at perRunSendCap - answers how many rows it handled, skips and failures included
func (s *Service) send(ctx context.Context, c Campaign) (int, error) {
	ch, err := s.stores.Get(ctx, c.ChannelID)
	if err != nil {
		return 0, err
	}
	if !ch.Active {
		return 0, s.repo.RefreshCounts(ctx, c.ID) // held, and moved behind the campaigns that can send
	}
	from := s.fromAddress(ch)
	libEmail, err := s.libraryEmail(ctx, c.ChannelID, c.EmailID) // resolved ONCE for the whole send - every recipient renders the same template and only the merge vars differ, so a per-recipient round-trip buys nothing
	if err != nil {
		return 0, err
	}
	// Each language's version is worked out once per pass, then shared by everyone reading it - nil for a language with
	// no version of its own, whose readers get the email as written
	localized := map[string]*emailtemplate.LibraryEmail{}
	var locales map[uuid.UUID]string
	inLanguage := func(r Recipient) *emailtemplate.LibraryEmail {
		if libEmail == nil || r.CustomerID == nil || locales[*r.CustomerID] == "" {
			return nil
		}
		locale := locales[*r.CustomerID]
		if e, ok := localized[locale]; ok {
			return e
		}
		var hit *emailtemplate.LibraryEmail
		if e, ok := s.tmpl.Localize(ctx, *libEmail, locale); ok {
			hit = &e
		}
		localized[locale] = hit
		return hit
	}
	sent := 0
	var delivered, failed, skipped int // this pass's outcomes, added to the campaign's rollup once at the end
	recounted := false                 // a full recount already includes them
	defer func() {
		if !recounted && delivered+failed+skipped > 0 {
			if err := s.repo.AddCounts(ctx, c.ID, delivered, failed, skipped); err != nil {
				slog.ErrorContext(ctx, "campaign: counts not added, the next recount repairs them", "campaign_id", c.ID, "err", err) // the recount at the next state change repairs it
			}
		}
	}()
	for sent < perRunSendCap {
		batch, err := s.repo.ListPending(ctx, c.ID, 100)
		if err != nil {
			return sent, err
		}
		if len(batch) == 0 {
			break
		}
		// Batch the consent and suppression gates for the whole page so the per-recipient checks are map lookups, not a query each - consent still honors the definition default, an absent row being the GDPR-safe opt-out for marketing, so this never sends to anyone IsOptedIn would have skipped
		custIDs := make([]uuid.UUID, 0, len(batch))
		emails := make([]string, 0, len(batch))
		for _, r := range batch {
			if r.CustomerID != nil {
				custIDs = append(custIDs, *r.CustomerID)
			}
			emails = append(emails, r.Email)
		}
		optedIn, oerr := s.contacts.OptedInByIDs(ctx, custIDs)
		if oerr != nil {
			return sent, oerr // consent uncertainty must NOT send - abort and retry the run
		}
		var suppressed map[string]bool
		if s.suppress != nil {
			suppressed = s.suppress.SuppressedSet(ctx, emails)
		}
		locales = map[uuid.UUID]string{}
		if libEmail != nil {
			if locales, err = s.contacts.LocalesByIDs(ctx, custIDs); err != nil {
				slog.WarnContext(ctx, "campaign: recipient languages not loaded, sending as written", "campaign_id", c.ID, "err", err)
				locales = map[uuid.UUID]string{}
			}
		}
		for _, r := range batch {
			if sent >= perRunSendCap {
				break
			}
			sent++
			if r.CustomerID == nil || !optedIn[*r.CustomerID] { // re-checked at send time so an unsubscribe since scheduling is honored, and no account means no consent record and no unsubscribe link
				if err := s.repo.MarkSkipped(ctx, r.ID, "not opted in to marketing email"); err != nil {
					slog.ErrorContext(ctx, "campaign: recipient without consent not marked skipped", "recipient_id", r.ID, "err", err) // a dropped skip leaves the row pending, so the next tick re-evaluates it forever and the campaign never drains
				} else {
					skipped++
				}
				continue
			}
			if suppressed[r.Email] { // deliverability guard, after consent and before render - a nil map, meaning no suppression service, reads as not-suppressed
				if err := s.repo.MarkSkipped(ctx, r.ID, "address on suppression list"); err != nil {
					slog.ErrorContext(ctx, "campaign: suppressed recipient not marked skipped", "recipient_id", r.ID, "err", err)
				} else {
					skipped++
				}
				continue
			}
			subj, html, text, err := s.renderVariant(ctx, c, libEmail, inLanguage(r), r.Variant, s.recipientVars(ch, r))
			if err != nil {
				if merr := s.repo.MarkFailed(ctx, r.ID, err.Error()); merr != nil {
					slog.ErrorContext(ctx, "campaign: recipient not marked failed", "recipient_id", r.ID, "err", merr)
				} else {
					failed++
				}
				continue
			}
			// Claim first - this row is the only thing that stops a resend, and a lost claim must log nothing
			claimed, cerr := s.repo.ClaimForSend(ctx, r.ID)
			if cerr != nil {
				return sent, fmt.Errorf("claim recipient: %w", cerr) // nothing sent yet - abort like the consent gate, recipients stay pending and the next tick retries
			}
			if !claimed {
				continue // a concurrent sweep already owns this one
			}
			rid := r.ID
			sendID := engagement.NewSendID()
			// Logged before the mail goes out so the tracking token names a real send - on failure the claim goes back and the next tick retries
			if err := s.recorder.Sent(ctx, sendlog.Spec{
				ID: sendID, ChannelID: c.ChannelID, Source: sendlog.SourceCampaign, Email: r.Email,
				CustomerID: r.CustomerID, CampaignID: &c.ID, RecipientID: &rid, Variant: r.Variant,
			}); err != nil {
				if rerr := s.repo.ReleaseClaim(ctx, r.ID); rerr != nil {
					slog.ErrorContext(ctx, "campaign: claim on a recipient not released", "recipient_id", r.ID, "err", rerr)
				}
				return sent, fmt.Errorf("track send: %w", err)
			}
			html = s.injectTracking(html, ch, sendID)
			if err := s.sender.Send(ctx, s.marketingMessage(ch, r, from, subj, html, text)); err != nil {
				if rerr := s.repo.ReleaseClaimFailed(ctx, r.ID, apperr.Describe(err)); rerr != nil { // release the claim so the failure is recorded rather than reading as delivered
					slog.ErrorContext(ctx, "campaign: claim on a recipient not released after a failed send", "recipient_id", r.ID, "err", rerr) // the row stays claimed, so this recipient silently never sends - loud enough for an operator to requeue
				} else {
					failed++
				}
				s.captureBounce(ctx, r.Email, err)
				continue
			}
			delivered++
		}
	}
	if c.ABEnabled && c.ABWinner == "" { // A/B test phase - once the non-holdout slice is fully sent, enter the measurement window and let the winner job flip it back to 'sending' with the holdout assigned to the winner
		pending, err := s.repo.HasPendingNonHoldout(ctx, c.ID)
		if err != nil || pending {
			return sent, err
		}
		recounted = true
		if err := s.repo.RefreshCounts(ctx, c.ID); err != nil {
			return sent, err
		}
		_, err = s.repo.MarkTesting(ctx, c.ID)
		return sent, err
	}
	pending, err := s.repo.HasPending(ctx, c.ID)
	if err != nil || pending {
		return sent, err
	}
	// The state change makes the rollup exact - per-pass additions drift if a pass dies midway
	recounted = true
	if err := s.repo.RefreshCounts(ctx, c.ID); err != nil {
		return sent, err
	}
	return sent, s.repo.Finalize(ctx, c.ID)
}

// Picks the winning subject for A/B campaigns whose measurement window elapsed, sends it to the held-back remainder, and resumes the send
func (s *Service) resolveABWinners(ctx context.Context) {
	due, err := s.repo.ListABTestingDue(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "campaign: a/b tests due not listed", "err", err)
		return
	}
	for _, c := range due {
		winner := s.pickWinner(ctx, c)
		if err := s.repo.AssignHoldoutToWinner(ctx, c.ID, winner); err != nil {
			slog.ErrorContext(ctx, "campaign: a/b holdout not assigned to the winner", "campaign_id", c.ID, "err", err)
			continue
		}
		if _, err := s.repo.SetWinner(ctx, c.ID, winner); err != nil {
			slog.ErrorContext(ctx, "campaign: a/b winner not set", "campaign_id", c.ID, "err", err)
		}
	}
}

func (s *Service) pickWinner(ctx context.Context, c Campaign) string { // higher metric rate among the test slice wins - ties and missing data go to A
	stats, err := s.VariantStats(ctx, c.ID)
	if err != nil {
		return VariantA
	}
	rate := func(v string) float64 {
		for _, st := range stats {
			if st.Variant == v && st.Sent > 0 {
				num := st.Opened
				if c.ABWinnerMetric == ABMetricClick {
					num = st.Clicked
				}
				return float64(num) / float64(st.Sent)
			}
		}
		return 0
	}
	if rate(VariantB) > rate(VariantA) {
		return VariantB
	}
	return VariantA
}

// Renders a recipient's email, library or inline, overriding the subject with subject B for the B variant - content is identical across variants, since this is a subject-line test
// translated is the recipient's language version when there is one - the B subject is written in the email's own
// language, so a translated reader keeps their version's subject in either arm
func (s *Service) renderVariant(ctx context.Context, c Campaign, libEmail, translated *emailtemplate.LibraryEmail, variant string, vars map[string]string) (subject, html, text string, err error) {
	if translated != nil {
		return s.renderPrepared(ctx, c, translated, vars)
	}
	subject, html, text, err = s.renderPrepared(ctx, c, libEmail, vars)
	if err == nil && c.ABEnabled && variant == VariantB && strings.TrimSpace(c.ABSubjectB) != "" {
		subject = c.ABSubjectB
	}
	return
}

// Takes the library email fetched ONCE per send, so recipients don't each trigger a GetLibraryEmail - falls back to the campaign's inline content when it isn't library-backed
func (s *Service) renderPrepared(ctx context.Context, c Campaign, libEmail *emailtemplate.LibraryEmail, vars map[string]string) (subject, html, text string, err error) {
	if libEmail != nil {
		return s.tmpl.RenderContent(ctx, libEmail.ChannelID, libEmail.Subject, libEmail.Preheader, libEmail.Blocks, libEmail.Styles, vars)
	}
	return s.tmpl.RenderContent(ctx, c.ChannelID, c.Subject, "", c.Blocks, c.Styles, vars)
}

// VariantStats is the per-arm tally off the send log, human hits only
func (s *Service) VariantStats(ctx context.Context, id uuid.UUID) ([]VariantStat, error) {
	if s.recorder == nil {
		return nil, nil
	}
	rows, err := s.recorder.VariantStats(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]VariantStat, 0, len(rows))
	for _, r := range rows {
		out = append(out, VariantStat{Variant: r.Variant, Sent: r.Sent, Opened: r.Opened, Clicked: r.Clicked})
	}
	return out, nil
}

// --- preview + test send ---

func (s *Service) Preview(ctx context.Context, channelID uuid.UUID, subject string, blocks []emailtemplate.Block, styles emailtemplate.EmailStyles) (string, string, error) { // composer preview - unsaved content rendered with sample vars
	ch, err := s.stores.Get(ctx, channelID)
	if err != nil {
		return "", "", err
	}
	subj, html, _, err := s.tmpl.RenderContent(ctx, channelID, subject, "", blocks, styles, sampleVars(ch))
	return subj, html, err
}

func (s *Service) SendTest(ctx context.Context, id uuid.UUID, to string) error { // the stored campaign rendered with sample vars, mailed to one address
	if strings.TrimSpace(to) == "" {
		return fmt.Errorf("%w: recipient is required", ErrInvalid)
	}
	c, ok, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	libEmail, err := s.libraryEmail(ctx, c.ChannelID, c.EmailID)
	if err != nil {
		return err
	}
	ch, err := s.stores.Get(ctx, c.ChannelID)
	if err != nil {
		return err
	}
	subj, html, text, err := s.renderPrepared(ctx, c, libEmail, sampleVars(ch))
	if err != nil {
		return err
	}
	if err := s.sender.Send(ctx, email.Message{From: s.fromAddress(ch), To: to, Subject: "[TEST] " + subj, HTMLBody: html, TextBody: text}); err != nil {
		return fmt.Errorf("%w: %w", ErrSendFailed, err)
	}
	return nil
}

// --- merge-tag vars ---

func (s *Service) recipientVars(ch Store, r Recipient) map[string]string {
	v := baseVars(ch)
	v["customer.firstName"] = firstNameOr(r.FirstName)
	v["customer.email"] = r.Email
	if r.CustomerID != nil {
		v["unsubscribe.link"] = s.unsubscribeLink(ch, *r.CustomerID)
	}
	return v
}

func sampleVars(ch Store) map[string]string {
	v := baseVars(ch)
	v["customer.firstName"] = "Alex"
	v["customer.email"] = "alex@example.com"
	v["unsubscribe.link"] = storefrontURL(ch) + "/unsubscribe/sample"
	return v
}

// The store as core pushed it onto the roster - the customer-facing name and the branding logo
func baseVars(ch Store) map[string]string {
	return map[string]string{
		"store.name":     ch.Name,
		"store.logoUrl":  strings.TrimSpace(ch.LogoURL),
		"storefront.url": storefrontURL(ch),
	}
}

// A broadcast carries the one-click unsubscribe headers mailbox providers require of bulk senders - a recipient with no account has no link to offer
func (s *Service) marketingMessage(ch Store, r Recipient, from, subj, html, text string) email.Message {
	msg := email.Message{From: from, To: r.Email, Subject: subj, HTMLBody: html, TextBody: text}
	if r.CustomerID != nil {
		msg.Headers = email.ListUnsubscribeHeaders(s.unsubscribeLink(ch, *r.CustomerID))
	}
	return msg
}

// Signed over the customer id with the key core verifies with - the link works without a session, and
// following it records the opt-out where consent lives, which is core
func (s *Service) unsubscribeLink(ch Store, customerID uuid.UUID) string {
	return s.track.UnsubscribeURL(ch.PublicURL, customerID)
}

func (s *Service) fromAddress(ch Store) string {
	return email.SenderHeader(ch.FromName, ch.Name, ch.FromAddress)
}

func storefrontURL(ch Store) string {
	return strings.TrimRight(strings.TrimSpace(ch.PublicURL), "/")
}

func firstNameOr(name string) string {
	if strings.TrimSpace(name) == "" {
		return "there"
	}
	return name
}
