package promotion

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// Order placement talks to Engine directly; admin resolvers come here for CRUD, storefront resolvers for apply/remove and to Engine for eval
type Service struct {
	repo   Repository
	engine *Engine
	// Optional enrichment capabilities EvaluateCart applies so no caller has to remember to - nil means the corresponding conditions just don't match
	productAttrs ProductAttrsLookup
	segments     CustomerSegmentsLookup
	// locales optional - nil accepts any locale code on a translation
	locales LocaleValidator
	// localeChain optional - nil reads a translation in the asked locale only
	localeChain LocaleChain
	tx          *txrunner.Manager
}

func NewService(repo Repository) *Service {
	s := &Service{repo: repo}
	s.engine = NewEngine(repo, DefaultRegistry)
	// The repo already answers this - defaulting it here means no wiring site can forget and quietly leave the product-scoped conditions dead
	s.productAttrs = repo
	return s
}

// The catalog facts the product-scoped conditions gate on, resolved per cart line
// Cart lines carry sku, price and quantity only, so core.product_kind, core.product_in_category and core.product_has_attribute need this to see anything - without it they silently never match, while the admin simulator (which is handed kind and category ids directly) makes them look like they work
type ProductAttrsLookup interface {
	PromotionLineAttrs(ctx context.Context, skus []string) (map[string]LineProductAttrs, error)
}

// One SKU's catalog facts - AttributeKVs merges selectable values (comma-joined when multi-valued) with free-text scalars, both keyed by attribute slug
type LineProductAttrs struct {
	ProductID    uuid.UUID
	Kind         string
	CategoryIDs  []uuid.UUID
	AttributeKVs map[string]string
}

// Resolves a customer's active segment slugs for core.customer_in_segment
type CustomerSegmentsLookup interface {
	SlugsForCustomer(ctx context.Context, customerID uuid.UUID) ([]string, error)
}

// Rule edits write the row, its conditions and its actions together - nil (unit tests) writes them one by one
func (s *Service) SetTx(txm *txrunner.Manager) { s.tx = txm }

// A rule is read by every cart evaluation, so a half-written edit (conditions deleted, not yet re-inserted) would price carts with the gate missing
func (s *Service) inTx(ctx context.Context, fn func(Repository) error) error {
	if s.tx == nil {
		return fn(s.repo)
	}
	return s.tx.InTransaction(ctx, func(t *sql.Tx) error { return fn(s.repo.WithTx(t)) })
}

// Optional, nil leaves the product-scoped conditions unable to match
func (s *Service) SetProductAttrs(l ProductAttrsLookup) { s.productAttrs = l }

// Optional, nil leaves core.customer_in_segment unable to match
func (s *Service) SetCustomerSegments(l CustomerSegmentsLookup) { s.segments = l }

// The slim view of locale.Service a translation write needs
type LocaleValidator interface {
	EnsureExists(ctx context.Context, code string) error
}

// Optional, nil accepts any locale code on a translation
func (s *Service) SetLocaleValidator(v LocaleValidator) { s.locales = v }

// Where a locale's wording is looked for, most wanted first - the locale, its language, the request channel's default, the install's.
// A function rather than an import, so this package depends on neither channel nor locale
type LocaleChain func(ctx context.Context, locale string) []string

// Optional, nil reads a translation in the asked locale only
func (s *Service) SetLocaleChain(f LocaleChain) { s.localeChain = f }

// Optional, nil leaves a schedule that names no timezone on UTC. Wired to the channel's store timezone setting
func (s *Service) SetChannelTimezone(f ChannelTimezone) { s.engine.channelTZ = f }

// Direct access for adjacent services - admin resolvers reach into repo for CRUD, order placement reaches into engine for evaluation
func (s *Service) Repo() Repository { return s.repo }

func (s *Service) RedemptionsForOrder(ctx context.Context, orderID uuid.UUID) ([]OrderRedemption, error) {
	return s.repo.ListRedemptionsByOrder(ctx, orderID)
}
func (s *Service) Engine() *Engine { return s.engine }

// ---- Rule CRUD (admin) ----

// Conditions and actions are passed inline and written transactionally, so a partial rule never lands
type CreateRuleInput struct {
	Rule       Rule        // sans ID + UsedCount
	Conditions []Condition // sans ID + RuleID
	Actions    []Action    // sans ID + RuleID
}

func (s *Service) CreateRule(ctx context.Context, in CreateRuleInput) (Rule, error) {
	if err := s.validateRuleInputs(in.Conditions, in.Actions); err != nil {
		return Rule{}, err
	}
	// "10 off" on a rule every channel runs is 10 of whatever each one sells in
	if in.Rule.ChannelID == nil && HoldsMoney(s.engine.registry, in.Conditions, in.Actions) {
		return Rule{}, needsChannel()
	}
	normalizeRule(&in.Rule)
	var created Rule
	err := s.inTx(ctx, func(repo Repository) error {
		var err error
		if created, err = repo.CreateRule(ctx, in.Rule); err != nil {
			return err
		}
		if err := repo.ReplaceRuleConditions(ctx, created.ID, in.Conditions); err != nil {
			return err
		}
		return repo.ReplaceRuleActions(ctx, created.ID, in.Actions)
	})
	if err != nil {
		return Rule{}, err
	}
	s.engine.InvalidateCache()
	return s.GetRuleHydrated(ctx, created.ID)
}

// Fills zero values with domain defaults so the DB CHECK constraints accept the row - an unset StopAfterApply becomes StopNone, matching the migration default and the GraphQL enum
func normalizeRule(r *Rule) {
	if r.StopAfterApply == "" {
		r.StopAfterApply = StopNone
	}
}

// Conditions and Actions are pointer-to-slice so callers can distinguish "don't touch" (nil) from "replace with this set, even if empty"
// Drag-and-drop reorder passes nil for both; the rule editor passes non-nil even when the operator deleted every row
type UpdateRuleInput struct {
	Rule       Rule
	Conditions *[]Condition
	Actions    *[]Action
}

