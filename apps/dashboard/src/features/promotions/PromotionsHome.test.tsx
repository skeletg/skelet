import { fireEvent, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { MockLink } from '@apollo/client/testing'
import { SLOW, globalScope, meMock, renderPage } from '@/test/page-harness'
import type { ConfigScopeContextValue } from '@/lib/config-scope'
import { dayEndISO, dayStartISO } from '@/lib/format'
import { PromotionsHome } from './PromotionsHome'
import { PromotionsHubDocument } from './Promotions.gql'

const EU = { id: 'ch-eu', name: 'EU store', defaultLocale: 'en', locales: [{ code: 'en' }], isActive: true, currencyCode: 'EUR' }
const US = { id: 'ch-us', name: 'US store', defaultLocale: 'en', locales: [{ code: 'en' }], isActive: true, currencyCode: 'USD' }
const everyChannel: ConfigScopeContextValue = { ...globalScope, channels: [US, EU] }
const onEU: ConfigScopeContextValue = {
  ...everyChannel,
  scope: { mode: 'CHANNEL', channelId: 'ch-eu', locale: '' },
  selectedChannel: EU,
  isGlobal: false,
  isChannel: true,
  effectiveChannelId: 'ch-eu',
}

type Amount = { currency: string; cents: number }
const amounts = (list: Amount[]) => list.map((a) => ({ __typename: 'PromotionCurrencyAmount', ...a }))
const rule = (id: string, name: string, channelId: string | null, more: { needsChannel?: boolean; canManage?: boolean } = {}) => ({
  __typename: 'PromotionRule', id, slug: id, name, channelId, needsChannel: false, canManage: true, priority: 10, requiresCode: false, isActive: true, usedCount: 0,
  maxUses: null, stopAfterApply: 'NONE', validFrom: null, validTo: null, actions: [], ...more,
})
const stat = (ruleId: string, discount: Amount[], revenue: Amount[]) => ({
  __typename: 'PromotionRuleAnalytics', ruleId, redemptionCount: discount.length, uniqueCustomers: 0, discountByCurrency: amounts(discount), orderRevenueByCurrency: amounts(revenue),
})

const emptyHub = {
  promotionRules: { __typename: 'PromotionRulePage', items: [] as ReturnType<typeof rule>[], totalCount: 0 },
  promotionAnalyticsTotals: { __typename: 'PromotionAnalyticsTotals', redemptionCount: 0, uniqueCustomers: 0, discountByCurrency: amounts([]) },
  promotionAnalytics: [] as ReturnType<typeof stat>[],
  promotionAnalyticsDaily: [],
}
const hubWith = (rules: ReturnType<typeof rule>[], stats: ReturnType<typeof stat>[], total: Amount[]) => ({
  ...emptyHub,
  promotionRules: { __typename: 'PromotionRulePage', items: rules, totalCount: rules.length },
  promotionAnalytics: stats,
  promotionAnalyticsTotals: { ...emptyHub.promotionAnalyticsTotals, redemptionCount: stats.length, discountByCurrency: amounts(total) },
})

function hubMock(data: typeof emptyHub, asked = vi.fn()): MockLink.MockedResponse {
  return {
    request: {
      query: PromotionsHubDocument,
      variables: (vars: Record<string, unknown>) => {
        asked(vars)
        return true
      },
    },
    result: { data },
    maxUsageCount: 10,
  }
}

const open = (scope: ConfigScopeContextValue, mocks: MockLink.MockedResponse[]) =>
  renderPage({ path: '/promotions', routes: { '/promotions': <PromotionsHome /> }, adminId: 'admin-1', scope, mocks })

// What this pins: picking the same From and To day asks for that whole local day - new Date('YYYY-MM-DD') was UTC
// midnight, so the range was empty and the end day's redemptions never showed
describe('PromotionsHome date range', () => {
  it('sends the picked days as whole local days', async () => {
    const asked = vi.fn()
    open(globalScope, [meMock(), hubMock(emptyHub, asked)])
    fireEvent.change(await screen.findByLabelText('From', {}, SLOW), { target: { value: '2026-03-04' } })
    fireEvent.change(screen.getByLabelText('To'), { target: { value: '2026-03-04' } })
    await vi.waitFor(
      () => expect(asked).toHaveBeenLastCalledWith({ start: dayStartISO('2026-03-04'), end: dayEndISO('2026-03-04'), channelId: null }),
      SLOW,
    )
  })
})

// A rule's channel was nowhere on the list, so a sale for one market read the same as one for all of them
describe('PromotionsHome channel column', () => {
  it('names each rule’s channel, and says so when it runs on all of them', async () => {
    open(everyChannel, [
      meMock(),
      hubMock(hubWith([rule('r1', 'Euro sale', 'ch-eu'), rule('r2', 'Everywhere', null), rule('r3', 'Ten off anywhere', null, { needsChannel: true })], [], [])),
    ])
    const euro = (await screen.findByText('Euro sale', {}, SLOW)).closest('tr')!
    expect(within(euro).getByText('EU store')).toBeDefined()
    const everywhere = screen.getByText('Everywhere').closest('tr')!
    expect(within(everywhere).getByText('All channels')).toBeDefined()
    // Only the rule on every channel that holds a money amount is flagged
    expect(within(everywhere).queryByText('Needs a channel')).toBeNull()
    expect(within(screen.getByText('Ten off anywhere').closest('tr')!).getByText('Needs a channel')).toBeDefined()
  })
})

// The hub ignored the channel picker and printed sums of dollars and euros as bare numbers. It asks for the channel in
// view, and money comes back - and is shown - per currency
describe('PromotionsHome money and scope', () => {
  it('asks for the header’s channel and shows its figures in its currency', async () => {
    const asked = vi.fn()
    open(onEU, [
      meMock(),
      hubMock(hubWith([rule('r1', 'Euro sale', 'ch-eu')], [stat('r1', [{ currency: 'EUR', cents: 4003 }], [{ currency: 'EUR', cents: 250000 }])], [{ currency: 'EUR', cents: 4003 }]), asked),
    ])
    const row = (await screen.findByText('Euro sale', {}, SLOW)).closest('tr')!
    expect(asked).toHaveBeenLastCalledWith({ start: null, end: null, channelId: 'ch-eu' })
    expect(within(row).getByText(/€\s?40[.,]03/)).toBeDefined()
    expect(within(row).getByText(/€\s?2[,.]?500[.,]00/)).toBeDefined()
    // The tile, beside the row's own figure
    expect(screen.getAllByText(/€\s?40[.,]03/).length).toBe(2)
    expect(screen.queryByText(/more than one currency/)).toBeNull()
    // One currency has an order: the list is sorted by discount, and says so
    expect(screen.getByRole('button', { name: 'Discount' }).querySelector('.lucide-arrow-down')).not.toBeNull()
  })

  it('shows one figure per currency with every channel in view, and asks for a channel instead of charting a mixed sum', async () => {
    const asked = vi.fn()
    const both = [
      { currency: 'EUR', cents: 300 },
      { currency: 'USD', cents: 2000 },
    ]
    open(everyChannel, [
      meMock(),
      hubMock(hubWith([rule('r1', 'Euro sale', 'ch-eu'), rule('r2', 'Everywhere', null)], [stat('r1', [{ currency: 'EUR', cents: 4000 }], []), stat('r2', both, both)], [{ currency: 'EUR', cents: 4300 }, { currency: 'USD', cents: 2000 }]), asked),
    ])
    const row = (await screen.findByText('Everywhere', {}, SLOW)).closest('tr')!
    expect(asked).toHaveBeenLastCalledWith({ start: null, end: null, channelId: null })
    expect(within(row).getAllByText(/€\s?3[.,]00 · \$20[.,]00/).length).toBe(2)
    expect(screen.getByText(/€\s?43[.,]00 · \$20[.,]00/)).toBeDefined()
    // 63.00 and 23.00 are what adding them would print
    expect(screen.queryByText(/63[.,]00|23[.,]00/)).toBeNull()
    expect(screen.getByText(/more than one currency/)).toBeDefined()
    // Amounts in different currencies have no order, so the money columns neither sort nor claim to
    expect(screen.getByRole('button', { name: 'Discount' }).querySelector('.lucide-arrow-down')).toBeNull()
    expect(screen.getAllByRole('row').slice(1).map((r) => (within(r).queryByText('Euro sale') ? 'r1' : 'r2'))).toEqual(['r1', 'r2'])
  })
})

// Reordering renumbers one sequence shared by every channel, so it takes the global grant - a channel admin's click was
// refused. And a rule the admin reads but may not change (a global one) is not theirs to select for deletion
describe('PromotionsHome row actions', () => {
  const rules = [rule('r1', 'Euro sale', 'ch-eu'), rule('r2', 'Everywhere', null, { canManage: false })]

  it('offers a channel admin no move controls, and selection only on the rules they manage', async () => {
    open({ ...onEU, channels: [EU], restrictedToChannels: true }, [meMock({ superuser: false, permissions: ['promotions.manage'], channelId: 'ch-eu' }), hubMock(hubWith(rules, [], []))])
    const mine = (await screen.findByText('Euro sale', {}, SLOW)).closest('tr')!
    expect(screen.queryByTitle('Higher priority (runs earlier)')).toBeNull()
    expect((within(mine).getByRole('checkbox', { name: 'Select row' }) as HTMLButtonElement).disabled).toBe(false)
    const global = screen.getByText('Everywhere').closest('tr')!
    expect((within(global).getByRole('checkbox', { name: 'Select row' }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('offers the move controls with the global grant', async () => {
    open(everyChannel, [meMock(), hubMock(hubWith(rules.map((r) => ({ ...r, canManage: true })), [], []))])
    await screen.findByText('Euro sale', {}, SLOW)
    expect(screen.getAllByTitle('Higher priority (runs earlier)').length).toBe(2)
  })
})
