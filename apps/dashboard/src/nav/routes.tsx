import { Navigate } from 'react-router-dom'
import { lazyPage } from './lazy'
import {
  LayoutDashboardIcon,
  UsersIcon,
  UserCogIcon,
  ShoppingCartIcon,
  PackageIcon,
  PlugZapIcon,
  ScrollTextIcon,
  SettingsIcon,
  StoreIcon,
  SquareTerminalIcon,
  SatelliteDishIcon,
  WebhookIcon,
  CodeIcon,
  FileStackIcon,
  ClockIcon,
  MegaphoneIcon,
  ActivityIcon,
  WarehouseIcon,
  ArrowUpDownIcon,
  BotIcon,
} from 'lucide-react'
import {
  registerDetailRoute,
  registerNavNode,
} from '@/nav/registry'

// Core nav plugin: registers every built-in sidebar entry and detail
// route against the nav registry - Imported once by App.tsx - side
// effects run at module load - Add new core pages here; 3rd-party
// pages drop a file under `src/plugins/<name>/plugin.tsx` and call
// the same register* functions

registerNavNode({
  title: 'Dashboard',
  path: '/',
  icon: <LayoutDashboardIcon />,
  element: lazyPage(() => import('@/features/dashboard/Home'), 'Home'),
})

registerNavNode({
  id: 'orders',
  title: 'Orders',
  icon: <ShoppingCartIcon />,
  children: [
    // Pending / Fulfilled aren't separate pages - they're just values of the
    // orders list's Status column filter (in the table toolbar)
    { title: 'All orders', path: '/orders', element: lazyPage(() => import('@/features/orders/OrdersList'), 'OrdersList'), permission: 'orders.view' },
    { title: 'Carts', path: '/carts', element: lazyPage(() => import('@/features/carts/CartsList'), 'CartsList'), permission: 'orders.view' },
    { title: 'Offers', path: '/offers', element: lazyPage(() => import('@/features/carts/CartsList'), 'OffersList'), permission: 'orders.view' },
  ],
})

registerNavNode({
  id: 'customers',
  title: 'Customers',
  icon: <UsersIcon />,
  children: [
    { title: 'All customers', path: '/customers', element: lazyPage(() => import('@/features/customers/CustomersList'), 'CustomersList'), permission: 'customers.view' },
    { title: 'Groups', path: '/customers/groups', element: lazyPage(() => import('@/features/customers/CustomerGroupsList'), 'CustomerGroupsList'), permission: 'customers.view' },
    { title: 'Segments', path: '/segments', element: lazyPage(() => import('@/features/segments/SegmentsListPage'), 'SegmentsListPage'), permission: 'promotions.view', feature: 'signals' },
  ],
})

registerNavNode({
  id: 'catalog',
  title: 'Catalog',
  icon: <PackageIcon />,
  children: [
    {
      title: 'Products',
      path: '/products',
      element: lazyPage(() => import('@/features/catalog/ProductsList'), 'ProductsList'),
      permission: 'catalog.view',
    },
    {
      title: 'Categories',
      path: '/categories',
      element: lazyPage(() => import('@/features/catalog/CategoriesPage'), 'CategoriesPage'),
      permission: 'catalog.view',
    },
    {
      title: 'Collections',
      path: '/collections',
      element: lazyPage(() => import('@/features/catalog/CollectionsPage'), 'CollectionsPage'),
      permission: 'catalog.view',
    },
    {
      title: 'Product Types',
      path: '/catalog/product-types',
      element: lazyPage(() => import('@/features/catalog/ProductTypesList'), 'ProductTypesList'),
      permission: 'catalog.view',
    },
    {
      title: 'Attributes',
      path: '/catalog/attributes',
      element: lazyPage(() => import('@/features/catalog/AttributesList'), 'AttributesList'),
      permission: 'catalog.view',
    },
    {
      title: 'Search merchandising',
      path: '/search-merch',
      element: lazyPage(() => import('@/features/searchmerch/SearchMerchPage'), 'SearchMerchPage'),
      permission: 'searchmerch.manage',
    },
    {
      // per-attribute search tuning is merchandising work, and an admin with only catalog access reaches it here
      title: 'Search engine',
      path: '/search-engine',
      element: lazyPage(() => import('@/features/search/SearchSettings'), 'SearchSettings'),
      permission: 'catalog.view',
    },
  ],
})

// Inventory - Locations + the Low stock report grouped under one entry, since the
// sidebar renders group children as sub-items and Low stock stops being a standalone catalog page
registerNavNode({
  id: 'inventory',
  title: 'Inventory',
  icon: <WarehouseIcon />,
  children: [
    {
      title: 'Locations',
      path: '/inventory/locations',
      element: lazyPage(() => import('@/features/inventory/InventoryLocationsList'), 'InventoryLocationsList'),
      permission: 'inventory.view',
    },
    {
      title: 'Transfers',
      path: '/inventory/transfers',
      element: lazyPage(() => import('@/features/inventory/InventoryTransfersList'), 'InventoryTransfersList'),
      permission: 'inventory.view',
    },
    {
      title: 'Low stock',
      path: '/inventory/low-stock',
      element: lazyPage(() => import('@/features/inventory/LowStockList'), 'LowStockList'),
      permission: 'inventory.view',
    },
    {
      title: 'Adjustment reasons',
      path: '/inventory/adjustment-reasons',
      element: lazyPage(() => import('@/features/inventory/AdjustmentReasonsPage'), 'AdjustmentReasonsPage'),
      permission: 'inventory.view',
    },
  ],
})