func (s *Service) UpdateRule(ctx context.Context, in UpdateRuleInput) (Rule, error) {
	normalizeRule(&in.Rule)
	var conds []Condition
	if in.Conditions != nil {
		conds = *in.Conditions
	}
	var acts []Action
	if in.Actions != nil {
		acts = *in.Actions
	}
	if err := s.validateRuleInputs(conds, acts); err != nil {
		return Rule{}, err
	}
	if err := s.refuseAmountWithoutChannel(ctx, in); err != nil {
		return Rule{}, err
	}
	err := s.inTx(ctx, func(repo Repository) error {
		if _, err := repo.UpdateRule(ctx, in.Rule); err != nil {
			return err
		}
		if in.Conditions != nil {
			if err := repo.ReplaceRuleConditions(ctx, in.Rule.ID, conds); err != nil {
				return err
			}
		}
		if in.Actions != nil {
			return repo.ReplaceRuleActions(ctx, in.Rule.ID, acts)
		}
		return nil
	})
	if err != nil {
		return Rule{}, err
	}
	s.engine.InvalidateCache()
	return s.GetRuleHydrated(ctx, in.Rule.ID)
}

// An update may not leave a global rule holding a money amount - unless it leaves the rule's channel, conditions and actions as
// they were. Rules like that exist from before the check, and pausing, renaming or reordering one must keep working: it is the
// way out. The editor sends both lists on every save, so "as they were" is a comparison with what is stored, not "was not sent"
func (s *Service) refuseAmountWithoutChannel(ctx context.Context, in UpdateRuleInput) error {
	if in.Rule.ChannelID != nil {
		return nil
	}
	stored, err := s.GetRuleHydrated(ctx, in.Rule.ID)
	if err != nil {
		return err
	}
	conds, acts := stored.Conditions, stored.Actions
	if in.Conditions != nil {
		conds = *in.Conditions
	}
	if in.Actions != nil {
		acts = *in.Actions
	}
	if !HoldsMoney(s.engine.registry, conds, acts) {
		return nil
	}
	if stored.ChannelID == nil && sameConditions(stored.Conditions, conds) && sameActions(stored.Actions, acts) {
		return nil
	}
	return needsChannel()
}

// ErrAmountNeedsChannel with the input it is about, so the form marks the channel picker instead of reading the sentence for "money amount"
func needsChannel() error {
	return apperr.Detail(ErrAmountNeedsChannel, "field", "channelId").At(1)
}

// The same types with the same parameters in the same order - ids and sort positions are the store's, not the rule's meaning
func sameConditions(a, b []Condition) bool {
	return slices.EqualFunc(a, b, func(x, y Condition) bool { return x.Type == y.Type && sameJSON(x.Params, y.Params) })
}

func sameActions(a, b []Action) bool {
	return slices.EqualFunc(a, b, func(x, y Action) bool { return x.Type == y.Type && sameJSON(x.Params, y.Params) })
}

// NeedsChannel says whether a rule, read with its conditions and actions, is global and holds a money amount - one that still
// runs, in each channel's own currency, and that the dashboard flags until it is given a channel
func (s *Service) NeedsChannel(r Rule) bool {
	return r.ChannelID == nil && HoldsMoney(s.engine.registry, r.Conditions, r.Actions)
}

// RulesNeedingChannel is NeedsChannel for a page of rules read without their conditions and actions: one read of each for the
// global ones, however many there are
func (s *Service) RulesNeedingChannel(ctx context.Context, rules []Rule) (map[uuid.UUID]bool, error) {
	var global []Rule
	for _, r := range rules {
		if r.ChannelID == nil {
			r.Conditions, r.Actions = nil, nil
			global = append(global, r)
		}
	}
	if len(global) == 0 {
		return nil, nil
	}
	global, err := s.withConditions(ctx, global)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(global))
	for i, r := range global {
		ids[i] = r.ID
	}
	actions, err := s.repo.ListActionsByRules(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("load actions: %w", err)
	}
	byRule := make(map[uuid.UUID][]Action, len(global))
	for _, a := range actions {
		byRule[a.RuleID] = append(byRule[a.RuleID], a)
	}
	out := make(map[uuid.UUID]bool, len(global))
	for _, r := range global {
		r.Actions = byRule[r.ID]
		if s.NeedsChannel(r) {
			out[r.ID] = true
		}
	}
	return out, nil
}

func (s *Service) DeleteRule(ctx context.Context, id uuid.UUID) error {
	if err := s.repo.DeleteRule(ctx, id); err != nil {
		return err
	}
	s.engine.InvalidateCache()
	return nil
}

// Priorities are spaced 10, 20, 30 so a later single-row insert can slot between two rules (admin types priority=15) without a full renumber
func (s *Service) Reorder(ctx context.Context, orderedIDs []uuid.UUID) error {
	if err := s.repo.ReorderRules(ctx, orderedIDs); err != nil {
		return err
	}
	s.engine.InvalidateCache()
	return nil
}

func (s *Service) GetRuleHydrated(ctx context.Context, id uuid.UUID) (Rule, error) {
	rule, err := s.repo.GetRule(ctx, id)
	if err != nil {
		return Rule{}, err
	}
	conds, err := s.repo.ListConditionsByRule(ctx, id)
	if err != nil {
		return Rule{}, err
	}
	rule.Conditions = conds
	actions, err := s.repo.ListActionsByRule(ctx, id)
	if err != nil {
		return Rule{}, err
	}
	rule.Actions = actions
	return rule, nil
}

// Doesn't hydrate conditions or actions - list rows only show a summary
func (s *Service) ListRules(ctx context.Context, f RuleFilter, limit, offset int32) ([]Rule, int32, error) {
	return s.repo.ListRules(ctx, f, limit, offset)
}

// Asks each registered implementation to validate its own params - built-ins and plugin types both pass through here, so a malformed rule never reaches Evaluate
func (s *Service) validateRuleInputs(conds []Condition, actions []Action) error {
	for _, c := range conds {
		impl, ok := s.engine.registry.LookupCondition(c.Type)
		if !ok {
			return apperr.Invalidf("unknown condition type %q", c.Type)
		}
		if err := impl.ValidateParams(c.Params); err != nil {
			return fmt.Errorf("condition %s: %w", c.Type, err)
		}
	}
	for _, a := range actions {
		impl, ok := s.engine.registry.LookupAction(a.Type)
		if !ok {
			return apperr.Invalidf("unknown action type %q", a.Type)
		}
		if err := impl.ValidateParams(a.Params); err != nil {
			return fmt.Errorf("action %s: %w", a.Type, err)
		}
	}
	return nil
}

// ---- Code management ----

