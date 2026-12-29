package front

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/address"
	"github.com/skeletg/skelet/apps/backend/core/internal/blog"
	"github.com/skeletg/skelet/apps/backend/core/internal/blog/preview"
	"github.com/skeletg/skelet/apps/backend/core/internal/cart"
	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/checkouttext"
	"github.com/skeletg/skelet/apps/backend/core/internal/companyreview"
	"github.com/skeletg/skelet/apps/backend/core/internal/consent"
	"github.com/skeletg/skelet/apps/backend/core/internal/country"
	"github.com/skeletg/skelet/apps/backend/core/internal/currency"
	"github.com/skeletg/skelet/apps/backend/core/internal/customer"
	"github.com/skeletg/skelet/apps/backend/core/internal/delivery"
	"github.com/skeletg/skelet/apps/backend/core/internal/download"
	"github.com/skeletg/skelet/apps/backend/core/internal/dsar"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/internal/giftcard"
	"github.com/skeletg/skelet/apps/backend/core/internal/inventory"
	"github.com/skeletg/skelet/apps/backend/core/internal/locale"
	"github.com/skeletg/skelet/apps/backend/core/internal/loyalty"
	"github.com/skeletg/skelet/apps/backend/core/internal/medialibrary"
	"github.com/skeletg/skelet/apps/backend/core/internal/menu"
	"github.com/skeletg/skelet/apps/backend/core/internal/order"
	"github.com/skeletg/skelet/apps/backend/core/internal/payment"
	"github.com/skeletg/skelet/apps/backend/core/internal/paymentvault"
	"github.com/skeletg/skelet/apps/backend/core/internal/plugin"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/internal/qna"
	"github.com/skeletg/skelet/apps/backend/core/internal/recommend"
	"github.com/skeletg/skelet/apps/backend/core/internal/referral"
	"github.com/skeletg/skelet/apps/backend/core/internal/review"
	"github.com/skeletg/skelet/apps/backend/core/internal/search"
	"github.com/skeletg/skelet/apps/backend/core/internal/searchmerch"
	"github.com/skeletg/skelet/apps/backend/core/internal/shipping"
	"github.com/skeletg/skelet/apps/backend/core/internal/shoptools"
	"github.com/skeletg/skelet/apps/backend/core/internal/sso"
	"github.com/skeletg/skelet/apps/backend/core/internal/storecredit"
	"github.com/skeletg/skelet/apps/backend/core/internal/subscription"
	"github.com/skeletg/skelet/apps/backend/core/internal/urlrewrite"
	"github.com/skeletg/skelet/apps/backend/core/internal/webform"
	"github.com/skeletg/skelet/apps/backend/core/internal/wishlist"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/core/lib/ratelimit"
)