// Marketing - the broader commerce-marketing tools (promotions, gift cards, subscriptions, reviews) - The
// Pulse/Lens/Synapse analytics suite moved out to its own "Signals" group above - Paths are unchanged
registerNavNode({
  id: 'marketing',
  title: 'Marketing',
  icon: <MegaphoneIcon />,
  subgroups: [
    {
      items: [
        {
          title: 'Promotions',
          path: '/promotions',
          element: lazyPage(() => import('@/features/promotions/PromotionsHome'), 'PromotionsHome'),
          permission: 'promotions.view',
        },
        {
          title: 'Gift cards',
          path: '/gift-cards',
          element: lazyPage(() => import('@/features/gift-cards/GiftCardsList'), 'GiftCardsList'),
          permission: 'giftcards.view',
        },
        {
          title: 'Subscriptions',
          path: '/subscriptions',
          element: lazyPage(() => import('@/features/subscriptions/SubscriptionsList'), 'SubscriptionsList'),
          permission: 'subscriptions.view',
        },
        {
          title: 'Reviews',
          path: '/reviews',
          element: lazyPage(() => import('@/features/reviews/ReviewsHome'), 'ReviewsHome'),
          permission: 'reviews.view',
        },
        {
          title: 'Product Q&A',
          path: '/qna',
          element: lazyPage(() => import('@/features/qna/QuestionsList'), 'QuestionsList'),
          permission: 'qna.view',
        },
        {
          title: 'Tracking',
          path: '/tracking',
          element: lazyPage(() => import('@/features/tracking/TrackingPage'), 'TrackingPage'),
          permission: 'tracking.view',
        },
      ],
    },
  ],
})

registerNavNode({
  id: 'content-seo',
  title: 'Content & SEO',
  icon: <FileStackIcon />,
  subgroups: [
    {
      items: [
        // CMS hub: pages, page models, menus and the blog all live behind /cms (CmsHome); their list pages are
        // route-only (detailLeaves), reached from the hub cards - mirroring how the Signals products work
        {
          title: 'CMS',
          path: '/cms',
          element: lazyPage(() => import('@/features/cms/CmsHome'), 'CmsHome'),
          permission: 'cms.view',
        },
        {
          title: 'Media Library',
          path: '/media',
          element: lazyPage(() => import('@/features/media/MediaLibrary'), 'MediaLibrary'),
          permission: 'media.view',
        },
        {
          title: 'URL Rewrites',
          path: '/seo/url-rewrites',
          element: lazyPage(() => import('@/features/catalog/UrlRewritesListPage'), 'UrlRewritesListPage'),
          permission: 'urlrewrite.view',
        },
        {
          title: 'Link map',
          path: '/seo/link-map',
          element: lazyPage(() => import('@/features/seo/SiteLinkMap'), 'SiteLinkMap'),
          permission: 'urlrewrite.view',
        },
        {
          title: 'Facet indexing',
          path: '/seo/facets',
          element: lazyPage(() => import('@/features/seo/FacetSeoPage'), 'FacetSeoPage'),
          permission: 'urlrewrite.view',
        },
      ],
    },
  ],
})

// Signals - skelet's customer engagement & intelligence suite: the three
// single-word products (Pulse / Lens / Synapse) that turn customer signals into
// action - emitting them (email), capturing them (web behaviour), and stitching
// them into a person (profiles) - Their inner pages stay route-only (detailLeaves)
registerNavNode({
  id: 'signals',
  title: 'Signals',
  icon: <ActivityIcon />,
  children: [
    {
      title: 'Pulse',
      subtitle: 'Email marketing & automated flows',
      path: '/pulse',
      feature: 'signals',
      element: lazyPage(() => import('@/features/pulse/PulseHome'), 'PulseHome'),
      permission: 'emails.view',
    },
    {
      title: 'Lens',
      subtitle: 'On-site behaviour & heatmaps',
      path: '/lens',
      feature: 'signals',
      element: lazyPage(() => import('@/features/lens/LensHome'), 'LensHome'),
      permission: 'lens.view',
    },
    {
      title: 'Synapse',
      subtitle: 'Customer profiles & journeys',
      path: '/synapse',
      feature: 'signals',
      element: lazyPage(() => import('@/features/synapse/SynapseHome'), 'SynapseHome'),
      permission: 'customers.view',
    },
    {
      title: 'Prism',
      subtitle: 'Frontend A/B experiments',
      path: '/prism',
      feature: 'signals',
      element: lazyPage(() => import('@/features/prism/PrismHome'), 'PrismHome'),
      permission: 'experiments.view',
    },
  ],
})

// Agentic commerce - how AI agents meet the store: the MCP endpoints (core, always there) and what shoppers asked the
// storefront assistant (kept in Signals, so that page follows the suite's switch)
registerNavNode({
  id: 'agentic-commerce',
  title: 'Agentic Commerce',
  icon: <BotIcon />,
  children: [
    {
      title: 'Overview',
      subtitle: 'How AI shopping is doing on this store',
      path: '/agentic',
      element: lazyPage(() => import('@/features/agentic/AgenticOverview'), 'AgenticOverview'),
      permission: 'reports.view',
    },
    {
      title: 'Assistant voice',
      subtitle: 'Its name, tone and instructions',
      path: '/agentic/voice',
      element: lazyPage(() => import('@/features/agentic/AssistantVoice'), 'AssistantVoice'),
      permission: 'config.view',
    },
    {
      title: 'Hybrid search',
      subtitle: 'Words and meaning, on the search page and in the assistant',
      path: '/agentic/hybrid-search',
      element: lazyPage(() => import('@/features/agentic/HybridSearch'), 'HybridSearch'),
      permission: 'catalog.view',
    },
    {
      title: 'MCP',
      subtitle: "Connect shoppers' and your team's agents",
      path: '/mcp',
      element: lazyPage(() => import('@/features/mcp/McpPage'), 'McpPage'),
      permission: 'config.view',
    },
    {
      title: 'Conversations',
      subtitle: 'Shopping assistant chats & reasoning',
      path: '/conversations',
      feature: 'signals',
      element: lazyPage(() => import('@/features/conversations/ConversationsList'), 'ConversationsList'),
      permission: 'assistant.view',
    },
    {
      title: 'AI insights',
      subtitle: 'Chatters against the rest, what it shows, shoppers’ agents',
      path: '/ai-insights',
      feature: 'signals',
      element: lazyPage(() => import('@/features/agentic/AIInsights'), 'AIInsights'),
      permission: 'assistant.view',
    },
  ],
})