// A code is written in a transaction: the repository takes the code writers' lock, asks whether the code is taken in the rule's
// channel, then writes - and the lock only outlasts the question inside one
func (s *Service) CreateCode(ctx context.Context, c Code) (Code, error) {
	var created Code
	err := s.inTx(ctx, func(repo Repository) error {
		var err error
		created, err = repo.CreateCode(ctx, c)
		return err
	})
	return created, err
}

func (s *Service) UpdateCode(ctx context.Context, c Code) (Code, error) {
	var updated Code
	err := s.inTx(ctx, func(repo Repository) error {
		var err error
		updated, err = repo.UpdateCode(ctx, c)
		return err
	})
	return updated, err
}

// One batch for the generator or the import, in a transaction for the same reason. What comes back is what was inserted - a code
// the rule may not take is left out
func (s *Service) insertCodes(ctx context.Context, ruleID uuid.UUID, codes []string) ([]string, error) {
	var inserted []string
	err := s.inTx(ctx, func(repo Repository) error {
		var err error
		inserted, err = repo.BulkInsertCodes(ctx, ruleID, codes)
		return err
	})
	return inserted, err
}

func (s *Service) GenerateCodes(ctx context.Context, ruleID uuid.UUID, pattern string, count int, prefix, suffix string) ([]string, error) {
	if count <= 0 || count > 100000 {
		return nil, apperr.Invalid("count must be 1..100000")
	}
	if _, err := s.repo.GetRule(ctx, ruleID); err != nil {
		return nil, err
	}
	gen := NewCodeGenerator(pattern, prefix, suffix)
	if err := gen.Validate(); err != nil {
		return nil, err
	}
	// A pattern that can barely produce count distinct codes both collides into a short batch and is guessable - SALE-[N] holds ten
	if gen.Space() < float64(count)*minCodeSpaceFactor {
		return nil, &ValidationError{Reason: fmt.Sprintf("pattern %q can produce about %.0f codes - too few to keep %d unguessable; add placeholders", pattern, gen.Space(), count)}
	}
	// The bulk insert only commits codes the rule may take - not one its channel or a global rule already has - so retry the shortfall
	all := make([]string, 0, count)
	for attempt := 0; attempt < 5 && len(all) < count; attempt++ {
		inserted, err := s.insertCodes(ctx, ruleID, gen.Batch(count-len(all)))
		if err != nil {
			return nil, err
		}
		all = append(all, inserted...)
	}
	if len(all) == 0 {
		return nil, apperr.Conflict("generate codes: 0 inserted after retries; check pattern uniqueness")
	}
	return all, nil
}

// How many times the requested count a pattern's code space must hold
const minCodeSpaceFactor = 100

// ---- Cart code apply / remove (storefront) ----

// The engine is re-evaluated after every apply, so the cart's totals reflect every stackable rule that fires
type ApplyCodeResult struct {
	Code           Code
	Rule           Rule
	AlreadyApplied bool
}

// Returns a typed error so the storefront can translate it into a UX message - another channel's code reads as unknown
func (s *Service) ApplyCode(ctx context.Context, cartID, channelID uuid.UUID, codeText string, customerID *uuid.UUID) (ApplyCodeResult, error) {
	// Codes are case-insensitive to the customer but stored uppercase, so normalise at every entry point and "welcome10" still matches
	codeText = strings.ToUpper(strings.TrimSpace(codeText))
	if codeText == "" {
		return ApplyCodeResult{}, ErrCodeNotFound
	}
	// The cart's channel's code, else a global rule's - the same word may be another channel's code too
	code, err := s.repo.GetCodeByCode(ctx, &channelID, codeText)
	if err != nil {
		return ApplyCodeResult{}, err
	}
	rule, err := s.repo.GetRule(ctx, code.RuleID)
	if err != nil {
		return ApplyCodeResult{}, err
	}
	if rule.ChannelID != nil && *rule.ChannelID != channelID {
		return ApplyCodeResult{}, ErrCodeNotFound
	}
	if !rule.IsActive {
		return ApplyCodeResult{}, ErrRuleInactive
	}
	if !rule.RequiresCode {
		// Edge case - the code was migrated onto an auto-apply rule
		return ApplyCodeResult{}, ErrCodeOnAutoApplyRule
	}
	// Code-level validity window overrides rule-level when set
	if err := checkValidityWindow(rule, code); err != nil {
		return ApplyCodeResult{}, err
	}
	if rule.MaxUses != nil && rule.UsedCount >= *rule.MaxUses {
		return ApplyCodeResult{}, ErrRuleMaxUses
	}
	if code.MaxUses != nil && code.UsedCount >= *code.MaxUses {
		return ApplyCodeResult{}, ErrCodeMaxUses
	}
	// A code pinned to one recipient only works for that address - the engine re-checks at eval time, this is just the early, explainable rejection
	if code.RestrictedToEmail != "" {
		email, err := s.repo.GetCartEmail(ctx, cartID)
		if err != nil {
			return ApplyCodeResult{}, err
		}
		if !codeEmailAllows(code, email) {
			return ApplyCodeResult{}, ErrCodeEmailRestricted
		}
	}
	if rule.PerCustomerLimit != nil || code.PerCustomerLimit != nil {
		email, err := s.repo.GetCartEmail(ctx, cartID)
		if err != nil {
			return ApplyCodeResult{}, err
		}
		if err := checkShopperLimits(ctx, s.repo, NewShopper(customerID, email), &channelID, rule, code); err != nil {
			return ApplyCodeResult{}, err
		}
	}
	// ApplyCode only handles gates that don't depend on cart contents - per-rule conditions including min subtotal are evaluated inside the engine, which the cart UI calls right after this returns
	if err := s.repo.ApplyCodeToCart(ctx, cartID, rule.ID, &code.ID); err != nil {
		return ApplyCodeResult{}, err
	}
	return ApplyCodeResult{Code: code, Rule: rule}, nil
}

// No-op for codes that aren't applied
func (s *Service) RemoveCode(ctx context.Context, cartID uuid.UUID, codeText string) error {
	codeText = strings.ToUpper(strings.TrimSpace(codeText))
	if codeText == "" {
		return nil
	}
	return s.repo.RemoveCodeFromCartByCode(ctx, cartID, codeText)
}