// Admin-only services (admin.Service, integration, webhook, inventory writes, …) are deliberately absent so a mis-typed front resolver can't reach an admin code path
type Resolver struct {
	// What the channel's plugins ask at checkout - nil asks nothing
	CheckoutFields       func(ctx context.Context, channelID uuid.UUID) []plugin.CheckoutField
	ShopAssistant        *shoptools.Service
	CustomerSvc          *customer.Service
	StoreCreditSvc       *storecredit.Service
	GiftcardSvc          *giftcard.Service
	MediaPublicBase      string // storage public-URL prefix - transformUrl derives object keys by trimming it off full URLs
	LoyaltySvc           *loyalty.Service
	ReferralSvc          *referral.Service
	PaymentVaultSvc      *paymentvault.Service
	AddressSvc           *address.Service
	SearchMerchSvc       *searchmerch.Service
	SignalsEnabled       bool // mirrors SIGNALS_ENABLED (features.signals)
	QnaSvc               *qna.Service
	CartSvc              *cart.Service
	OrderSvc             *order.Service
	ConfigSvc            *config.Service
	ConsentSvc           *consent.Service
	DSAR                 *dsar.Builder
	CatalogSvc           *catalog.Service
	RecommendSvc         *recommend.Service
	BlogSvc              *blog.Service
	CMSSvc               CMSReader
	ChannelSvc           *channel.Service
	InventorySvc         *inventory.Service
	LocaleSvc            *locale.Service
	CurrencySvc          *currency.Service
	CountrySvc           *country.Service
	SsoSvc               *sso.Service
	CustomerRefreshStore *auth.RefreshStore
	BlogPreviewStore     *preview.Store      // validates short-lived admin-minted preview tokens, used only by previewBlogPost(token)
	CMSPreviewStore      *preview.Store      // same, for previewCMSPage(token)
	URLRewriteSvc        *urlrewrite.Service // backs the catch-all route resolver - maps a storefront path to its entity (product / category / collection / blog post / CMS page) through url_rewrites
	WishlistSvc          *wishlist.Service
	MenuSvc              *menu.Service
	ProductSearch        search.Engine           // the Engine interface, not the OpenSearch indexer - main wires a tier that falls back to Postgres, so the resolver never branches on availability
	ProductBrowse        *search.Hybrid          // listings with search by meaning blended in - nil lists through ProductSearch alone
	BlogPostSearch       *search.BlogPostIndexer // the indexer doubles as the read handle; optional - nil means the search resolvers return empty results because the cluster is off or was unavailable at boot
	AttributeCache       *search.AttributeCache
	Metadata             *MetadataCache
	PromotionSvc         *promotion.Service
	SegmentSvc           CustomerSegments
	ShippingSvc          *shipping.Service
	PaymentSvc           *payment.Service
	ReviewSvc            *review.Service        // storefront-readable on the PDP AND writable via submit
	CompanyReviewSvc     *companyreview.Service // what buyers say about the company on a channel - its block, its form and the write
	MediaLibrarySvc      *medialibrary.Service  // backs review photo + video uploads through the same presign/confirm pair the admin uses for product media
	WebFormSvc           *webform.Service
	DeliverySvc          *delivery.Service     // delivery options, groups and requirements - nil leaves checkout on the implicit defaults
	CheckoutTextSvc      *checkouttext.Service // the merchant's delivery and payment wording in the request's locale - nil shows the untranslated names
	OriginPlanner        OriginPlanner         // where each line ships from, for the packages a delivery group splits into - nil puts every line in one package
	DownloadSvc          *download.Service
	SubscriptionSvc      *subscription.Service
	CustomerKeys         auth.CustomerSigner
	JWTTTL               time.Duration
	VoterTokenSecret     []byte              // signs anon review-vote cookie tokens - the storefront mints `<uuid>.<hmac>` server-side with the same secret and the backend verifies it, so nobody can forge a UUID and stuff the counts
	RateLimiter          ratelimit.Limiter   // per-IP cap on abuse-prone ops (login, password reset, signup, review submit/vote); optional - nil falls through, which is what tests and CLI paths get, while production wires ratelimit.NewRedis so every instance shares one set of counters
	AuthLimiter          ratelimit.Limiter   // lower per-window cap than RateLimiter, reserved for credential surfaces
	CheckoutLimiter      ratelimit.Limiter   // the checkout steps and Cart.checkout - looser than RateLimiter, since a shopper saves and re-reads several times a minute, and nil falls through like the others
	UploadLimiter        ratelimit.Limiter   // counts the three upload requests per address per hour against each channel's upload budget settings - built whether or not RATE_LIMIT_ENABLED is set, nil falls through
	LoginThrottle        *auth.LoginThrottle // locks an email after sustained failed logins, counting failures across rate windows; nil disables it

	Bus *events.Bus // storefront-surface domain events (just the throttle-tripped admin-inbox signal today); nil drops them, matching tests and CLI

	uploadBudgets sync.Map // each channel's three upload budgets at ~15s TTL, like catalogRate below

	catalogRate sync.Map // per-channel catalog-query throttle config at ~15s TTL so the hottest reads never pay a per-request config lookup - zero value ready, nothing to wire in main.go
}

// channel.LocaleClampMiddleware has already snapped the Locale header to the active channel's supported set, so the context value wins in practice and the provider below only fires for channel-less requests
func (r *Resolver) activeLocale(ctx context.Context) string {
	return locale.Active(ctx, defaultChannelLocale{r.ChannelSvc})
}

type defaultChannelLocale struct{ channels *channel.Service } // last resort when no Locale header and no channel resolved: the DEFAULT channel's default_locale, falling to "en" only when nothing is flagged default - GetDefault is Valkey-cached so it stays cheap

func (c defaultChannelLocale) DefaultLocale(ctx context.Context) (string, error) {
	if c.channels == nil {
		return channel.FallbackLocale, nil
	}
	return c.channels.InstallDefaultLocale(ctx), nil
}