registerNavNode({
  id: 'channels',
  title: 'Channels',
  icon: <StoreIcon />,
  children: [
    {
      title: 'Channels',
      path: '/channels',
      element: lazyPage(() => import('@/features/channels/ChannelsList'), 'ChannelsList'),
      permission: 'channels.view',
    },
    {
      title: 'Locales',
      path: '/locales',
      element: lazyPage(() => import('@/features/locales/LocalesList'), 'LocalesList'),
      permission: 'locales.view',
    },
    {
      title: 'Currencies',
      path: '/currencies',
      element: lazyPage(() => import('@/features/currencies/CurrenciesList'), 'CurrenciesList'),
      permission: 'currencies.view',
    },
    {
      title: 'Countries',
      path: '/countries',
      element: lazyPage(() => import('@/features/countries/CountriesList'), 'CountriesList'),
      permission: 'countries.view',
    },
  ],
})

registerNavNode({
  id: 'admins',
  title: 'Admins',
  icon: <UserCogIcon />,
  children: [
    { title: 'All admins', path: '/admins', element: lazyPage(() => import('@/features/admins/AdminsList'), 'AdminsList'), permission: 'admins.view' },
    { title: 'Roles', path: '/admins/roles', element: lazyPage(() => import('@/features/admins/roles/RolesList'), 'RolesList'), permission: 'admins.view' },
    { title: 'Permissions', path: '/admins/permissions', element: lazyPage(() => import('@/features/admins/permissions/PermissionCatalog'), 'PermissionCatalog'), permission: 'admins.view' },
  ],
})

registerNavNode({
  id: 'developer',
  title: 'Developer',
  icon: <CodeIcon />,
  children: [
    {
      title: 'Integrations',
      path: '/integrations',
      icon: <PlugZapIcon />,
      element: lazyPage(() => import('@/features/integrations/IntegrationsList'), 'IntegrationsList'),
      permission: 'admins.manage',
    },
    {
      title: 'Audit log',
      path: '/audit-log',
      icon: <ScrollTextIcon />,
      element: lazyPage(() => import('@/features/audit/AuditLogPage'), 'AuditLogPage'),
      permission: 'audit.view',
    },
    {
      title: 'Webhooks',
      path: '/webhooks',
      icon: <WebhookIcon />,
      element: lazyPage(() => import('@/features/webhooks/WebhooksList'), 'WebhooksList'),
      permission: 'webhooks.view',
    },
    {
      title: 'Remote providers',
      path: '/remote-providers',
      icon: <SatelliteDishIcon />,
      element: lazyPage(
        () => import('@/features/remote-providers/RemoteProvidersList'),
        'RemoteProvidersList',
      ),
      permission: 'remote_providers.view',
    },
    {
      title: 'Scheduled jobs',
      path: '/scheduled-jobs',
      icon: <ClockIcon />,
      element: lazyPage(() => import('@/features/scheduler/ScheduledJobsList'), 'ScheduledJobsList'),
      permission: 'scheduler.view',
    },
    {
      // Reports on processes, datastores and delivery, so it sits with the other infrastructure pages - and it is NOT
      // feature-gated: the subsystems it covers are the ones every install runs, whether or not Signals is enabled
      title: 'System health',
      path: '/system-health',
      icon: <ActivityIcon />,
      element: lazyPage(
        () => import('@/features/system-health/SystemHealthPage'),
        'SystemHealthPage',
      ),
      permission: 'settings.manage',
    },
    {
      title: 'Cache',
      path: '/cache',
      element: lazyPage(() => import('@/features/cache/CacheAdminPage'), 'CacheAdminPage'),
      permission: 'cache.view',
    },
    {
      title: 'Playground',
      path: '/playground',
      icon: <SquareTerminalIcon />,
      actionId: 'playground', // opens over the current page rather than routing away from it
      permission: 'developer.playground',
    },
  ],
})

// Bulk data transfer - its own top-level entry rather than a Settings child, because moving a catalog in or
// out is daily merchandiser work, not configuration. One page for every resource the backend registry declares
registerNavNode({
  title: 'Import & export',
  path: '/data',
  icon: <ArrowUpDownIcon />,
  element: lazyPage(() => import('@/features/data/DataHub'), 'DataHub'),
  permission: 'data.view',
})