// Invalidation reasons are populated where applicable
func (s *Service) ListCartAppliedCodes(ctx context.Context, cartID uuid.UUID) ([]AppliedCodeRecord, error) {
	return s.repo.ListCartAppliedCodes(ctx, cartID)
}

// ---- Redemption (order placement, called inside the tx) ----

// Runs inside the order placement transaction - increments the rule's and code's used_count, writes a redemption audit row, and fires the action's RedemptionHook so loyalty plugins debit their own ledger in the same tx
func (s *Service) Redeem(ctx context.Context, tx *sql.Tx, env Environment, applied AppliedRule, customerID *uuid.UUID, orderID uuid.UUID, actionsForHooks []Action) error {
	repo := s.repo.WithTx(tx)
	rule, err := repo.GetRule(ctx, applied.RuleID)
	if err != nil {
		return fmt.Errorf("load rule for redemption check: %w", err)
	}
	var code Code
	if applied.CodeID != nil {
		code, err = repo.GetCode(ctx, *applied.CodeID)
		if err != nil {
			return fmt.Errorf("load code for redemption check: %w", err)
		}
		// The cart_applied_codes row was written when the shopper typed the code - re-check the window where it's actually consumed, so a code that expired between apply and checkout can't still discount
		// Auto-apply rules are deliberately exempt: they were live when the engine ran, and lapsing mid-checkout shouldn't fail the whole order
		if err := checkValidityWindow(rule, code); err != nil {
			return err
		}
	}
	// Cap-guarded increments that refuse once used_count hits max_uses The UPDATEs row-lock the rule and code, so concurrent redemptions serialize here and the per-customer re-checks below are race-free - the second tx blocks, then counts the first's committed row Eval already filters used-up rules and codes, so reaching the cap here means the last slot went to a concurrent checkout within the cache window - evict so the shopper's retry prices without the rule instead of failing forever on a discount it can never redeem
	if err := repo.IncrementRuleUsage(ctx, applied.RuleID); err != nil {
		if errors.Is(err, ErrRuleMaxUses) {
			s.engine.InvalidateCache()
		}
		return err
	}
	if applied.CodeID != nil {
		if err := repo.IncrementCodeUsage(ctx, *applied.CodeID); err != nil {
			if errors.Is(err, ErrCodeMaxUses) {
				s.engine.InvalidateCache()
			}
			return err
		}
	}
	// ApplyCode and the engine checked per-customer limits already, but that's read-then-act - re-check inside the redemption tx, where the counts land after the locking UPDATEs above
	if err := checkShopperLimits(ctx, repo, NewShopper(customerID, env.CustomerEmail()), env.ChannelID(), rule, code); err != nil {
		return err
	}
	if err := repo.RecordRedemption(ctx, applied.RuleID, applied.CodeID, customerID, orderID, applied.DiscountCents); err != nil {
		return err
	}
	// Loyalty and gift-card plugins debit their own ledger here, so a failed order rolls the debit back with it
	for _, action := range actionsForHooks {
		hook, ok := s.engine.registry.LookupHook(action.Type)
		if !ok {
			continue
		}
		if err := hook.Redeem(ctx, tx, env, newReadOnlyLedger(applied.DiscountCents), AppliedRuleContext{
			RuleID:   applied.RuleID,
			CodeID:   applied.CodeID,
			Priority: applied.Priority,
		}); err != nil {
			return fmt.Errorf("hook %s: %w", action.Type, err)
		}
	}
	return nil
}

// Refuses once the shopper - account or order email - has used up the rule's or the code's per-customer allowance on this channel - code is zero for an auto-apply rule
func checkShopperLimits(ctx context.Context, repo Repository, sh Shopper, channelID *uuid.UUID, rule Rule, code Code) error {
	codeLimited := code.ID != uuid.Nil && code.PerCustomerLimit != nil
	if !sh.known() || (rule.PerCustomerLimit == nil && !codeLimited) {
		return nil
	}
	var codeIDs []uuid.UUID
	if codeLimited {
		codeIDs = []uuid.UUID{code.ID}
	}
	byRule, byCode, err := repo.ShopperRedemptions(ctx, sh, channelID, []uuid.UUID{rule.ID}, codeIDs)
	if err != nil {
		return err
	}
	if rule.PerCustomerLimit != nil && byRule[rule.ID] >= *rule.PerCustomerLimit {
		return ErrPerCustomerLimitRule
	}
	if codeLimited && byCode[code.ID] >= *code.PerCustomerLimit {
		return ErrPerCustomerLimitCode
	}
	return nil
}

// Called by PlaceOrder after the order tx succeeds
func (s *Service) ClearCartCodes(ctx context.Context, tx *sql.Tx, cartID uuid.UUID) error {
	return s.repo.WithTx(tx).ClearCartAppliedCodes(ctx, cartID)
}

// ---- Validation error sentinels ----

type ValidationError struct {
	Reason string
}

func (e *ValidationError) Error() string { return "promotion: " + e.Reason }

var (
	ErrRuleInactive         = &ValidationError{Reason: "rule_inactive"}
	ErrRuleMaxUses          = &ValidationError{Reason: "rule_max_uses"}
	ErrRuleNotYetValid      = &ValidationError{Reason: "rule_not_yet_valid"}
	ErrRuleExpired          = &ValidationError{Reason: "rule_expired"}
	ErrCodeInactive         = &ValidationError{Reason: "code_inactive"}
	ErrCodeMaxUses          = &ValidationError{Reason: "code_max_uses"}
	ErrCodeNotYetValid      = &ValidationError{Reason: "code_not_yet_valid"}
	ErrCodeExpired          = &ValidationError{Reason: "code_expired"}
	ErrCodeOnAutoApplyRule  = &ValidationError{Reason: "code_belongs_to_auto_rule"}
	ErrCodeEmailRestricted  = &ValidationError{Reason: "code_email_restricted"}
	ErrPerCustomerLimitRule = &ValidationError{Reason: "per_customer_limit_rule"}
	ErrPerCustomerLimitCode = &ValidationError{Reason: "per_customer_limit_code"}
)

