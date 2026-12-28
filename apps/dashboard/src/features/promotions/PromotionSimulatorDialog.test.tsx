import { fireEvent, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { SLOW, captureInput, globalScope, meMock, renderPage } from '@/test/page-harness'
import type { ConfigScopeContextValue } from '@/lib/config-scope'
import { PromotionSimulatorDialog } from './PromotionSimulatorDialog'
import { SimulatePromotionDocument } from './Promotions.gql'

// What these pin: the simulator ran with no channel, so a channel's own rules never showed in the trace, and it printed
// the result as a bare number. It runs on the header's channel, asks for one when the header is on none, and shows money
// in that channel's currency

const US = { id: 'ch-us', name: 'US store', defaultLocale: 'en', locales: [{ code: 'en' }], isActive: true, currencyCode: 'USD' }
const EU = { id: 'ch-eu', name: 'EU store', defaultLocale: 'en', locales: [{ code: 'en' }], isActive: true, currencyCode: 'EUR' }
const everyChannel: ConfigScopeContextValue = { ...globalScope, channels: [US, EU] }
const onEU: ConfigScopeContextValue = {
  ...everyChannel,
  scope: { mode: 'CHANNEL', channelId: 'ch-eu', locale: '' },
  selectedChannel: EU,
  isGlobal: false,
  isChannel: true,
  effectiveChannelId: 'ch-eu',
}

const simulated = {
  __typename: 'PromotionSimulationResult',
  appliedRuleIds: ['r1'],
  subtotalDiscountCents: 1500,
  freeShipping: false,
  trace: [{ __typename: 'PromotionSimulationTrace', ruleId: 'r1', ruleSlug: 'euro-sale', priority: 10, matched: true, skipReason: '', discountCents: 1500, stopAfterApply: 'NONE' }],
}

const open = (scope: ConfigScopeContextValue, asked: (input: Record<string, unknown>) => void, me = meMock()) => {
  renderPage({
    path: '/promotions',
    adminId: 'admin-1',
    scope,
    routes: { '/promotions': <PromotionSimulatorDialog trigger={<button type="button">Simulate</button>} /> },
    mocks: [me, { request: { query: SimulatePromotionDocument, variables: captureInput(asked) }, result: { data: { simulatePromotion: simulated } }, maxUsageCount: 3 }],
  })
  fireEvent.click(screen.getByRole('button', { name: 'Simulate' }))
}

describe('PromotionSimulatorDialog', () => {
  it('runs on the header’s channel and shows the result in its currency', async () => {
    const asked = vi.fn()
    open(onEU, asked)
    const dialog = await screen.findByRole('dialog', {}, SLOW)
    expect(within(dialog).getByText(/EU store/)).toBeDefined()
    expect(within(dialog).getByLabelText('Subtotal (EUR)')).toBeDefined()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Run simulation' }))
    await vi.waitFor(() => expect(asked).toHaveBeenCalledWith(expect.objectContaining({ channelId: 'ch-eu', subtotalCents: 10000 })), SLOW)
    expect((await within(dialog).findAllByText(/€\s?15[.,]00/, {}, SLOW)).length).toBe(2)
  })

  it('asks for a channel before running when the header is on none', async () => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, writable: true, value: vi.fn() })
    const asked = vi.fn()
    open(everyChannel, asked)
    const dialog = await screen.findByRole('dialog', {}, SLOW)
    const run = within(dialog).getByRole('button', { name: 'Run simulation' }) as HTMLButtonElement
    expect(run.disabled).toBe(true)
    expect(within(dialog).getByText(/Pick the channel to simulate/)).toBeDefined()

    fireEvent.click(within(dialog).getByRole('combobox', { name: 'Channel' }))
    fireEvent.click(await screen.findByRole('option', { name: /EU store/ }))
    expect(run.disabled).toBe(false)
    expect(within(dialog).getByLabelText('Subtotal (EUR)')).toBeDefined()
    fireEvent.click(run)
    await vi.waitFor(() => expect(asked).toHaveBeenCalledWith(expect.objectContaining({ channelId: 'ch-eu' })), SLOW)
    expect(asked).toHaveBeenCalledTimes(1)
  })

  it('offers a channel admin only the channels they read promotions on, and starts on the only one', async () => {
    const asked = vi.fn()
    open({ ...everyChannel, restrictedToChannels: true }, asked, meMock({ superuser: false, permissions: ['promotions.view'], channelId: 'ch-eu' }))
    const dialog = await screen.findByRole('dialog', {}, SLOW)
    await vi.waitFor(() => expect(within(dialog).getByRole('combobox', { name: 'Channel' }).textContent).toContain('EU store'), SLOW)
    fireEvent.click(within(dialog).getByRole('button', { name: 'Run simulation' }))
    await vi.waitFor(() => expect(asked).toHaveBeenCalledWith(expect.objectContaining({ channelId: 'ch-eu' })), SLOW)
  })
})