// Top-level Settings, in three groups: the store itself (every setting, plus the cookie banner's own page), what checkout
// takes and charges, and how things ship. The search engine sits under Catalog and the cache under Developer
// The channel detail page deep-links to /settings with `?channelId=…` to pre-select the channel
registerNavNode({
  id: 'settings',
  title: 'Settings',
  icon: <SettingsIcon />,
  subgroups: [
    {
      label: 'Store',
      items: [
        {
          // the whole settings registry, whose own first section is General - naming this General too read as two of them
          title: 'All settings',
          path: '/settings',
          element: lazyPage(() => import('@/features/settings/SettingsPage'), 'SettingsPage'),
          permission: 'config.view',
        },
        {
          title: 'Privacy',
          path: '/privacy',
          element: lazyPage(() => import('@/features/settings/PrivacyPage'), 'PrivacyPage'),
          permission: 'config.view',
        },
      ],
    },
    {
      label: 'Checkout & payments',
      items: [
        {
          title: 'Checkout',
          path: '/checkout-settings',
          element: lazyPage(() => import('@/features/checkout/CheckoutPage'), 'CheckoutPage'),
          permission: 'checkout.view',
        },
        {
          title: 'Payment providers',
          path: '/payment-providers',
          element: lazyPage(() => import('@/features/payments/PaymentProvidersPage'), 'PaymentProvidersPage'),
          permission: 'payments.view',
        },
        {
          title: 'Tax rules',
          path: '/tax',
          element: lazyPage(() => import('@/features/tax/TaxRulesTable'), 'TaxRulesTable'),
          permission: 'settings.view',
        },
      ],
    },
    {
      label: 'Shipping',
      items: [
        {
          title: 'Shipping zones',
          path: '/shipping',
          element: lazyPage(() => import('@/features/shipping/ShippingZonesList'), 'ShippingZonesList'),
          permission: 'settings.view',
        },
        {
          title: 'Shipping boxes',
          path: '/shipping/boxes',
          element: lazyPage(() => import('@/features/shipping/ShippingBoxesPage'), 'ShippingBoxesPage'),
          permission: 'settings.manage',
        },
      ],
    },
  ],
})