// Register the sentinels so the GraphQL presenter classifies them as ClassValidation - without this the storefront sees "internal error" instead of "code expired"
func init() {
	apperr.RegisterSentinel(ErrCodeNotFound, "PROMOTION_CODE_NOT_FOUND", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrSlugTaken, "PROMOTION_SLUG_TAKEN", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrCodeTaken, "PROMOTION_CODE_TAKEN", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrAmountNeedsChannel, "PROMOTION_AMOUNT_NEEDS_CHANNEL", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrRuleNotFound, "PROMOTION_RULE_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrRuleInactive, "PROMOTION_RULE_INACTIVE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrRuleMaxUses, "PROMOTION_RULE_MAX_USES", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrRuleNotYetValid, "PROMOTION_RULE_NOT_YET_VALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrRuleExpired, "PROMOTION_RULE_EXPIRED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrCodeInactive, "PROMOTION_CODE_INACTIVE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrCodeMaxUses, "PROMOTION_CODE_MAX_USES", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrCodeNotYetValid, "PROMOTION_CODE_NOT_YET_VALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrCodeExpired, "PROMOTION_CODE_EXPIRED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrCodeOnAutoApplyRule, "PROMOTION_CODE_ON_AUTO_APPLY_RULE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrCodeEmailRestricted, "PROMOTION_CODE_EMAIL_RESTRICTED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrPerCustomerLimitRule, "PROMOTION_PER_CUSTOMER_LIMIT_RULE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrPerCustomerLimitCode, "PROMOTION_PER_CUSTOMER_LIMIT_CODE", apperr.ClassValidation)
}

// The code-level window only - the rule-level one is already filtered out by ListActiveRulesForChannel, so eval-time code resolution needn't re-check it
func codeWindowOpen(c Code, now time.Time) bool {
	if c.ValidFrom != nil && now.Before(*c.ValidFrom) {
		return false
	}
	if c.ValidTo != nil && now.After(*c.ValidTo) {
		return false
	}
	return true
}

// An empty restriction means anyone - an unknown shopper email can't satisfy a restriction, so a pinned code fails closed
func codeEmailAllows(c Code, email string) bool {
	if c.RestrictedToEmail == "" {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(email), strings.TrimSpace(c.RestrictedToEmail))
}

func checkValidityWindow(rule Rule, code Code) error {
	now := nowFunc()
	// Code-level wins, and a NULL field means no bound
	from := rule.ValidFrom
	if code.ValidFrom != nil {
		from = code.ValidFrom
	}
	to := rule.ValidTo
	if code.ValidTo != nil {
		to = code.ValidTo
	}
	if from != nil && now.Before(*from) {
		return ErrCodeNotYetValid
	}
	if to != nil && now.After(*to) {
		return ErrCodeExpired
	}
	return nil
}

// ---- i18n rule contents ----

// The spelling a translation is stored, matched and deleted under - the locales table's own, which is also what a storefront asks in
func NormalizeLocale(code string) string { return strings.ToLower(strings.TrimSpace(code)) }

func (s *Service) UpsertRuleContent(ctx context.Context, in RuleContentInput) (RuleContent, error) {
	in.Locale = NormalizeLocale(in.Locale)
	if in.Locale == "" {
		return RuleContent{}, apperr.Invalid("locale is required")
	}
	// A row for a locale the install doesn't have is never read by anything
	if s.locales != nil {
		if err := s.locales.EnsureExists(ctx, in.Locale); err != nil {
			return RuleContent{}, err
		}
	}
	return s.repo.UpsertRuleContent(ctx, in)
}

func (s *Service) ListRuleContents(ctx context.Context, ruleID uuid.UUID) ([]RuleContent, error) {
	return s.repo.ListRuleContents(ctx, ruleID)
}

func (s *Service) DeleteRuleContent(ctx context.Context, ruleID uuid.UUID, locale string) error {
	return s.repo.DeleteRuleContent(ctx, ruleID, NormalizeLocale(locale))
}

// LocalizedContents is each rule's wording for a page in this locale, read down one ladder wherever a shopper sees it - the cart, a
// product's badges, the list of offers. Each field is the first non-empty one down the ladder, so a German row with a label and no
// terms takes its terms from the next rung. A rule worded on no rung is absent, and its own public_label and pill_text are the
// caller's last step
func (s *Service) LocalizedContents(ctx context.Context, ruleIDs []uuid.UUID, locale string) (map[uuid.UUID]LocalizedContent, error) {
	chain := s.localeLadder(ctx, locale)
	if len(ruleIDs) == 0 || len(chain) == 0 {
		return map[uuid.UUID]LocalizedContent{}, nil
	}
	rows, err := s.repo.ListRuleContentsInLocales(ctx, ruleIDs, chain)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]LocalizedContent, len(rows))
	for ruleID, have := range rows {
		if c := pickLocalized(have, chain); c != (LocalizedContent{}) {
			out[ruleID] = c
		}
	}
	return out, nil
}

func (s *Service) localeLadder(ctx context.Context, locale string) []string {
	if s.localeChain != nil {
		return s.localeChain(ctx, locale)
	}
	if locale = NormalizeLocale(locale); locale != "" {
		return []string{locale}
	}
	return nil
}

// Field by field, the first locale of the chain whose row has something in it - blanks count as nothing
func pickLocalized(have []RuleContent, chain []string) LocalizedContent {
	var out LocalizedContent
	for _, code := range chain {
		for _, row := range have {
			if NormalizeLocale(row.Locale) != code {
				continue
			}
			if out.Label == "" && strings.TrimSpace(row.Label) != "" {
				out.Label = row.Label
			}
			if out.Terms == "" && strings.TrimSpace(row.Terms) != "" {
				out.Terms = row.Terms
			}
			if out.PillText == "" && strings.TrimSpace(row.PillText) != "" {
				out.PillText = row.PillText
			}
		}
	}
	return out
}

// Batched form for DataLoader paths - one Condition per row for the caller to group by RuleID, one SQL roundtrip no matter how many rules
func (s *Service) ListConditionsByRules(ctx context.Context, ruleIDs []uuid.UUID) ([]Condition, error) {
	return s.repo.ListConditionsByRules(ctx, ruleIDs)
}

// Reads the engine's in-process cache, exposed so storefront resolvers can iterate rules themselves and route per-rule lookups through DataLoaders
func (s *Service) ActiveRulesForChannel(ctx context.Context, channelID *uuid.UUID) ([]Rule, error) {
	return loadCachedActiveRules(ctx, s.engine.cache, s.repo, channelID)
}

// ---- Analytics ----

