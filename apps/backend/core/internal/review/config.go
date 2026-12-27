package review

import "github.com/skeletg/skelet/apps/backend/core/lib/config"

// Policy knobs in the config registry, so admins flip them on /settings without a redeploy - read at request time on the eligibility, submit and vote paths
// They are set per channel, a channel without its own value taking the store-wide one, since who may review is a decision a merchant makes per storefront
// require_authentication defaults true; false lets a guest review under a name they give, never as a verified buyer. require_verified_purchase defaults true and asks for an order of the product that was confirmed and not cancelled since. votes/require_authentication defaults true, and false accepts anonymous votes debounced by a cookie token, one per browser per review
const (
	pathRequireAuthentication       = "reviews/policy/require_authentication"
	pathRequireVerifiedPurchase     = "reviews/policy/require_verified_purchase"
	pathRequireAuthenticationToVote = "reviews/votes/require_authentication"
)

func init() {
	config.RegisterSection(config.Section{Slug: "reviews", Label: "Reviews", SortOrder: 5, Scoping: config.ScopingChannel})
	config.RegisterGroup(config.Group{
		Section:   "reviews",
		Slug:      "policy",
		Label:     "Submission Policy",
		SortOrder: 1,
	})
	config.RegisterGroup(config.Group{
		Section:   "reviews",
		Slug:      "votes",
		Label:     "Vote Policy",
		SortOrder: 2,
	})
	config.Register(config.Definition{
		Path:        pathRequireAuthentication,
		Type:        config.TypeBool,
		Default:     "true",
		Label:       "Require sign-in",
		Description: "Only signed-in customers can write a review. Off, a guest can write one under a name they give.",
	})
	config.Register(config.Definition{
		Path:        pathRequireVerifiedPurchase,
		Type:        config.TypeBool,
		Default:     "true",
		Label:       "Require verified purchase",
		Description: "A customer can review a product only after an order of it was confirmed.",
	})
	config.Register(config.Definition{
		Path:        pathRequireAuthenticationToVote,
		Type:        config.TypeBool,
		Default:     "true",
		Label:       "Require sign-in to vote on reviews",
		Description: "Only signed-in customers can mark a review helpful or not. Off, anyone can, once per browser.",
	})
}