// Router-only routes (no sidebar entry) - Dynamic detail pages live here
const detailLeaves = [
  { title: 'Admin detail', path: '/admins/:id', element: lazyPage(() => import('@/features/admins/AdminDetail'), 'AdminDetail') },
  { title: 'New role', path: '/admins/roles/new', element: lazyPage(() => import('@/features/admins/roles/RoleEditPage'), 'RoleEditPage') },
  { title: 'Edit role', path: '/admins/roles/:id/edit', element: lazyPage(() => import('@/features/admins/roles/RoleEditPage'), 'RoleEditPage') },
  { title: 'Role detail', path: '/admins/roles/:id', element: lazyPage(() => import('@/features/admins/roles/RoleDetail'), 'RoleDetailPage') },
  { title: 'Attribute detail', path: '/catalog/attributes/:id', element: lazyPage(() => import('@/features/catalog/AttributeDetail'), 'AttributeDetail') },
  // Reviews tabs all render the tabbed ReviewsHome shell (deep-linkable)
  { title: 'Review questions', path: '/reviews/questions', element: lazyPage(() => import('@/features/reviews/ReviewsHome'), 'ReviewsHome'), permission: 'reviews.view' },
  { title: 'Review question', path: '/reviews/questions/:id', element: lazyPage(() => import('@/features/reviews/ReviewQuestionDetail'), 'ReviewQuestionDetailPage'), permission: 'reviews.view' },
  { title: 'Review categories', path: '/reviews/categories', element: lazyPage(() => import('@/features/reviews/ReviewsHome'), 'ReviewsHome'), permission: 'reviews.view' },
  { title: 'Review moderation tags', path: '/reviews/tags', element: lazyPage(() => import('@/features/reviews/ReviewsHome'), 'ReviewsHome'), permission: 'reviews.view' },
  { title: 'Review insights', path: '/reviews/insights', element: lazyPage(() => import('@/features/reviews/ReviewsHome'), 'ReviewsHome'), permission: 'reviews.view' },
  { title: 'Company reviews', path: '/reviews/company', element: lazyPage(() => import('@/features/reviews/ReviewsHome'), 'ReviewsHome'), permission: 'reviews.view' },
  { title: 'Company review aspects', path: '/reviews/company/aspects', element: lazyPage(() => import('@/features/company-reviews/CompanyReviewAspects'), 'CompanyReviewAspects'), permission: 'reviews.view' },
  { title: 'Company review', path: '/reviews/company/:id', element: lazyPage(() => import('@/features/company-reviews/CompanyReviewDetail'), 'CompanyReviewDetail'), permission: 'reviews.view' },
  // Old split routes now fold into the merged hub
  { title: 'Pending reviews', path: '/reviews/pending', element: <Navigate to="/reviews" replace />, permission: 'reviews.view' },
  { title: 'All reviews', path: '/reviews/all', element: <Navigate to="/reviews" replace />, permission: 'reviews.view' },
  { title: 'Review detail', path: '/reviews/:id', element: lazyPage(() => import('@/features/reviews/ReviewDetail'), 'ReviewDetail') },
  { title: 'Product type detail', path: '/catalog/product-types/:id', element: lazyPage(() => import('@/features/catalog/ProductTypesList'), 'ProductTypesList') },
  // Templates are reached from a product's Configurator and a product type, not the menu
  { title: 'Configurator templates', path: '/catalog/configurator-templates', element: lazyPage(() => import('@/features/catalog/OptionTemplatesList'), 'OptionTemplatesList'), permission: 'catalog.view' },
  { title: 'Configurator template', path: '/catalog/configurator-templates/:id', element: lazyPage(() => import('@/features/catalog/OptionTemplatesList'), 'OptionTemplatesList'), permission: 'catalog.view' },
  { title: 'New customer', path: '/customers/new', element: lazyPage(() => import('@/features/customers/CustomerCreate'), 'CustomerCreate'), permission: 'customers.manage' },
  { title: 'Customer detail', path: '/customers/:id', element: lazyPage(() => import('@/features/customers/CustomerDetail'), 'CustomerDetail'), permission: 'customers.view' },
  { title: 'Customer group detail', path: '/customers/groups/:id', element: lazyPage(() => import('@/features/customers/CustomerGroupDetail'), 'CustomerGroupDetailPage'), permission: 'customers.view' },
  { title: 'Integration detail', path: '/integrations/:id', element: lazyPage(() => import('@/features/integrations/IntegrationDetail'), 'IntegrationDetail') },
  { title: 'New collection', path: '/collections/new', element: lazyPage(() => import('@/features/catalog/CollectionsPage'), 'CollectionsPage') },
  { title: 'Collection detail', path: '/collections/:id', element: lazyPage(() => import('@/features/catalog/CollectionsPage'), 'CollectionsPage') },
  { title: 'Category', path: '/categories/:id', element: lazyPage(() => import('@/features/catalog/CategoriesPage'), 'CategoriesPage') },
  { title: 'New order', path: '/orders/new', element: lazyPage(() => import('@/features/orders/DraftOrderCreate'), 'DraftOrderCreate'), permission: 'orders.update' },
  { title: 'Order detail', path: '/orders/:id', element: lazyPage(() => import('@/features/orders/OrderDetail'), 'OrderDetail') },
  { title: 'Cart detail', path: '/carts/:id', element: lazyPage(() => import('@/features/carts/CartDetail'), 'CartDetail'), permission: 'orders.view' },
  { title: 'Offer detail', path: '/offers/:id', element: lazyPage(() => import('@/features/carts/CartDetail'), 'CartDetail'), permission: 'orders.view' },
  { title: 'New product', path: '/products/new', element: lazyPage(() => import('@/features/catalog/ProductCreate'), 'ProductCreate') },
  { title: 'Product detail', path: '/products/:id', element: lazyPage(() => import('@/features/catalog/ProductDetail'), 'ProductDetail') },
  { title: 'Channel detail', path: '/channels/:id', element: lazyPage(() => import('@/features/channels/ChannelDetail'), 'ChannelDetail') },
  { title: 'New inventory location', path: '/inventory/locations/new', element: lazyPage(() => import('@/features/inventory/InventoryLocationsList'), 'InventoryLocationsList') },
  { title: 'Edit inventory location', path: '/inventory/locations/:id', element: lazyPage(() => import('@/features/inventory/InventoryLocationsList'), 'InventoryLocationsList') },
  { title: 'New transfer', path: '/inventory/transfers/new', element: lazyPage(() => import('@/features/inventory/InventoryTransferPage'), 'InventoryTransferCreatePage'), permission: 'inventory.manage' },
  { title: 'Transfer', path: '/inventory/transfers/:id', element: lazyPage(() => import('@/features/inventory/InventoryTransferPage'), 'InventoryTransferEditPage'), permission: 'inventory.view' },
  { title: 'New locale', path: '/locales/new', element: lazyPage(() => import('@/features/locales/LocaleForm'), 'LocaleCreatePage') },
  { title: 'Edit locale', path: '/locales/:code', element: lazyPage(() => import('@/features/locales/LocaleForm'), 'LocaleEditPage') },
  { title: 'New currency', path: '/currencies/new', element: lazyPage(() => import('@/features/currencies/CurrencyForm'), 'CurrencyCreatePage') },
  { title: 'Edit currency', path: '/currencies/:code', element: lazyPage(() => import('@/features/currencies/CurrencyForm'), 'CurrencyEditPage') },
  { title: 'New country', path: '/countries/new', element: lazyPage(() => import('@/features/countries/CountryForm'), 'CountryCreatePage') },
  { title: 'Edit country', path: '/countries/:code', element: lazyPage(() => import('@/features/countries/CountryForm'), 'CountryEditPage') },
  { title: 'New webhook', path: '/webhooks/new', element: lazyPage(() => import('@/features/webhooks/WebhookCreate'), 'WebhookCreate'), permission: 'webhooks.manage' },
  { title: 'Set up tracking', path: '/tracking/new/:kind', element: lazyPage(() => import('@/features/tracking/TrackingSetupPage'), 'TrackingSetupPage'), permission: 'tracking.manage' },
  { title: 'Tracking destination', path: '/tracking/:id', element: lazyPage(() => import('@/features/tracking/TrackingDestinationPage'), 'TrackingDestinationPage'), permission: 'tracking.view' },
  { title: 'Webhook detail', path: '/webhooks/:id', element: lazyPage(() => import('@/features/webhooks/WebhookDetail'), 'WebhookDetail') },
  { title: 'New blog post', path: '/blog/posts/new', element: lazyPage(() => import('@/features/blog/BlogPostsList'), 'BlogPostsNew'), permission: 'blog.manage' },
  { title: 'Blog post detail', path: '/blog/posts/:id', element: lazyPage(() => import('@/features/blog/BlogPostDetail'), 'BlogPostDetail') },
  { title: 'New tax rule', path: '/tax/new', element: lazyPage(() => import('@/features/tax/TaxRuleForm'), 'TaxRuleCreatePage'), permission: 'settings.manage' },
  { title: 'Edit tax rule', path: '/tax/:id', element: lazyPage(() => import('@/features/tax/TaxRuleForm'), 'TaxRuleEditPage'), permission: 'settings.manage' },
  { title: 'New shipping zone', path: '/shipping/new', element: lazyPage(() => import('@/features/shipping/ShippingZonesList'), 'ShippingZonesList'), permission: 'settings.manage' },
  { title: 'Edit shipping zone', path: '/shipping/:id', element: lazyPage(() => import('@/features/shipping/ShippingZonesList'), 'ShippingZonesList'), permission: 'settings.manage' },
  { title: 'Segment detail', path: '/segments/:id', element: lazyPage(() => import('@/features/segments/SegmentDetailPage'), 'SegmentDetailPage'), permission: 'promotions.view', feature: 'signals' },
  {
    title: 'Promotion analytics redirect',
    path: '/promotions/analytics',
    element: <Navigate to="/promotions" replace />,
    permission: 'promotions.view',
  },
  { title: 'New promotion', path: '/promotions/new', element: lazyPage(() => import('@/features/promotions/PromotionPage'), 'PromotionPage'), permission: 'promotions.manage' },
  // The rule page opens for anyone who reads promotions and says, rule by rule, whether it can be changed - a rule on every
  // channel is read-only to a channel admin
  { title: 'Edit promotion', path: '/promotions/:id', element: lazyPage(() => import('@/features/promotions/PromotionPage'), 'PromotionPage'), permission: 'promotions.view' },
  { title: 'New page', path: '/cms/pages/new', element: lazyPage(() => import('@/features/cms/CmsPageCreate'), 'CmsPageCreate') },
  { title: 'CMS page detail', path: '/cms/pages/:id', element: lazyPage(() => import('@/features/cms/CmsPageDetail'), 'CmsPageDetail') },
  { title: 'Search preview redirect', path: '/agentic/search', element: <Navigate to="/agentic/hybrid-search?tab=assistant" replace />, permission: 'catalog.view' },
  {
    title: 'Reusable blocks redirect',
    path: '/settings/email/blocks',
    element: <Navigate to="/emails?tab=blocks" replace />,
  },
  // Transactional email is ordinary library emails delivered by Pulse flows, so these
  // standalone template paths redirect to the unified Emails hub
  { title: 'Email templates redirect', path: '/settings/email', element: <Navigate to="/emails" replace /> },
  { title: 'Email template redirect', path: '/settings/email/:key', element: <Navigate to="/emails" replace /> },
  // The settings sidebar selection rides the URL - one route with an optional group segment, not
  // two, since the shared route object re-renders the page between panes instead of remounting it
  // (the static /settings/email* redirects above still outrank it in React Router's ranking)
  {
    title: 'Settings section',
    path: '/settings/:sectionSlug/:groupSlug?',
    element: lazyPage(() => import('@/features/settings/SettingsPage'), 'SettingsPage'),
    permission: 'config.view',
  },
  // Pulse list pages - reached from the /pulse overview (and in-app links), not
  // the sidebar, so they live here as route-only entries rather than nav items
  { title: 'Email templates', path: '/emails', element: lazyPage(() => import('@/features/emails/EmailsHub'), 'EmailsHub'), permission: 'emails.view', feature: 'signals' },
  { title: 'Flows', path: '/flows', element: lazyPage(() => import('@/features/flows/FlowsList'), 'FlowsList'), permission: 'flows.view', feature: 'signals' },
  { title: 'Email blocks', path: '/emails/blocks', element: <Navigate to="/emails?tab=blocks" replace />, feature: 'signals' },
  { title: 'Campaigns', path: '/campaigns', element: lazyPage(() => import('@/features/campaigns/CampaignsList'), 'CampaignsList'), permission: 'campaigns.view', feature: 'signals' },
  { title: 'Signup forms', path: '/forms', element: lazyPage(() => import('@/features/forms/FormsList'), 'FormsList'), permission: 'forms.view' },
  { title: 'New signup form', path: '/forms/new', element: lazyPage(() => import('@/features/forms/FormBuilder'), 'FormBuilder'), permission: 'forms.manage' },
  { title: 'Edit form', path: '/forms/:id', element: lazyPage(() => import('@/features/forms/FormBuilder'), 'FormBuilder'), permission: 'forms.view' },
  { title: 'Suppression list', path: '/emails/suppressions', element: lazyPage(() => import('@/features/deliverability/SuppressionList'), 'SuppressionList'), permission: 'emails.view', feature: 'signals' },
  { title: 'Conversation', path: '/conversations/:id', element: lazyPage(() => import('@/features/conversations/ConversationDetail'), 'ConversationDetail'), permission: 'assistant.view', feature: 'signals' },
  // Lens heatmap viewer - reached from the /lens overview's top-pages list
  // (page + viewport carried in the query string, since page keys contain '/')
  { title: 'Heatmap', path: '/lens/heatmap', element: lazyPage(() => import('@/features/lens/LensPageDetail'), 'LensPageDetail'), permission: 'lens.view', feature: 'signals' },
  // Lens bot / crawler analytics - reached from the /lens overview header
  { title: 'Bot traffic', path: '/lens/bots', element: lazyPage(() => import('@/features/lens/LensBots'), 'LensBots'), permission: 'lens.view', feature: 'signals' },
  // Lens session replay (rrweb): the channel recordings browser + the player (reached from /lens, the recordings list,
  // and the Synapse profiles) - Static /lens/sessions outranks the /:id param in React Router ranking
  { title: 'Recordings', path: '/lens/sessions', element: lazyPage(() => import('@/features/lens/LensRecordings'), 'LensRecordings'), permission: 'lens.view', feature: 'signals' },
  { title: 'Session replay', path: '/lens/sessions/:id', element: lazyPage(() => import('@/features/lens/LensSession'), 'LensSession'), permission: 'lens.view', feature: 'signals' },
  // Lens UX signals - JS errors + Core Web Vitals + on-site search (reached from
  // the /lens "Explore" cards)
  { title: 'JS errors', path: '/lens/errors', element: lazyPage(() => import('@/features/lens/LensErrors'), 'LensErrors'), permission: 'lens.view', feature: 'signals' },
  { title: 'Performance', path: '/lens/performance', element: lazyPage(() => import('@/features/lens/LensPerformance'), 'LensPerformance'), permission: 'lens.view', feature: 'signals' },
  { title: 'Search analytics', path: '/lens/search', element: lazyPage(() => import('@/features/lens/LensSearch'), 'LensSearch'), permission: 'lens.view', feature: 'signals' },
  // Admin inbox - reached from the header bell's "View all"
  { title: 'Inbox', path: '/inbox', element: lazyPage(() => import('@/features/notifications/InboxPage'), 'InboxPage'), permission: 'notifications.view' },
  // CMS list pages - route-only; reached from the /cms hub cards
  { title: 'Pages', path: '/cms/pages', element: lazyPage(() => import('@/features/cms/CmsPagesPage'), 'CmsPagesPage'), permission: 'cms.view' },
  { title: 'Page types', path: '/cms/page-types', element: lazyPage(() => import('@/features/cms/CmsPageTypesPage'), 'CmsPageTypesPage'), permission: 'cms.view' },
  { title: 'New page type', path: '/cms/page-types/new', element: lazyPage(() => import('@/features/cms/CmsPageTypeCreate'), 'CmsPageTypeCreate'), permission: 'cms.view' },
  { title: 'Page type detail', path: '/cms/page-types/:id', element: lazyPage(() => import('@/features/cms/CmsPageTypeDetail'), 'CmsPageTypeDetail'), permission: 'cms.view' },
  { title: 'Block types', path: '/cms/block-types', element: lazyPage(() => import('@/features/cms/CmsBlockTypesPage'), 'CmsBlockTypesPage'), permission: 'cms.view' },
  { title: 'New block type', path: '/cms/block-types/new', element: lazyPage(() => import('@/features/cms/CmsBlockTypeDetail'), 'CmsBlockTypeCreate'), permission: 'cms.view' },
  { title: 'Block type detail', path: '/cms/block-types/:id', element: lazyPage(() => import('@/features/cms/CmsBlockTypeDetail'), 'CmsBlockTypeDetail'), permission: 'cms.view' },
  { title: 'Page attributes', path: '/cms/attributes', element: lazyPage(() => import('@/features/cms/CmsAttributesPage'), 'CmsAttributesPage'), permission: 'cms.view' },
  { title: 'New attribute', path: '/cms/attributes/new', element: lazyPage(() => import('@/features/cms/CmsAttributeCreate'), 'CmsAttributeCreate'), permission: 'cms.view' },
  { title: 'Page attribute detail', path: '/cms/attributes/:id', element: lazyPage(() => import('@/features/cms/CmsAttributeDetail'), 'CmsAttributeDetail'), permission: 'cms.view' },
  { title: 'Sections', path: '/cms/sections', element: lazyPage(() => import('@/features/cms/CmsSnippetsPage'), 'CmsSnippetsPage'), permission: 'cms.view' },
  { title: 'Tags', path: '/cms/tags', element: lazyPage(() => import('@/features/cms/CmsTagsPage'), 'CmsTagsPage'), permission: 'cms.view' },
  { title: 'Web forms', path: '/cms/forms', element: lazyPage(() => import('@/features/webforms/WebFormsList'), 'WebFormsList'), permission: 'webforms.view' },
  { title: 'New web form', path: '/cms/forms/new', element: lazyPage(() => import('@/features/webforms/WebFormDetail'), 'WebFormDetail'), permission: 'webforms.manage' },
  { title: 'Form detail', path: '/cms/forms/:id', element: lazyPage(() => import('@/features/webforms/WebFormDetail'), 'WebFormDetail'), permission: 'webforms.view' },
  { title: 'Form submissions', path: '/cms/forms/:id/submissions', element: lazyPage(() => import('@/features/webforms/WebFormSubmissions'), 'WebFormSubmissions'), permission: 'webforms.submissions_view' },
  { title: 'Menus', path: '/menus', element: lazyPage(() => import('@/features/menus/MenusList'), 'MenusList'), permission: 'cms.view' },
  { title: 'Posts', path: '/blog/posts', element: lazyPage(() => import('@/features/blog/BlogPostsList'), 'BlogPostsList'), permission: 'blog.view' },
  { title: 'Blog taxonomy', path: '/blog/taxonomy', element: lazyPage(() => import('@/features/blog/BlogTaxonomyPage'), 'BlogTaxonomyPage'), permission: 'blog.view' },
  { title: 'New category', path: '/blog/categories/new', element: lazyPage(() => import('@/features/blog/BlogCategoryEditor'), 'BlogCategoryEditor'), permission: 'blog.view' },
  { title: 'Category detail', path: '/blog/categories/:id', element: lazyPage(() => import('@/features/blog/BlogCategoryEditor'), 'BlogCategoryEditor'), permission: 'blog.view' },
  { title: 'New tag', path: '/blog/tags/new', element: lazyPage(() => import('@/features/blog/BlogTagEditor'), 'BlogTagEditor'), permission: 'blog.view' },
  { title: 'Tag detail', path: '/blog/tags/:id', element: lazyPage(() => import('@/features/blog/BlogTagEditor'), 'BlogTagEditor'), permission: 'blog.view' },
  { title: 'New author', path: '/blog/authors/new', element: lazyPage(() => import('@/features/blog/BlogAuthorEditor'), 'BlogAuthorEditor'), permission: 'blog.view' },
  { title: 'Author detail', path: '/blog/authors/:id', element: lazyPage(() => import('@/features/blog/BlogAuthorEditor'), 'BlogAuthorEditor'), permission: 'blog.view' },
  // Prism experiments list + editor - reached from the /prism overview hub
  // (route-only) - Static paths outrank the /:id param in React Router ranking
  { title: 'Experiments', path: '/prism/experiments', element: lazyPage(() => import('@/features/prism/PrismList'), 'PrismList'), permission: 'experiments.view', feature: 'signals' },
  { title: 'New experiment', path: '/prism/new', element: lazyPage(() => import('@/features/prism/PrismEditor'), 'PrismEditor'), permission: 'experiments.manage', feature: 'signals' },
  { title: 'Experiment', path: '/prism/:id', element: lazyPage(() => import('@/features/prism/PrismEditor'), 'PrismEditor'), permission: 'experiments.view', feature: 'signals' },
  // Synapse per-customer behavioural profile - reached from the /synapse overview's "most active customers" list (and
  // in-app links), not the sidebar Lives under Synapse, not the operational customer record
  { title: 'Customer profile', path: '/synapse/customers/:id', element: lazyPage(() => import('@/features/synapse/SynapseCustomer'), 'SynapseCustomer'), permission: 'customers.view', feature: 'signals' },
  { title: 'Visitor profile', path: '/synapse/visitors/:anonId', element: lazyPage(() => import('@/features/synapse/SynapseVisitor'), 'SynapseVisitor'), permission: 'customers.view', feature: 'signals' },
  { title: 'Boards', path: '/synapse/boards', element: lazyPage(() => import('@/features/boards/BoardsPage'), 'BoardsPage'), permission: 'boards.view', feature: 'signals' },
  { title: 'Board', path: '/synapse/boards/:id', element: lazyPage(() => import('@/features/boards/BoardPage'), 'BoardPage'), permission: 'boards.view', feature: 'signals' },
  { title: 'Funnel', path: '/synapse/funnels', element: lazyPage(() => import('@/features/synapse/SynapseFunnel'), 'SynapseFunnel'), permission: 'customers.view', feature: 'signals' },
  { title: 'Retention', path: '/synapse/retention', element: lazyPage(() => import('@/features/synapse/SynapseRetention'), 'SynapseRetention'), permission: 'customers.view', feature: 'signals' },
  { title: 'Behavioural segments', path: '/synapse/segments', element: lazyPage(() => import('@/features/synapse/SynapseSegments'), 'SynapseSegments'), permission: 'customers.view', feature: 'signals' },
  { title: 'Segment', path: '/synapse/segments/:id', element: lazyPage(() => import('@/features/synapse/SynapseSegment'), 'SynapseSegment'), permission: 'customers.view', feature: 'signals' },
  { title: 'Flow', path: '/synapse/flows', element: lazyPage(() => import('@/features/synapse/SynapseFlow'), 'SynapseFlow'), permission: 'customers.view', feature: 'signals' },
  { title: 'Return rate', path: '/synapse/stickiness', element: lazyPage(() => import('@/features/synapse/SynapseRetention'), 'SynapseStickiness'), permission: 'customers.view', feature: 'signals' },
  { title: 'Insights', path: '/synapse/insights', element: lazyPage(() => import('@/features/synapse/SynapseInsights'), 'SynapseInsights'), permission: 'customers.view', feature: 'signals' },
  { title: 'New block', path: '/emails/blocks/new', element: lazyPage(() => import('@/features/blocks/BlockLibraryDetail'), 'BlockLibraryDetail'), permission: 'emails.manage', feature: 'signals' },
  { title: 'Block detail', path: '/emails/blocks/:slug', element: lazyPage(() => import('@/features/blocks/BlockLibraryDetail'), 'BlockLibraryDetail'), permission: 'emails.view', feature: 'signals' },
  { title: 'New campaign', path: '/campaigns/new', element: lazyPage(() => import('@/features/campaigns/CampaignComposer'), 'CampaignComposer'), permission: 'campaigns.manage', feature: 'signals' },
  { title: 'Campaign detail', path: '/campaigns/:id', element: lazyPage(() => import('@/features/campaigns/CampaignComposer'), 'CampaignComposer'), permission: 'campaigns.view', feature: 'signals' },
  { title: 'New flow', path: '/flows/new', element: lazyPage(() => import('@/features/flows/FlowBuilder'), 'FlowBuilder'), permission: 'flows.manage', feature: 'signals' },
  { title: 'Flow detail', path: '/flows/:id', element: lazyPage(() => import('@/features/flows/FlowBuilder'), 'FlowBuilder'), permission: 'flows.view', feature: 'signals' },
  { title: 'New email', path: '/emails/new', element: lazyPage(() => import('@/features/emails/EmailLibraryDetail'), 'EmailLibraryDetail'), permission: 'emails.manage', feature: 'signals' },
  { title: 'Email detail', path: '/emails/:id', element: lazyPage(() => import('@/features/emails/EmailLibraryDetail'), 'EmailLibraryDetail'), permission: 'emails.view', feature: 'signals' },
  { title: 'New menu', path: '/menus/new', element: lazyPage(() => import('@/features/menus/MenuCreate'), 'MenuCreate') },
  { title: 'Menu detail', path: '/menus/:id', element: lazyPage(() => import('@/features/menus/MenuDetail'), 'MenuDetail') },
  {
    title: 'URL rewrites redirect',
    path: '/catalog/url-rewrites',
    element: <Navigate to="/seo/url-rewrites" replace />,
  },
  // Easter egg - deliberately route-only and permissionless; the 404 page knows the way in
  { title: 'Preferences', path: '/preferences', element: lazyPage(() => import('@/features/preferences/PreferencesPage'), 'PreferencesPage') },
  { title: 'Boneyard', path: '/bones', element: lazyPage(() => import('@/features/boneyard/BoneyardPage'), 'BoneyardPage') },
]
for (const leaf of detailLeaves) registerDetailRoute(leaf)