func (s *Service) AnalyticsByRule(ctx context.Context, start, end time.Time, scope AnalyticsScope) ([]RuleAnalytics, error) {
	return s.repo.AnalyticsByRule(ctx, start, end, scope)
}

func (s *Service) AnalyticsTotals(ctx context.Context, start, end time.Time, scope AnalyticsScope) (AnalyticsTotals, error) {
	return s.repo.AnalyticsTotals(ctx, start, end, scope)
}

func (s *Service) AnalyticsDaily(ctx context.Context, start, end time.Time, ruleID *uuid.UUID, scope AnalyticsScope) ([]AnalyticsDailyPoint, error) {
	return s.repo.AnalyticsDaily(ctx, start, end, ruleID, scope)
}

// ---- Simulate ----

// Evaluates against a synthetic environment and returns the full trace - every rule walked with match status, skip reason and discount contribution - so operators can answer "why didn't X fire?" without touching real carts
func (s *Service) Simulate(ctx context.Context, env Environment) (EvalResult, error) {
	return s.engine.Evaluate(WithTrace(ctx), env)
}

// ---- Cart evaluation ----

// Transport-agnostic input callers populate from whatever cart shape they hold The customer's group slug is pre-resolved by the caller - promotion deliberately doesn't import customer, keeping the layering one-way Everything derivable from CustomerID and the line SKUs is resolved HERE rather than by each caller, because it kept drifting: the storefront passed segments and no country while order placement passed country and no segments, so a segment-gated promo discounted the cart and then vanished at checkout, and a country-gated one did the reverse
type CartEvalInput struct {
	CartID            uuid.UUID
	SubtotalCents     int64
	Currency          string
	CountryCode       string // optional - shipping country, "" when unknown
	ChannelID         *uuid.UUID
	ChannelSlug       string
	CustomerID        *uuid.UUID
	CustomerGroupSlug string
	// The shopper's checkout email, for codes pinned to one recipient - left empty, the cart's own email is looked up instead
	CustomerEmail string
	// Leave nil to have the wired segment lookup resolve them from CustomerID - pass a non-nil slice only to override, which the admin simulator does
	CustomerSegmentSlugs []string
	Lines                []CartLineView
}

// Callers building a display reconcile the engine result with the cart_applied_codes rows; callers stamping totals read only Result.Ledger
type CartEvalResult struct {
	Result          EvalResult
	ManuallyApplied []AppliedCodeRecord
}

// Centralising the env build is what stops the storefront and order placement drifting over which fields they fill - the segment and catalog enrichment below is here for the same reason
func (s *Service) EvaluateCart(ctx context.Context, in CartEvalInput) (CartEvalResult, error) {
	s.enrichCartEvalInput(ctx, &in)
	applied, err := s.repo.ListCartAppliedCodes(ctx, in.CartID)
	if err != nil {
		return CartEvalResult{}, fmt.Errorf("load cart applied codes: %w", err)
	}
	codeTexts := make([]string, 0, len(applied))
	for _, a := range applied {
		if a.CodeText != "" && a.InvalidatedCode == "" {
			codeTexts = append(codeTexts, a.CodeText)
		}
	}
	// Who the shopper is matters to a code - it can be pinned to one address - and to any rule that counts per customer: the
	// checkout counts the account and the order email, so the cart has to know the email too or it shows an offer the order
	// then drops. A cart with neither skips the lookup entirely
	email := in.CustomerEmail
	if email == "" && (len(codeTexts) > 0 || s.countsPerCustomer(ctx, in.ChannelID)) {
		email, err = s.repo.GetCartEmail(ctx, in.CartID)
		if err != nil {
			return CartEvalResult{}, fmt.Errorf("load cart email: %w", err)
		}
	}
	env := BuildEnvironment(EnvironmentInput{
		SubtotalCents:        in.SubtotalCents,
		Currency:             in.Currency,
		CountryCode:          in.CountryCode,
		ChannelID:            in.ChannelID,
		ChannelSlug:          in.ChannelSlug,
		CustomerID:           in.CustomerID,
		CustomerGroupSlug:    in.CustomerGroupSlug,
		CustomerEmail:        email,
		CustomerSegmentSlugs: in.CustomerSegmentSlugs,
		Lines:                in.Lines,
		AppliedCodes:         codeTexts,
	})
	res, err := s.engine.Evaluate(ctx, env)
	if err != nil {
		return CartEvalResult{}, fmt.Errorf("promotion engine: %w", err)
	}
	s.reconcileAppliedCodes(ctx, in.CartID, in.ChannelID, email, applied, res)
	return CartEvalResult{Result: res, ManuallyApplied: applied}, nil
}

// Fills in whatever the caller left for us: the customer's segment slugs and each line's catalog facts. Best-effort throughout - a lookup
// failure leaves the field empty, so the affected conditions simply don't match rather than failing the whole cart price
func (s *Service) enrichCartEvalInput(ctx context.Context, in *CartEvalInput) {
	if in.CustomerSegmentSlugs == nil && in.CustomerID != nil && s.segments != nil {
		if slugs, err := s.segments.SlugsForCustomer(ctx, *in.CustomerID); err == nil {
			in.CustomerSegmentSlugs = slugs
		} else {
			slog.WarnContext(ctx, "promotion: resolve customer segments", "customer", *in.CustomerID, "err", err)
		}
	}
	if s.productAttrs == nil || len(in.Lines) == 0 {
		return
	}
	skus := make([]string, 0, len(in.Lines))
	for _, l := range in.Lines {
		if l.ProductSKU != "" {
			skus = append(skus, l.ProductSKU)
		}
	}
	if len(skus) == 0 {
		return
	}
	attrs, err := s.productAttrs.PromotionLineAttrs(ctx, skus)
	if err != nil {
		slog.WarnContext(ctx, "promotion: resolve line product attrs", "err", err)
		return
	}
	for i := range in.Lines {
		a, ok := attrs[in.Lines[i].ProductSKU]
		if !ok {
			continue
		}
		// A caller that already knows a field wins - the admin simulator hands in synthetic kinds and categories
		if in.Lines[i].ProductID == uuid.Nil {
			in.Lines[i].ProductID = a.ProductID
		}
		if in.Lines[i].ProductKind == "" {
			in.Lines[i].ProductKind = a.Kind
		}
		if len(in.Lines[i].CategoryIDs) == 0 {
			in.Lines[i].CategoryIDs = a.CategoryIDs
		}
		if len(in.Lines[i].AttributeKVs) == 0 {
			in.Lines[i].AttributeKVs = a.AttributeKVs
		}
	}
}

