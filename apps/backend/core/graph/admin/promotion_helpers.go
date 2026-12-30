package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/internal/ptr"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// Codes are NOT hydrated here - the PromotionRule.codes field resolver loads them lazily so list pages cost one SELECT count instead of N+1 code fetches
func promotionRuleToModel(r promotion.Rule) *model.PromotionRule {
	out := &model.PromotionRule{
		ID:               r.ID.String(),
		Slug:             r.Slug,
		Name:             r.Name,
		Description:      r.Description,
		PublicLabel:      r.PublicLabel,
		ChannelID:        uuidPtrToStringPtr(r.ChannelID),
		RequiresCode:     r.RequiresCode,
		Priority:         r.Priority,
		StopAfterApply:   stopModeToGQL(r.StopAfterApply),
		ExclusivityGroup: r.ExclusivityGroup,
		ValidFrom:        r.ValidFrom,
		ValidTo:          r.ValidTo,
		ScheduleJSON:     rawMessageToAny(r.ScheduleJSON),
		MaxUses:          r.MaxUses,
		PerCustomerLimit: r.PerCustomerLimit,
		UsedCount:        r.UsedCount,
		IsActive:         r.IsActive,
		Conditions:       conditionsToModel(r.Conditions),
		Actions:          actionsToModel(r.Actions),
		CreatedByAdminID: uuidPtrToStringPtr(r.CreatedByAdminID),
		UpdatedByAdminID: uuidPtrToStringPtr(r.UpdatedByAdminID),
		LabelMediaID:     uuidPtrToStringPtr(r.LabelMediaID),
		BannerMediaID:    uuidPtrToStringPtr(r.BannerMediaID),
		PillText:         r.PillText,
		PillTextColor:    r.PillTextColor,
		PillBgColor:      r.PillBgColor,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
	return out
}

// hydratedRuleToModel is promotionRuleToModel for a rule read with its conditions and actions, which is what says whether it
// holds a money amount without a channel to give it a currency
func (r *Resolver) hydratedRuleToModel(ctx context.Context, rule promotion.Rule) (*model.PromotionRule, error) {
	manage, err := auth.LoadPermittedChannels(ctx, r.AdminSvc, "promotions.manage")
	if err != nil {
		return nil, err
	}
	out := promotionRuleToModel(rule)
	out.NeedsChannel = r.PromotionSvc.NeedsChannel(rule)
	out.CanManage = manage.AllowsOptional(rule.ChannelID)
	return out, nil
}

func conditionsToModel(in []promotion.Condition) []*model.PromotionCondition {
	out := make([]*model.PromotionCondition, len(in))
	for i, c := range in {
		out[i] = &model.PromotionCondition{
			ID:            c.ID.String(),
			Type:          c.Type,
			Params:        rawMessageToAny(c.Params),
			ParamsVersion: c.ParamsVersion,
			SortOrder:     c.SortOrder,
		}
	}
	return out
}

func actionsToModel(in []promotion.Action) []*model.PromotionAction {
	out := make([]*model.PromotionAction, len(in))
	for i, a := range in {
		out[i] = &model.PromotionAction{
			ID:            a.ID.String(),
			Type:          a.Type,
			Params:        rawMessageToAny(a.Params),
			ParamsVersion: a.ParamsVersion,
			SortOrder:     a.SortOrder,
		}
	}
	return out
}

func promotionCodeToModel(c promotion.Code) *model.PromotionCode {
	return &model.PromotionCode{
		ID:                c.ID.String(),
		RuleID:            c.RuleID.String(),
		Code:              c.Code,
		MaxUses:           c.MaxUses,
		PerCustomerLimit:  c.PerCustomerLimit,
		ValidFrom:         c.ValidFrom,
		ValidTo:           c.ValidTo,
		RestrictedToEmail: c.RestrictedToEmail,
		UsedCount:         c.UsedCount,
		IsActive:          c.IsActive,
		CreatedAt:         c.CreatedAt,
		UpdatedAt:         c.UpdatedAt,
	}
}

// ID stays zero for the repo to set, UsedCount stays zero for the Redeem path to own
func createInputToRule(in model.CreatePromotionRuleInput) (promotion.Rule, error) {
	channelID, err := optionalUUID(in.ChannelID)
	if err != nil {
		return promotion.Rule{}, fmt.Errorf("channelId: %w", err)
	}
	r := promotion.Rule{
		Slug:             in.Slug,
		Name:             in.Name,
		Description:      ptr.Deref(in.Description),
		PublicLabel:      ptr.Deref(in.PublicLabel),
		ChannelID:        channelID,
		RequiresCode:     ptr.DerefOr(in.RequiresCode, true),
		Priority:         ptr.Deref(in.Priority),
		StopAfterApply:   stopModeFromGQLPtr(in.StopAfterApply),
		ExclusivityGroup: ptr.Deref(in.ExclusivityGroup),
		ValidFrom:        in.ValidFrom,
		ValidTo:          in.ValidTo,
		MaxUses:          in.MaxUses,
		PerCustomerLimit: in.PerCustomerLimit,
		IsActive:         ptr.DerefOr(in.IsActive, true),
	}
	if in.ScheduleJSON != nil {
		raw, err := anyToRawMessage(in.ScheduleJSON)
		if err != nil {
			return promotion.Rule{}, fmt.Errorf("scheduleJson: %w", err)
		}
		r.ScheduleJSON = raw
	}
	if in.LabelMediaID != nil {
		id, err := optionalUUID(in.LabelMediaID)
		if err != nil {
			return promotion.Rule{}, fmt.Errorf("labelMediaId: %w", err)
		}
		r.LabelMediaID = id
	}
	if in.BannerMediaID != nil {
		id, err := optionalUUID(in.BannerMediaID)
		if err != nil {
			return promotion.Rule{}, fmt.Errorf("bannerMediaId: %w", err)
		}
		r.BannerMediaID = id
	}
	if in.PillText != nil {
		r.PillText = *in.PillText
	}
	if in.PillTextColor != nil {
		r.PillTextColor = *in.PillTextColor
	}
	if in.PillBgColor != nil {
		r.PillBgColor = *in.PillBgColor
	}
	return r, nil
}

func updateInputToRule(existing promotion.Rule, in model.UpdatePromotionRuleInput) (promotion.Rule, error) {
	r := existing
	if in.Slug != nil {
		r.Slug = *in.Slug
	}
	if in.Name != nil {
		r.Name = *in.Name
	}
	if in.Description != nil {
		r.Description = *in.Description
	}
	if in.PublicLabel != nil {
		r.PublicLabel = *in.PublicLabel
	}
	if in.ChannelID != nil {
		if *in.ChannelID == "" { // empty string clears the scope, meaning all stores
			r.ChannelID = nil
		} else {
			id, err := uuid.Parse(*in.ChannelID)
			if err != nil {
				return promotion.Rule{}, apperr.New("INVALID_ID", apperr.ClassValidation, "channelId: "+apperr.Quote(err))
			}
			r.ChannelID = &id
		}
	}
	if in.RequiresCode != nil {
		r.RequiresCode = *in.RequiresCode
	}
	if in.Priority != nil {
		r.Priority = *in.Priority
	}
	if in.StopAfterApply != nil {
		r.StopAfterApply = stopModeFromGQL(*in.StopAfterApply)
	}
	if in.ExclusivityGroup != nil {
		r.ExclusivityGroup = *in.ExclusivityGroup
	}
	if in.ValidFrom != nil {
		r.ValidFrom = in.ValidFrom
	}
	if in.ValidTo != nil {
		r.ValidTo = in.ValidTo
	}
	if in.MaxUses != nil {
		r.MaxUses = in.MaxUses
	}
	if in.PerCustomerLimit != nil {
		r.PerCustomerLimit = in.PerCustomerLimit
	}
	// A null above means "leave it", so taking a date or a cap off a rule is asked for by name - after the values, so a clear wins
	if ptr.Deref(in.ClearValidFrom) {
		r.ValidFrom = nil
	}
	if ptr.Deref(in.ClearValidTo) {
		r.ValidTo = nil
	}
	if ptr.Deref(in.ClearMaxUses) {
		r.MaxUses = nil
	}
	if ptr.Deref(in.ClearPerCustomerLimit) {
		r.PerCustomerLimit = nil
	}
	if in.IsActive != nil {
		r.IsActive = *in.IsActive
	}
	if in.ScheduleJSON != nil {
		raw, err := anyToRawMessage(in.ScheduleJSON)
		if err != nil {
			return promotion.Rule{}, fmt.Errorf("scheduleJson: %w", err)
		}
		r.ScheduleJSON = raw
	}
	if in.LabelMediaID != nil {
		id, err := optionalUUID(in.LabelMediaID)
		if err != nil {
			return promotion.Rule{}, fmt.Errorf("labelMediaId: %w", err)
		}
		r.LabelMediaID = id
	}
	if in.BannerMediaID != nil {
		id, err := optionalUUID(in.BannerMediaID)
		if err != nil {
			return promotion.Rule{}, fmt.Errorf("bannerMediaId: %w", err)
		}
		r.BannerMediaID = id
	}
	if in.PillText != nil {
		r.PillText = *in.PillText
	}
	if in.PillTextColor != nil {
		r.PillTextColor = *in.PillTextColor
	}
	if in.PillBgColor != nil {
		r.PillBgColor = *in.PillBgColor
	}
	return r, nil
}

func conditionInputsToDomain(in []*model.PromotionConditionInput) ([]promotion.Condition, error) {
	out := make([]promotion.Condition, len(in))
	for i, c := range in {
		raw, err := anyToRawMessage(c.Params)
		if err != nil {
			return nil, fmt.Errorf("condition[%d].params: %w", i, err)
		}
		out[i] = promotion.Condition{
			Type:          c.Type,
			Params:        raw,
			ParamsVersion: derefInt32Default(c.ParamsVersion, 1),
			SortOrder:     derefInt32WithIndex(c.SortOrder, i),
		}
	}
	return out, nil
}

func actionInputsToDomain(in []*model.PromotionActionInput) ([]promotion.Action, error) {
	out := make([]promotion.Action, len(in))
	for i, a := range in {
		raw, err := anyToRawMessage(a.Params)
		if err != nil {
			return nil, fmt.Errorf("action[%d].params: %w", i, err)
		}
		out[i] = promotion.Action{
			Type:          a.Type,
			Params:        raw,
			ParamsVersion: derefInt32Default(a.ParamsVersion, 1),
			SortOrder:     derefInt32WithIndex(a.SortOrder, i),
		}
	}
	return out, nil
}

// ---- enum mapping ----

func stopModeToGQL(m promotion.StopMode) model.PromotionStopMode {
	switch m {
	case promotion.StopAll:
		return model.PromotionStopModeAll
	case promotion.StopSameActionType:
		return model.PromotionStopModeSameActionType
	default:
		return model.PromotionStopModeNone
	}
}

func stopModeFromGQL(m model.PromotionStopMode) promotion.StopMode {
	switch m {
	case model.PromotionStopModeAll:
		return promotion.StopAll
	case model.PromotionStopModeSameActionType:
		return promotion.StopSameActionType
	default:
		return promotion.StopNone
	}
}

func stopModeFromGQLPtr(m *model.PromotionStopMode) promotion.StopMode {
	if m == nil {
		return promotion.StopNone
	}
	return stopModeFromGQL(*m)
}

// ---- scalar conversion helpers ----

func uuidPtrToStringPtr(u *uuid.UUID) *string {
	if u == nil {
		return nil
	}
	s := u.String()
	return &s
}

func optionalUUID(s *string) (*uuid.UUID, error) {
	if s == nil || *s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(*s)
	if err != nil {
		return nil, apperr.New("INVALID_ID", apperr.ClassValidation, apperr.Quote(err)).At(1)
	}
	return &id, nil
}

func derefInt32Default(i *int32, def int32) int32 {
	if i == nil {
		return def
	}
	return *i
}

func derefInt32WithIndex(i *int32, idx int) int32 { // falling back to the list index keeps ordering stable when no sort order was supplied
	if i == nil {
		return int32(idx)
	}
	return *i
}

func anyToRawMessage(v any) (json.RawMessage, error) { // gqlgen already decoded the inbound JSON, so this re-marshals it
	if v == nil {
		return json.RawMessage("null"), nil
	}
	if raw, ok := v.(json.RawMessage); ok {
		return raw, nil
	}
	return json.Marshal(v)
}

func rawMessageToAny(raw json.RawMessage) any { // empty and null both surface as nil, which is GraphQL null
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	return v
}

// Quietly nil on a missing id or unknown asset rather than erroring - the UI already handles the "no media" state
func (r *promotionRuleResolver) loadPromotionMedia(ctx context.Context, mediaID *string) (*model.MediaAsset, error) {
	if mediaID == nil || *mediaID == "" || r.MediaLibrarySvc == nil {
		return nil, nil
	}
	id, err := uuid.Parse(*mediaID)
	if err != nil {
		return nil, nil
	}
	asset, err := r.MediaLibrarySvc.GetAsset(ctx, id)
	if err != nil {
		return nil, nil
	}
	return toMediaAssetModel(asset), nil
}

// The analytics SQL is inclusive on both bounds, so epoch-to-now turns "leave both blank" into "all time"
func defaultAnalyticsRange(start, end *time.Time) (time.Time, time.Time) {
	s := time.Unix(0, 0)
	e := time.Now()
	if start != nil {
		s = *start
	}
	if end != nil {
		e = *end
	}
	return s, e
}

// Synthetic payload only - the simulate path never touches a real cart or customer, so operators can what-if without persisting anything
// The synthetic cart a simulation runs on. Given a channel it is that channel's cart - its id and slug, and its currency, a
// channel having one - so the engine loads the channel's rules and core.channel_in can match
func simulationInputToEnv(in model.PromotionSimulationInput, ch *channel.Channel) (promotion.Environment, error) {
	lines := make([]promotion.CartLineView, len(in.Lines))
	for i, l := range in.Lines {
		var categoryIDs []uuid.UUID
		for _, raw := range l.CategoryIds {
			id, err := uuid.Parse(raw)
			if err != nil {
				return nil, apperr.New("INVALID_ID", apperr.ClassValidation, fmt.Sprintf("lines[%d].categoryIds: %s", i, apperr.Quote(err)))
			}
			categoryIDs = append(categoryIDs, id)
		}
		lines[i] = promotion.CartLineView{
			LineID:         uuid.New(),
			ProductSKU:     l.ProductSku,
			Quantity:       l.Quantity,
			UnitPriceCents: int64(l.UnitPriceCents),
			ProductKind:    ptr.Deref(l.ProductKind),
			CategoryIDs:    categoryIDs,
		}
	}
	env := promotion.EnvironmentInput{
		SubtotalCents:        int64(in.SubtotalCents),
		Currency:             ptr.Deref(in.Currency),
		CountryCode:          ptr.Deref(in.CountryCode),
		CustomerGroupSlug:    ptr.Deref(in.CustomerGroupSlug),
		CustomerSegmentSlugs: in.CustomerSegmentSlugs,
		Lines:                lines,
		AppliedCodes:         in.AppliedCodes,
	}
	if ch != nil {
		env.ChannelID, env.ChannelSlug, env.Currency = &ch.ID, ch.Slug, ch.CurrencyCode
	}
	return promotion.BuildEnvironment(env), nil
}

// The promo-code, rule-content and import mutations all reach a rule by id - they need the same channel gate as the rule CRUD, and a nil channel means a global rule needing an unscoped grant
func (r *mutationResolver) requirePromotionRuleManage(ctx context.Context, ruleID uuid.UUID) error {
	rule, err := r.PromotionSvc.Repo().GetRule(ctx, ruleID)
	if err != nil {
		return err
	}
	return auth.RequireGlobalOrChannelPermission(ctx, r.AdminSvc, "promotions.manage", rule.ChannelID)
}

// A translation is one locale's wording, so a grant held to a locale writes and deletes that locale only. A global rule is on every
// channel, and takes the unscoped grant like the rest of its edits
func (r *mutationResolver) requirePromotionRuleContentManage(ctx context.Context, ruleID uuid.UUID, locale string) error {
	rule, err := r.PromotionSvc.Repo().GetRule(ctx, ruleID)
	if err != nil {
		return err
	}
	if rule.ChannelID == nil {
		return auth.RequireGlobalPermission(ctx, r.AdminSvc, "promotions.manage")
	}
	locale = promotion.NormalizeLocale(locale) // the spelling the row is stored under, which is the one a grant names
	return auth.RequireChannelPermission(ctx, r.AdminSvc, "promotions.manage", *rule.ChannelID, &locale)
}

// Never null - a figure nobody redeemed toward is an empty list, not a zero in some currency
func currencyAmountsToModel(in []promotion.CurrencyAmount) []*model.PromotionCurrencyAmount {
	out := make([]*model.PromotionCurrencyAmount, len(in))
	for i, a := range in {
		out[i] = &model.PromotionCurrencyAmount{Currency: a.Currency, Cents: int(a.Cents)}
	}
	return out
}

// What a promotions view reads: the rules list and the three analytics take the same one, so the page's parts agree
type promotionViewScope struct {
	rules     promotion.RuleFilter
	analytics promotion.AnalyticsScope
}

// The channel in view is the argument, else the header's; one the caller may not view promotions on is refused rather than
// emptied. With none, it is every channel they may. Global rules are in every scope - they run on each of those channels, so
// whoever may view some channel's promotions may read them - and the analytics count the scope's orders only.
// The caller has already been held to promotions.view at some scope
func (r *Resolver) promotionViewScope(ctx context.Context, channelArg *string) (promotionViewScope, error) {
	permitted, err := auth.LoadPermittedChannels(ctx, r.AdminSvc, "promotions.view")
	if err != nil {
		return promotionViewScope{}, err
	}
	channelID, err := r.scopedChannelID(ctx, channelArg)
	if err != nil {
		return promotionViewScope{}, err
	}
	if channelID == nil {
		return promotionViewScope{
			rules:     promotion.RuleFilter{AllChannels: permitted.Bypass(), ChannelIDs: permitted.IDs(), IncludeGlobal: true},
			analytics: promotion.AnalyticsScope{All: permitted.Bypass(), ChannelIDs: permitted.IDs()},
		}, nil
	}
	if !permitted.Allows(*channelID) {
		return promotionViewScope{}, &auth.ScopedDenial{Slug: "promotions.view", ChannelID: channelID}
	}
	only := []uuid.UUID{*channelID}
	return promotionViewScope{
		rules:     promotion.RuleFilter{ChannelIDs: only, IncludeGlobal: true},
		analytics: promotion.AnalyticsScope{ChannelIDs: only},
	}, nil
}
