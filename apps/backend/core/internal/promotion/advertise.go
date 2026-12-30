package promotion

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
)

// PublicPromotion is an automatic promotion as shoppers may see it: the label and terms the merchant published for them
type PublicPromotion struct {
	Label  string
	Terms  string
	EndsAt *time.Time
}

// Audience is who asks what's on offer - the store, and the signed-in customer's group, whose segments are looked up
type Audience struct {
	ChannelID         uuid.UUID
	ChannelSlug       string
	CustomerID        *uuid.UUID
	CustomerGroupSlug string
	Locale            string
}

// PublicPromotions lists the automatic promotions running on a store for this shopper that carry a public label, in the engine's
// priority order. A code-only promotion stays out - its code is the shopper's to bring, never the store's to hand out
func (s *Service) PublicPromotions(ctx context.Context, a Audience) ([]PublicPromotion, error) {
	rules, err := s.ActiveRulesForChannel(ctx, &a.ChannelID)
	if err != nil {
		return nil, err
	}
	in := CartEvalInput{ChannelID: &a.ChannelID, ChannelSlug: a.ChannelSlug, CustomerID: a.CustomerID, CustomerGroupSlug: a.CustomerGroupSlug}
	s.enrichCartEvalInput(ctx, &in)
	env := BuildEnvironment(EnvironmentInput{ChannelID: in.ChannelID, ChannelSlug: in.ChannelSlug, CustomerID: in.CustomerID,
		CustomerGroupSlug: in.CustomerGroupSlug, CustomerSegmentSlugs: in.CustomerSegmentSlugs})
	live, err := s.withConditions(ctx, runningAutomatic(rules, nowFunc()))
	if err != nil {
		return nil, err
	}
	// The store's own clock, as the engine reads it for a cart - a schedule that is on for the cart is on in the list
	clock := s.engine.onChannelClock(ctx, &a.ChannelID)
	live = slices.DeleteFunc(live, func(r Rule) bool { return !mightApply(clock, s.engine.registry, offerSettles, r, env) })
	ids := make([]uuid.UUID, len(live))
	for i, r := range live {
		ids[i] = r.ID
	}
	// The list still answers when the wording can't be read - each rule shows its own label
	content, err := s.LocalizedContents(ctx, ids, a.Locale)
	if err != nil {
		slog.WarnContext(ctx, "promotion: localized promotion labels", "locale", a.Locale, "err", err)
	}
	var out []PublicPromotion
	for _, r := range live {
		row := content[r.ID]
		if label := cmp.Or(row.Label, r.PublicLabel); strings.TrimSpace(label) != "" {
			out = append(out, PublicPromotion{Label: label, Terms: row.Terms, EndsAt: r.ValidTo})
		}
	}
	return out, nil
}

// runningAutomatic keeps the automatic rules inside their window - the cache can hold one a little past it, as the engine knows
func runningAutomatic(rules []Rule, now time.Time) []Rule {
	return slices.DeleteFunc(slices.Clone(rules), func(r Rule) bool {
		return r.RequiresCode || !r.IsActive || (r.ValidFrom != nil && now.Before(*r.ValidFrom)) || (r.ValidTo != nil && now.After(*r.ValidTo))
	})
}

// withConditions attaches each rule's conditions, which the rules cache leaves out
func (s *Service) withConditions(ctx context.Context, rules []Rule) ([]Rule, error) {
	if len(rules) == 0 {
		return rules, nil
	}
	ids := make([]uuid.UUID, len(rules))
	for i, r := range rules {
		ids[i] = r.ID
	}
	conds, err := s.repo.ListConditionsByRules(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("load conditions: %w", err)
	}
	byRule := make(map[uuid.UUID][]Condition, len(rules))
	for _, c := range conds {
		byRule[c.RuleID] = append(byRule[c.RuleID], c)
	}
	for i := range rules {
		rules[i].Conditions = byRule[rules[i].ID]
	}
	return rules, nil
}

// mightApply says whether the rule could apply here. What can be settled without a cart is checked - for a list of offers the
// store, the clock, the customer's group and segments; for a badge the store and the clock - and what only a cart settles, like a
// minimum spend, is left to the cart
func mightApply(ctx context.Context, reg *Registry, may settles, r Rule, env Environment) bool {
	return !slices.ContainsFunc(r.Conditions, func(c Condition) bool {
		return conditionVerdict(ctx, reg, env, may, r.ID, c.Type, c.Params) == ruledOut
	})
}

type verdict int

const (
	cartDecides verdict = iota
	applies
	ruledOut
)

// settles is what a reader of conditions decides without a cart, and what it makes of a type nobody registered
type settles struct {
	conditions map[string]bool
	unknown    verdict
}

// A shopper's list of offers settles what reads only the store, the clock or who the customer is. A type nobody registered rules
// the promotion out, as the engine never applies it
var offerSettles = settles{
	conditions: map[string]bool{"core.channel_in": true, "core.schedule": true, "core.customer_group_in": true, "core.customer_in_segment": true},
	unknown:    ruledOut,
}

// A badge is the same for every visitor, so it settles the store and the clock and leaves who is looking to the cart. A type
// nobody registered - a plugin that is off - stays out of a badge's way, as it always did
var badgeSettles = settles{
	conditions: map[string]bool{"core.channel_in": true, "core.schedule": true},
	unknown:    cartDecides,
}

type childCondition struct {
	Type   string          `json:"type"`
	Params json.RawMessage `json:"params"`
}

// conditionVerdict reads one condition without a cart: it applies, it rules the rule out, or only a cart can say. Composites are
// read through, so a store or a schedule nested in all_of, any_of or not counts as it does at the top
func conditionVerdict(ctx context.Context, reg *Registry, env Environment, may settles, rule uuid.UUID, slug string, params json.RawMessage) verdict {
	switch slug {
	case "core.all_of", "core.any_of":
		var p struct {
			Conditions []childCondition `json:"conditions"`
		}
		if !dbconn.DecodeJSON(ctx, "promotion_rules.conditions", rule.String()+" "+slug, params, &p) {
			return ruledOut
		}
		seen := map[verdict]bool{}
		for _, c := range p.Conditions {
			seen[conditionVerdict(ctx, reg, env, may, rule, c.Type, c.Params)] = true
		}
		switch {
		case slug == "core.all_of" && seen[ruledOut], slug == "core.any_of" && !seen[applies] && !seen[cartDecides]:
			return ruledOut
		case slug == "core.all_of" && !seen[cartDecides], slug == "core.any_of" && seen[applies]:
			return applies
		}
		return cartDecides
	case "core.not":
		var p struct {
			Condition childCondition `json:"condition"`
		}
		if !dbconn.DecodeJSON(ctx, "promotion_rules.conditions", rule.String()+" "+slug, params, &p) {
			return ruledOut
		}
		switch conditionVerdict(ctx, reg, env, may, rule, p.Condition.Type, p.Condition.Params) {
		case applies:
			return ruledOut
		case ruledOut:
			return applies
		}
		return cartDecides
	}
	impl, ok := reg.LookupCondition(slug)
	switch {
	case !ok:
		return may.unknown
	case !may.conditions[slug]:
		return cartDecides
	}
	if match, err := impl.Evaluate(ctx, env, params); err != nil || !match {
		return ruledOut
	}
	return applies
}
