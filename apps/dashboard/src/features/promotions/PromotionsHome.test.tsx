import { fireEvent, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { SLOW, globalScope, meMock, renderPage } from '@/test/page-harness'
import { dayEndISO, dayStartISO } from '@/lib/format'
import { PromotionsHome } from './PromotionsHome'
import { PromotionsHubDocument } from './Promotions.gql'

// What this pins: picking the same From and To day asks for that whole local day - new Date('YYYY-MM-DD') was UTC
// midnight, so the range was empty and the end day's redemptions never showed

const emptyHub = {
  promotionRules: { __typename: 'PromotionRulePage', items: [], totalCount: 0 },
  promotionAnalyticsTotals: { __typename: 'PromotionAnalyticsTotals', redemptionCount: 0, discountTotalCents: 0, uniqueCustomers: 0 },
  promotionAnalytics: [],
  promotionAnalyticsDaily: [],
}

describe('PromotionsHome date range', () => {
  it('sends the picked days as whole local days', async () => {
    const asked = vi.fn()
    renderPage({
      path: '/promotions',
      routes: { '/promotions': <PromotionsHome /> },
      adminId: 'admin-1',
      mocks: [
        meMock(),
        {
          request: {
            query: PromotionsHubDocument,
            variables: (vars: Record<string, unknown>) => {
              asked(vars)
              return true
            },
          },
          result: { data: emptyHub },
          maxUsageCount: 10,
        },
      ],
    })
    fireEvent.change(await screen.findByLabelText('From', {}, SLOW), { target: { value: '2026-03-04' } })
    fireEvent.change(screen.getByLabelText('To'), { target: { value: '2026-03-04' } })
    await vi.waitFor(
      () => expect(asked).toHaveBeenLastCalledWith({ start: dayStartISO('2026-03-04'), end: dayEndISO('2026-03-04') }),
      SLOW,
    )
  })
})

// A rule's channel was nowhere on the list, so a sale for one market read the same as one for all of them
describe('PromotionsHome channel column', () => {
  it('names each rule’s channel, and says so when it runs on all of them', async () => {
    const rule = (id: string, name: string, channelId: string | null, needsChannel = false) => ({
      __typename: 'PromotionRule', id, slug: id, name, channelId, needsChannel, priority: 10, requiresCode: false, isActive: true, usedCount: 0, maxUses: null,
      stopAfterApply: 'NONE', validFrom: null, validTo: null, actions: [],
    })
    renderPage({
      path: '/promotions',
      routes: { '/promotions': <PromotionsHome /> },
      adminId: 'admin-1',
      scope: {
        ...globalScope,
        channels: [{ id: 'ch-eu', name: 'EU store', defaultLocale: 'en', locales: [{ code: 'en' }], isActive: true, currencyCode: 'EUR' }],
      },
      mocks: [
        meMock(),
        {
          request: { query: PromotionsHubDocument, variables: () => true },
          result: {
            data: { ...emptyHub, promotionRules: { __typename: 'PromotionRulePage', items: [rule('r1', 'Euro sale', 'ch-eu'), rule('r2', 'Everywhere', null), rule('r3', 'Ten off anywhere', null, true)], totalCount: 3 } },
          },
          maxUsageCount: 10,
        },
      ],
    })
    const euro = (await screen.findByText('Euro sale', {}, SLOW)).closest('tr')!
    expect(within(euro).getByText('EU store')).toBeDefined()
    const everywhere = screen.getByText('Everywhere').closest('tr')!
    expect(within(everywhere).getByText('All channels')).toBeDefined()
    // Only the rule on every channel that holds a money amount is flagged
    expect(within(everywhere).queryByText('Needs a channel')).toBeNull()
    expect(within(screen.getByText('Ten off anywhere').closest('tr')!).getByText('Needs a channel')).toBeDefined()
  })
})