// Whether a rule running on the channel without a code has a per-customer limit - read off the engine's cached rules, so a cart
// costs no query to find out. A rule that needs a code is not asked: its code on the cart already triggers the email lookup
func (s *Service) countsPerCustomer(ctx context.Context, channelID *uuid.UUID) bool {
	rules, err := loadCachedActiveRules(ctx, s.engine.cache, s.repo, channelID)
	if err != nil {
		return false // the evaluation that follows reports it
	}
	return slices.ContainsFunc(rules, func(r Rule) bool { return !r.RequiresCode && r.PerCustomerLimit != nil })
}

// reconcileAppliedCodes stamps why onto applied codes whose rule no longer fires, so the shopper sees WHY the discount vanished instead of a silent zero. Terminal states (expired, disabled, used up) persist and stop refiring; a transient miss (the wrong email, a cart that no longer qualifies) is worked out again on every read, so the code refires once the shopper mends it
func (s *Service) reconcileAppliedCodes(ctx context.Context, cartID uuid.UUID, channelID *uuid.UUID, email string, applied []AppliedCodeRecord, res EvalResult) {
	fired := make(map[uuid.UUID]bool, len(res.Applied))
	for _, ar := range res.Applied {
		fired[ar.RuleID] = true
	}
	for i := range applied {
		a := &applied[i]
		if a.CodeText == "" || a.InvalidatedCode != "" || fired[a.RuleID] {
			continue
		}
		code, terminal := s.appliedFailureCode(ctx, *a, channelID, email)
		a.InvalidatedCode = code
		if terminal {
			// Best-effort - a failed write just re-derives the code on the next eval
			if err := s.repo.MarkCartCodeInvalidated(ctx, cartID, a.RuleID, code); err != nil {
				slog.WarnContext(ctx, "promotion: mark code invalidated", "cart", cartID, "rule", a.RuleID, "err", err)
			}
		}
	}
}

// One of the Invalid* codes - the storefront words it, so nothing here is copy
func (s *Service) appliedFailureCode(ctx context.Context, a AppliedCodeRecord, channelID *uuid.UUID, email string) (code string, terminal bool) {
	rule, err := s.repo.GetRule(ctx, a.RuleID)
	if err != nil {
		return InvalidUnavailable, true
	}
	if !rule.IsActive {
		return InvalidUnavailable, true
	}
	// The rule was moved to another channel after the code went onto this cart - here it is no longer a code at all
	if rule.ChannelID != nil && (channelID == nil || *rule.ChannelID != *channelID) {
		return InvalidUnavailable, true
	}
	var applied Code
	if a.CodeID != nil {
		if c, err := s.repo.GetCode(ctx, *a.CodeID); err == nil {
			applied = c
		}
	}
	if err := checkValidityWindow(rule, applied); err != nil {
		return InvalidExpired, true
	}
	if (rule.MaxUses != nil && rule.UsedCount >= *rule.MaxUses) ||
		(applied.MaxUses != nil && applied.UsedCount >= *applied.MaxUses) {
		return InvalidUsageLimitReached, true
	}
	if applied.ID != uuid.Nil && !applied.IsActive {
		return InvalidUnavailable, true
	}
	// Not terminal - the shopper can still put the right address in the checkout email field and have the code refire
	if !codeEmailAllows(applied, email) {
		return InvalidEmailRestricted, false
	}
	return InvalidNotQualifying, false
}

// One row per applied rule - SubtotalDiscount is that rule's contribution, and FreeShipping repeats the whole-cart flag for caller convenience
type AppliedRuleSummary struct {
	Code             string // empty for auto-apply rules
	RuleID           uuid.UUID
	RuleName         string
	PublicLabel      string
	SubtotalDiscount int64
	FreeShipping     bool
	// Empty while the code counts, else one of the Invalid* codes, with the English sentence it stands for beside it for a storefront that still prints that
	InvalidatedCode   string
	InvalidatedReason string
	// False means the rule auto-applied, so the storefront hides "Remove" - auto rules can only be invalidated by changing the cart
	RequiresCode bool
	// SKU and quantity from each core.add_free_gift action - the resolver resolves SKUs to product info and computes the in-cart flag, keeping this service catalog-agnostic
	FreeGiftOffers []FreeGiftOffer
}

// Raw (SKU, qty) from one core.add_free_gift action's params, enriched by the resolver before it reaches the storefront
type FreeGiftOffer struct {
	ProductSKU string
	Quantity   float64
}

// Manually-applied rows first in cart-row order, then auto-apply rules that fired without a code
// A rule that fails to look up is dropped silently - rare, and it shouldn't break the rest of the display
// PublicLabel is the wording for a page in locale, down LocalizedContents' ladder to the rule's own label
func (s *Service) BuildAppliedSummary(ctx context.Context, in CartEvalResult, locale string) []AppliedRuleSummary {
	ruleDiscount := map[uuid.UUID]int64{}
	ids := make([]uuid.UUID, 0, len(in.ManuallyApplied)+len(in.Result.Applied))
	for _, ar := range in.Result.Applied {
		ruleDiscount[ar.RuleID] = ar.DiscountCents
		ids = append(ids, ar.RuleID)
	}
	for _, a := range in.ManuallyApplied {
		ids = append(ids, a.RuleID)
	}
	// one query each for the rules and their actions - this runs on every cart render
	rules, err := s.repo.GetRulesByIDs(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "promotion: load applied rules", "err", err)
		return nil
	}
	// A cart still renders when the wording can't be read - each rule shows its own label
	contents, err := s.LocalizedContents(ctx, ids, locale)
	if err != nil {
		slog.WarnContext(ctx, "promotion: localized applied labels", "locale", locale, "err", err)
	}
	gifts := s.freeGiftOffersForRules(ctx, ids)
	freeShip := in.Result.Ledger.FreeShipping()
	seen := map[uuid.UUID]bool{}
	out := make([]AppliedRuleSummary, 0, len(in.Result.Applied))
	for _, a := range in.ManuallyApplied {
		rule, ok := rules[a.RuleID]
		if !ok {
			continue
		}
		seen[rule.ID] = true
		out = append(out, AppliedRuleSummary{
			Code:              a.CodeText,
			RuleID:            rule.ID,
			RuleName:          rule.Name,
			PublicLabel:       cmp.Or(contents[rule.ID].Label, rule.PublicLabel),
			SubtotalDiscount:  ruleDiscount[rule.ID],
			FreeShipping:      freeShip,
			InvalidatedCode:   a.InvalidatedCode,
			InvalidatedReason: InvalidReasonText(a.InvalidatedCode),
			RequiresCode:      rule.RequiresCode,
			FreeGiftOffers:    gifts[rule.ID],
		})
	}
	for _, ar := range in.Result.Applied {
		rule, ok := rules[ar.RuleID]
		if seen[ar.RuleID] || !ok {
			continue
		}
		out = append(out, AppliedRuleSummary{
			RuleID:           rule.ID,
			RuleName:         rule.Name,
			PublicLabel:      cmp.Or(contents[rule.ID].Label, rule.PublicLabel),
			SubtotalDiscount: ar.DiscountCents,
			FreeShipping:     freeShip,
			RequiresCode:     rule.RequiresCode,
			FreeGiftOffers:   gifts[rule.ID],
		})
	}
	return out
}

