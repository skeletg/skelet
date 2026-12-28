import { useMatch, useParams } from 'react-router-dom'
import { useQuery } from '@apollo/client/react'

import { DetailPageLayout, DetailPageSection } from '@/components/layout/detail-page'
import { PromotionRuleCreatePage, PromotionRuleEditPage } from './PromotionRuleForm'
import { PromotionDetailAnalyticsDocument } from './Promotions.gql'
import { formatAmounts } from './promoFormat'
import { useConfigScope } from '@/lib/config-scope'
import { RedemptionsTrend } from './analyticsShared'
import { Tile } from '@/components/layout/panels'

// PromotionPage is the standalone page for a single promotion at /promotions/:id (and /promotions/new) - Edit mode
// prepends a per-promotion performance strip above the rule editor; create mode shows the editor alone
export function PromotionPage() {
  const params = useParams<{ id?: string }>()
  const id = params.id ?? ''
  // /promotions/new is a literal route with no :id, so match the path rather than the param
  const isCreate = useMatch('/promotions/new') !== null || id === 'new'

  return (
    <DetailPageLayout>
      {isCreate ? (
        <PromotionRuleCreatePage />
      ) : (
        <PromotionRuleEditPage ruleId={id} analyticsSlot={(rule) => <PromotionPerformance ruleId={id} ruleChannelId={rule.channelId ?? null} />} />
      )}
    </DetailPageLayout>
  )
}

// Counted on the rule's own channel - or, for a rule on every channel, on the one in view, as the hub counts it
function PromotionPerformance({ ruleId, ruleChannelId }: { ruleId: string; ruleChannelId: string | null }) {
  const { channels, effectiveChannelId } = useConfigScope()
  const channelId = ruleChannelId ?? effectiveChannelId ?? null
  const currencyInView = channels.find((c) => c.id === channelId)?.currencyCode ?? ''
  const { data } = useQuery(PromotionDetailAnalyticsDocument, {
    variables: { ruleId, start: null, end: null, channelId },
    fetchPolicy: 'cache-and-network',
  })
  const stat = (data?.promotionAnalytics ?? []).find((a) => a.ruleId === ruleId)
  const daily = data?.promotionAnalyticsDaily ?? []

  return (
    <DetailPageSection
      title="Performance"
      description="All-time redemptions and discount impact for this promotion."
    >
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Tile label="Redemptions" value={(stat?.redemptionCount ?? 0).toLocaleString()} />
        <Tile label="Discount given" value={formatAmounts(stat?.discountByCurrency ?? [], currencyInView)} />
        <Tile label="Order revenue" value={formatAmounts(stat?.orderRevenueByCurrency ?? [], currencyInView)} />
        <Tile label="Unique customers" value={(stat?.uniqueCustomers ?? 0).toLocaleString()} />
      </div>
      <div className="rounded border">
        <div className="border-b px-3 py-2 text-xs font-medium uppercase tracking-wider text-muted-foreground">
          Redemptions over time
        </div>
        <div className="p-3">
          <RedemptionsTrend daily={daily} height={180} gradientId="promoDetailTrend" />
        </div>
      </div>
    </DetailPageSection>
  )
}
