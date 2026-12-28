import { useQuery } from '@apollo/client/react'
import { useConfigScope } from '@/lib/config-scope'
import { PromotionTotalsDocument } from '@/features/promotions/Promotions.gql'
import { formatAmounts } from '@/features/promotions/promoFormat'
import { SALES_DAYS, windowStart } from './sales'
import { Tile, WidgetSection } from './primitives'

export function PromotionsWidget() {
  // The channel in view, like the page the widget links to
  const { effectiveChannelId, selectedChannel } = useConfigScope()
  const { data, loading, error } = useQuery(PromotionTotalsDocument, {
    variables: { start: windowStart(), end: null, channelId: effectiveChannelId ?? null },
    fetchPolicy: 'cache-and-network',
  })
  const totals = data?.promotionAnalyticsTotals

  return (
    <WidgetSection
      title="Promotions"
      description={`What your discounts did over the last ${SALES_DAYS} days`}
      to="/promotions"
      loading={loading && !totals}
      error={error ?? null}
    >
      <div className="grid gap-3 sm:grid-cols-3">
        <Tile label="Redemptions" value={(totals?.redemptionCount ?? 0).toLocaleString()} />
        {/* money comes back per currency and is never added: one figure for a channel, one each with several in view */}
        <Tile label="Discount given" value={formatAmounts(totals?.discountByCurrency ?? [], selectedChannel?.currencyCode)} />
        <Tile label="Customers reached" value={(totals?.uniqueCustomers ?? 0).toLocaleString()} />
      </div>
    </WidgetSection>
  )
}