func (s *Service) freeGiftOffersForRules(ctx context.Context, ruleIDs []uuid.UUID) map[uuid.UUID][]FreeGiftOffer {
	if len(ruleIDs) == 0 {
		return nil
	}
	actions, err := s.repo.ListActionsByRules(ctx, ruleIDs)
	if err != nil {
		return nil
	}
	out := map[uuid.UUID][]FreeGiftOffer{}
	for _, a := range actions {
		if a.Type != "core.add_free_gift" {
			continue
		}
		var p struct {
			ProductSKU string  `json:"product_sku"`
			Qty        float64 `json:"qty"`
		}
		if !dbconn.DecodeJSON(ctx, "promotion_rules.actions", a.RuleID.String()+" "+a.Type, a.Params, &p) {
			continue
		}
		if p.ProductSKU == "" || p.Qty <= 0 {
			continue
		}
		out[a.RuleID] = append(out[a.RuleID], FreeGiftOffer{ProductSKU: p.ProductSKU, Quantity: p.Qty})
	}
	return out
}

// ---- Display ----

// A rule as it badges one product on a page in one locale - Label and PillText are already read down the locale ladder to the rule's own
type ProductDisplay struct {
	Rule     Rule
	Label    string
	PillText string
}

// BadgeWording is what a rule's badge says on a page: the label and the pill in the page's language, each ending at the rule's own
func BadgeWording(r Rule, c LocalizedContent) (label, pill string) {
	return cmp.Or(c.Label, r.PublicLabel), cmp.Or(c.PillText, r.PillText)
}

// HasBadge says whether a rule has anything to put on a product: a label image (PLP sticker), a banner (PDP hero), or a pill. It
// takes the pill BadgeWording gave, so a pill written only as a translation still badges on the pages in that language
func HasBadge(r Rule, pill string) bool {
	return r.LabelMediaID != nil || r.BannerMediaID != nil || pill != ""
}

// Rules whose product-level conditions match the candidate AND that have a badge to show on a page in this locale, priority ascending - the storefront's PLP/PDP promotional creative. Cart-level conditions are NOT evaluated: badges are informational, see MatchesProduct
func (s *Service) DisplaysForProduct(ctx context.Context, channelID *uuid.UUID, channelSlug string, p ProductCandidate, locale string) ([]ProductDisplay, error) {
	rules, err := loadCachedActiveRules(ctx, s.engine.cache, s.repo, channelID)
	if err != nil {
		return nil, err
	}
	// The cache only stores rules, so load conditions fresh - ShowsOn needs them, and one batched query for every active rule is a single cheap roundtrip
	if len(rules) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(rules))
	for i, r := range rules {
		ids[i] = r.ID
	}
	conds, err := s.repo.ListConditionsByRules(ctx, ids)
	if err != nil {
		return nil, err
	}
	byRule := make(map[uuid.UUID][]Condition, len(rules))
	for _, c := range conds {
		byRule[c.RuleID] = append(byRule[c.RuleID], c)
	}
	// A badge still renders when the wording can't be read - each rule shows its own
	contents, err := s.LocalizedContents(ctx, ids, locale)
	if err != nil {
		slog.WarnContext(ctx, "promotion: localized badge wording", "locale", locale, "err", err)
	}
	out := make([]ProductDisplay, 0, len(rules))
	for i := range rules {
		r := rules[i]
		label, pill := BadgeWording(r, contents[r.ID])
		if !HasBadge(r, pill) {
			continue
		}
		r.Conditions = byRule[r.ID]
		if !s.ShowsOn(ctx, r, p, channelID, channelSlug) {
			continue
		}
		out = append(out, ProductDisplay{Rule: r, Label: label, PillText: pill})
	}
	return out, nil
}

// Hooks observe what the engine emitted but can't mutate it - the totals are already stamped on the order row, so mutation here would just be confusing
// A degenerate Ledger keeps the hook signature aligned with action.Apply
type readOnlyLedger struct{ discount int64 }

func newReadOnlyLedger(discount int64) Ledger {
	return &readOnlyLedger{discount: discount}
}

func (l *readOnlyLedger) AddSubtotalDiscount(int64)            {}
func (l *readOnlyLedger) AddLineAdjustment(uuid.UUID, int64)   {}
func (l *readOnlyLedger) SetFreeShipping([]string)             {}
func (l *readOnlyLedger) SetShippingOverride(int64)            {}
func (l *readOnlyLedger) AddFreeGift(string, float64)          {}
func (l *readOnlyLedger) CapSubtotalDiscount(int64)            {}
func (l *readOnlyLedger) SubtotalDiscountCents() int64         { return l.discount }
func (l *readOnlyLedger) LineAdjustments() map[uuid.UUID]int64 { return nil }
func (l *readOnlyLedger) LineAdjustment(uuid.UUID) int64       { return 0 }
func (l *readOnlyLedger) FreeShipping() bool                   { return false }
func (l *readOnlyLedger) FreeShippingMethods() []string        { return nil }
func (l *readOnlyLedger) ShippingOverride() *int64             { return nil }
func (l *readOnlyLedger) FreeGifts() []FreeGift                { return nil }
