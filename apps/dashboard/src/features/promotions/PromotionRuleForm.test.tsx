import { fireEvent, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SLOW, captureInput, globalScope, meMock, renderPage } from '@/test/page-harness'
import type { ConfigScopeContextValue } from '@/lib/config-scope'
import { PromotionRuleCreatePage, PromotionRuleEditPage } from './PromotionRuleForm'
import {
  CreatePromotionRuleDocument,
  PromotionActionTypesDocument,
  PromotionConditionTypesDocument,
  PromotionRuleCodesDocument,
  PromotionRuleDocument,
  UpdatePromotionRuleDocument,
  UpsertPromotionRuleContentDocument,
} from './Promotions.gql'

// What these pin: a condition row with no type is refused before the rule is created, and an edit now
// goes through the review dialog (it used to write straight away) with the dates round-tripping intact

// What every rule write answers with - the detail query adds contents, and the codes table asks for its own page
const ruleFields = {
  __typename: 'PromotionRule',
  id: 'r1',
  slug: 'ten-off',
  name: '10% off',
  description: '',
  publicLabel: '',
  channelId: null,
  needsChannel: false,
  canManage: true,
  requiresCode: true,
  priority: 10,
  stopAfterApply: 'NONE',
  exclusivityGroup: '',
  validFrom: '2026-03-01T09:30:00Z',
  validTo: null,
  maxUses: null,
  perCustomerLimit: null,
  usedCount: 0,
  isActive: true,
  labelMediaId: null,
  bannerMediaId: null,
  pillText: '',
  pillTextColor: '',
  pillBgColor: '',
  scheduleJson: null,
  conditions: [],
  actions: [{ __typename: 'PromotionAction', id: 'a1', type: 'percent_off', params: { percent: 10 }, paramsVersion: 1, sortOrder: 0 }],
  createdAt: '2026-02-01T00:00:00Z',
  updatedAt: '2026-02-01T00:00:00Z',
}

const rule = {
  ...ruleFields,
  contents: [],
}

afterEach(() => localStorage.clear())

const US = { id: 'ch-us', name: 'US store', defaultLocale: 'en', locales: [{ code: 'en' }], isActive: true, currencyCode: 'USD' }
const EU = { id: 'ch-eu', name: 'EU store', defaultLocale: 'en', locales: [{ code: 'en' }], isActive: true, currencyCode: 'EUR' }

// The header on a channel, both channels in the picker
const onChannel = (channel: typeof US): ConfigScopeContextValue => ({
  ...globalScope,
  scope: { mode: 'CHANNEL', channelId: channel.id, locale: '' },
  channels: [US, EU],
  selectedChannel: channel,
  isGlobal: false,
  isChannel: true,
  effectiveChannelId: channel.id,
})

describe('PromotionRuleForm', () => {
  it('refuses an untyped condition before creating the rule', async () => {
    const onCreate = vi.fn()
    renderPage({
      path: '/promotions/new',
      adminId: 'admin-1',
      routes: { '/promotions/new': <PromotionRuleCreatePage />, '/promotions/:id': <p>rule page</p> },
      mocks: [
        meMock(),
        {
          request: { query: CreatePromotionRuleDocument, variables: captureInput(onCreate) },
          result: { data: { createPromotionRule: { ...ruleFields, id: 'r9' } } },
        },
      ],
    })

    fireEvent.change(await screen.findByLabelText('Name', {}, SLOW), { target: { value: 'Summer sale' } })
    expect((screen.getByLabelText('Slug') as HTMLInputElement).value).toBe('summer-sale')
    fireEvent.click(screen.getAllByRole('button', { name: /Add condition/ })[0])
    fireEvent.click(await screen.findByRole('button', { name: 'Create' }))
    expect(await screen.findByText(/Row 1: Pick a type/)).toBeDefined()
    expect(onCreate).not.toHaveBeenCalled()
  })

  it('reviews an edit before writing it, keeping the start time', async () => {
    const onUpdate = vi.fn()
    renderPage({
      path: '/promotions/r1',
      adminId: 'admin-1',
      routes: { '/promotions/:id': <PromotionRuleEditPage ruleId="r1" /> },
      mocks: [
        meMock(),
        { request: { query: PromotionRuleDocument, variables: { id: 'r1' } }, result: { data: { promotionRule: rule } }, maxUsageCount: 3 },
        { request: { query: UpdatePromotionRuleDocument, variables: captureInput(onUpdate) }, result: { data: { updatePromotionRule: ruleFields } } },
        codesMock(),
      ],
    })

    fireEvent.change(await screen.findByLabelText('Exclusivity group', {}, SLOW), { target: { value: 'summer' } })
    fireEvent.click(await screen.findByRole('button', { name: 'Save changes' }))
    const dialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    await vi.waitFor(() => expect(onUpdate).toHaveBeenCalled(), SLOW)
    expect(onUpdate).toHaveBeenCalledWith(
      expect.objectContaining({ id: 'r1', exclusivityGroup: 'summer', validFrom: '2026-03-01T09:30:00.000Z', actions: [{ type: 'percent_off', params: { percent: 10 }, sortOrder: 0 }] }),
    )
  })

  // The form sent null for an emptied date, which the API reads as "leave it" - a rule could not lose its start date
  it('removes a start date that is emptied, and says so in the review', async () => {
    const onUpdate = vi.fn()
    renderPage({
      path: '/promotions/r1',
      adminId: 'admin-1',
      routes: { '/promotions/:id': <PromotionRuleEditPage ruleId="r1" /> },
      mocks: [
        meMock(),
        { request: { query: PromotionRuleDocument, variables: { id: 'r1' } }, result: { data: { promotionRule: rule } }, maxUsageCount: 3 },
        { request: { query: UpdatePromotionRuleDocument, variables: captureInput(onUpdate) }, result: { data: { updatePromotionRule: { ...ruleFields, validFrom: null } } } },
        codesMock(),
      ],
    })

    fireEvent.change(await screen.findByLabelText('Valid from', {}, SLOW), { target: { value: '' } })
    fireEvent.click(await screen.findByRole('button', { name: 'Save changes' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('Valid from')).toBeDefined()
    expect(within(dialog).getByText('no start')).toBeDefined()
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    await vi.waitFor(() => expect(onUpdate).toHaveBeenCalled(), SLOW)
    expect(onUpdate).toHaveBeenCalledWith(expect.objectContaining({ id: 'r1', validFrom: null, clearValidFrom: true }))
  })

  // The pill was one text for every locale. The header's locale has its own beside the label and the terms, and it is
  // saved without a label - each of the three falls down the locale ladder by itself
  it('saves a pill text for the header’s locale, with no label needed', async () => {
    const onUpdate = vi.fn()
    const onContent = vi.fn()
    const german = { __typename: 'PromotionRuleContent', locale: 'de', label: '', terms: '', pillText: 'ANGEBOT', updatedAt: '2026-03-01T00:00:00Z' }
    renderPage({
      path: '/promotions/r1',
      adminId: 'admin-1',
      scope: { ...onChannel(EU), scope: { mode: 'CHANNEL', channelId: 'ch-eu', locale: 'de' }, effectiveLocale: 'de' },
      routes: { '/promotions/:id': <PromotionRuleEditPage ruleId="r1" /> },
      mocks: [
        meMock(),
        { request: { query: PromotionRuleDocument, variables: { id: 'r1' } }, result: { data: { promotionRule: { ...rule, channelId: 'ch-eu', pillText: 'SALE', contents: [german] } } }, maxUsageCount: 3 },
        { request: { query: UpdatePromotionRuleDocument, variables: captureInput(onUpdate) }, result: { data: { updatePromotionRule: { ...ruleFields, channelId: 'ch-eu', pillText: 'SALE' } } } },
        { request: { query: UpsertPromotionRuleContentDocument, variables: captureInput(onContent) }, result: { data: { upsertPromotionRuleContent: { ...german, pillText: 'NEU' } } } },
        codesMock(),
      ],
    })

    const pill = (await screen.findByLabelText('Pill text (de)', {}, SLOW)) as HTMLInputElement
    expect(pill.value).toBe('ANGEBOT')
    // What a locale with no pill text of its own shows
    expect(pill.placeholder).toBe('SALE')
    fireEvent.change(pill, { target: { value: 'NEU' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('Storefront pill text')).toBeDefined()
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    await vi.waitFor(() => expect(onContent).toHaveBeenCalled(), SLOW)
    expect(onContent).toHaveBeenCalledWith({ ruleId: 'r1', locale: 'de', label: '', terms: null, pillText: 'NEU' })
    // The rule's own pill text is another field, and stays
    expect(onUpdate).toHaveBeenCalledWith(expect.objectContaining({ pillText: 'SALE' }))
  })

  // The form never sent a channel, so every rule made here ran on every channel. A new rule starts on the header's
  it('creates a new rule on the channel the header is on', async () => {
    const onCreate = vi.fn()
    renderPage({
      path: '/promotions/new',
      adminId: 'admin-1',
      scope: onChannel(EU),
      routes: { '/promotions/new': <PromotionRuleCreatePage />, '/promotions/:id': <p>rule page</p> },
      mocks: [
        meMock(),
        { request: { query: CreatePromotionRuleDocument, variables: captureInput(onCreate) }, result: { data: { createPromotionRule: { ...ruleFields, id: 'r9', channelId: 'ch-eu' } } } },
      ],
    })

    expect((await screen.findByRole('combobox', { name: 'Channel' }, SLOW)).textContent).toContain('EU store')
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Summer sale' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
    await screen.findByText('rule page', {}, SLOW)
    expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({ slug: 'summer-sale', channelId: 'ch-eu' }))
  })

  it('starts on every channel when the header is on none', async () => {
    const onCreate = vi.fn()
    renderPage({
      path: '/promotions/new',
      adminId: 'admin-1',
      scope: { ...globalScope, channels: [US, EU] },
      routes: { '/promotions/new': <PromotionRuleCreatePage />, '/promotions/:id': <p>rule page</p> },
      mocks: [
        meMock(),
        { request: { query: CreatePromotionRuleDocument, variables: captureInput(onCreate) }, result: { data: { createPromotionRule: { ...ruleFields, id: 'r9' } } } },
      ],
    })

    expect((await screen.findByRole('combobox', { name: 'Channel' }, SLOW)).textContent).toContain('All channels')
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Summer sale' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
    await screen.findByText('rule page', {}, SLOW)
    expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({ channelId: '' }))
  })

  // "All channels" is the global grant's to give - an admin who manages promotions on some channels picks among those
  it('offers a channel admin the channels they manage, and not every channel', async () => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, writable: true, value: vi.fn() })
    renderPage({
      path: '/promotions/new',
      adminId: 'admin-1',
      scope: { ...onChannel(EU), restrictedToChannels: true },
      routes: { '/promotions/new': <PromotionRuleCreatePage /> },
      mocks: [meMock({ superuser: false, permissions: ['promotions.manage'], channelId: 'ch-eu' })],
    })

    const field = await screen.findByRole('combobox', { name: 'Channel' }, SLOW)
    await vi.waitFor(() => expect(field.textContent).toContain('EU store'))
    fireEvent.click(field)
    expect(await screen.findByRole('option', { name: 'EU store' })).toBeDefined()
    expect(screen.queryByRole('option', { name: 'US store' })).toBeNull()
    expect(screen.queryByRole('option', { name: 'All channels' })).toBeNull()
  })

  it('moves a rule to another channel through Save, with the move listed', async () => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, writable: true, value: vi.fn() })
    const onUpdate = vi.fn()
    renderPage({
      path: '/promotions/r1',
      adminId: 'admin-1',
      scope: onChannel(US),
      routes: { '/promotions/:id': <PromotionRuleEditPage ruleId="r1" /> },
      mocks: [
        meMock(),
        { request: { query: PromotionRuleDocument, variables: { id: 'r1' } }, result: { data: { promotionRule: { ...rule, channelId: 'ch-us' } } }, maxUsageCount: 3 },
        { request: { query: UpdatePromotionRuleDocument, variables: captureInput(onUpdate) }, result: { data: { updatePromotionRule: { ...ruleFields, channelId: 'ch-eu' } } } },
        codesMock(),
      ],
    })

    const field = await screen.findByRole('combobox', { name: 'Channel' }, SLOW)
    expect(field.textContent).toContain('US store')
    // The page says where the rule runs before anyone scrolls to the field
    expect(screen.getByText('Runs on US store')).toBeDefined()
    fireEvent.click(field)
    fireEvent.click(await screen.findByRole('option', { name: 'EU store' }))
    expect(onUpdate).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('Channel')).toBeDefined()
    expect(within(dialog).getByText('US store')).toBeDefined()
    expect(within(dialog).getByText('EU store')).toBeDefined()
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    await vi.waitFor(() => expect(onUpdate).toHaveBeenCalled(), SLOW)
    expect(onUpdate).toHaveBeenCalledWith(expect.objectContaining({ id: 'r1', channelId: 'ch-eu' }))
  })

  // An amount was a bare integer: 1000 for ten of whatever the channel sells in. On a channel's rule it is typed in that
  // channel's currency and stored as the minor units it always was
  it('takes an amount in the channel’s currency and saves it as minor units', async () => {
    const onUpdate = vi.fn()
    renderPage({
      path: '/promotions/r1',
      adminId: 'admin-1',
      scope: onChannel(EU),
      routes: { '/promotions/:id': <PromotionRuleEditPage ruleId="r1" /> },
      mocks: [
        meMock(),
        ...typeMocks(),
        { request: { query: PromotionRuleDocument, variables: { id: 'r1' } }, result: { data: { promotionRule: { ...rule, channelId: 'ch-eu', actions: [tenOff] } } }, maxUsageCount: 3 },
        { request: { query: UpdatePromotionRuleDocument, variables: captureInput(onUpdate) }, result: { data: { updatePromotionRule: { ...ruleFields, channelId: 'ch-eu', actions: [tenOff] } } } },
        codesMock(),
      ],
    })

    const amount = (await screen.findByRole('spinbutton', { name: 'Discount amount' }, SLOW)) as HTMLInputElement
    expect(amount.value).toBe('10.00')
    expect(screen.getByText('EUR')).toBeDefined()
    fireEvent.change(amount, { target: { value: '12.50' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: /Apply 1 change/ }))
    await vi.waitFor(() => expect(onUpdate).toHaveBeenCalled(), SLOW)
    expect(onUpdate).toHaveBeenCalledWith(expect.objectContaining({ actions: [{ type: 'core.fixed_off_subtotal', params: { cents: 1250 }, sortOrder: 0 }] }))
  })

  // An amount is in one currency, so a rule holding one cannot be put on every channel - the backend refuses it, and
  // the form says so on the channel field first
  it('refuses to move a rule with an amount to every channel, on the channel field', async () => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, writable: true, value: vi.fn() })
    const onUpdate = vi.fn()
    renderPage({
      path: '/promotions/r1',
      adminId: 'admin-1',
      scope: onChannel(EU),
      routes: { '/promotions/:id': <PromotionRuleEditPage ruleId="r1" /> },
      mocks: [
        meMock(),
        ...typeMocks(),
        { request: { query: PromotionRuleDocument, variables: { id: 'r1' } }, result: { data: { promotionRule: { ...rule, channelId: 'ch-eu', actions: [tenOff] } } }, maxUsageCount: 3 },
        { request: { query: UpdatePromotionRuleDocument, variables: captureInput(onUpdate) }, result: { data: { updatePromotionRule: ruleFields } } },
        codesMock(),
      ],
    })

    await screen.findByRole('spinbutton', { name: 'Discount amount' }, SLOW)
    fireEvent.click(screen.getByRole('combobox', { name: 'Channel' }))
    fireEvent.click(await screen.findByRole('option', { name: 'All channels' }))
    expect(await screen.findByText(/A rule with a money amount needs a channel/)).toBeDefined()
    const amount = screen.getByRole('spinbutton', { name: 'Discount amount' }) as HTMLInputElement
    expect(amount.disabled).toBe(true)
    expect(screen.getByText(/this rule needs a channel first/)).toBeDefined()
    // The review opens as for any edit, and applying it is refused with the reason - nothing is written
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    const dialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    expect(await within(dialog).findByText(/A rule with a money amount needs a channel/)).toBeDefined()
    expect(onUpdate).not.toHaveBeenCalled()
  })

  // The form's own check works from the schemas it was served. When they do not mark the amount - a plugin's action
  // type, a dashboard older than the backend - the backend is the one to refuse, and its code and the input it names
  // put the reason on the same field. The sentence it words the refusal with is not read
  it('puts the reason on the channel field when the backend is the one to refuse', async () => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, writable: true, value: vi.fn() })
    const unmarked = typeMocks().map((m) => {
      const types = m.result.data.promotionActionTypes
      if (!types) return m
      return { ...m, result: { data: { promotionActionTypes: types.map((t) => ({ ...t, paramsSchema: { type: 'object', properties: { cents: { type: 'integer', title: 'Discount amount' } } } })) } } }
    })
    renderPage({
      path: '/promotions/r1',
      adminId: 'admin-1',
      scope: onChannel(EU),
      routes: { '/promotions/:id': <PromotionRuleEditPage ruleId="r1" /> },
      mocks: [
        meMock(),
        ...unmarked,
        { request: { query: PromotionRuleDocument, variables: { id: 'r1' } }, result: { data: { promotionRule: { ...rule, channelId: 'ch-eu', actions: [tenOff] } } }, maxUsageCount: 3 },
        {
          request: { query: UpdatePromotionRuleDocument, variables: () => true },
          result: { errors: [{ message: 'worded however the backend likes', extensions: { code: 'PROMOTION_AMOUNT_NEEDS_CHANNEL', class: 'VALIDATION', field: 'channelId' } }] },
        },
        codesMock(),
      ],
    })

    fireEvent.click(await screen.findByRole('combobox', { name: 'Channel' }, SLOW))
    fireEvent.click(await screen.findByRole('option', { name: 'All channels' }))
    // Nothing on the page objects: the form does not know the amount is money
    expect(screen.queryByText(/A rule with a money amount needs a channel/)).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    const dialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    expect(await screen.findByText(/A rule with a money amount needs a channel/, {}, SLOW)).toBeDefined()
    expect(screen.getByRole('alertdialog')).toBe(dialog)
  })

  // A rule made before amounts needed a channel still runs, and is flagged. Pausing or renaming it is not refused -
  // the backend takes an update that leaves its channel, conditions and actions as they were
  it('flags a rule on every channel that holds an amount, and still lets it be paused', async () => {
    const onUpdate = vi.fn()
    const legacy = { ...rule, channelId: null, needsChannel: true, actions: [tenOff] }
    renderPage({
      path: '/promotions/r1',
      adminId: 'admin-1',
      scope: { ...globalScope, channels: [US, EU] },
      routes: { '/promotions/:id': <PromotionRuleEditPage ruleId="r1" /> },
      mocks: [
        meMock(),
        ...typeMocks(),
        { request: { query: PromotionRuleDocument, variables: { id: 'r1' } }, result: { data: { promotionRule: legacy } }, maxUsageCount: 3 },
        { request: { query: UpdatePromotionRuleDocument, variables: captureInput(onUpdate) }, result: { data: { updatePromotionRule: { ...ruleFields, needsChannel: true, actions: [tenOff], isActive: false } } } },
        codesMock(),
      ],
    })

    expect(await screen.findByText('Needs a channel', {}, SLOW)).toBeDefined()
    expect(((await screen.findByRole('spinbutton', { name: 'Discount amount' })) as HTMLInputElement).disabled).toBe(true)
    fireEvent.click(screen.getByRole('switch', { name: /Live/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: /Apply 1 change/ }))
    await vi.waitFor(() => expect(onUpdate).toHaveBeenCalled(), SLOW)
    expect(onUpdate).toHaveBeenCalledWith(expect.objectContaining({ isActive: false, channelId: '' }))
  })

  // A rule can hold thousands of generated codes - the table used to load the first 1000 and search those in the
  // browser, so the rest could never be found. Search, the Active filter and the page now reach the server
  it('asks the server for the searched, filtered page of codes', async () => {
    const asked = vi.fn()
    const filter = encodeURIComponent(JSON.stringify([{ id: 'isActive', value: ['true'] }]))
    renderPage({
      path: `/promotions/r1?codes_q=spring&codes_f=${filter}&codes_size=10`,
      adminId: 'admin-1',
      routes: { '/promotions/:id': <PromotionRuleEditPage ruleId="r1" /> },
      mocks: [
        meMock(),
        { request: { query: PromotionRuleDocument, variables: { id: 'r1' } }, result: { data: { promotionRule: rule } }, maxUsageCount: 3 },
        codesMock(asked, 45),
      ],
    })
    expect(await screen.findByText('SPRING-1', {}, SLOW)).toBeDefined()
    expect(asked).toHaveBeenCalledWith({ id: 'r1', search: 'spring', isActive: true, limit: 10, offset: 0 })
    expect(screen.getByText('45 rows')).toBeDefined()
  })
})

// A channel admin reads the rules that run on every channel. The page offered them a Save the backend refused, and asked
// for the codes - which take promotions.manage - so the section came back as an error
describe('PromotionRuleForm on a rule the admin cannot manage', () => {
  const channelAdmin = meMock({ superuser: false, permissions: ['promotions.manage'], channelId: 'ch-eu' })
  const scope = { ...onChannel(EU), channels: [EU], restrictedToChannels: true }
  const open = (stored: Omit<typeof rule, 'channelId'> & { channelId: string | null }, asked: Parameters<typeof codesMock>[0], me = channelAdmin) =>
    renderPage({
      path: '/promotions/r1',
      adminId: 'admin-1',
      scope,
      routes: { '/promotions/:id': <PromotionRuleEditPage ruleId="r1" /> },
      mocks: [me, { request: { query: PromotionRuleDocument, variables: { id: 'r1' } }, result: { data: { promotionRule: stored } }, maxUsageCount: 3 }, codesMock(asked, 1)],
    })

  it('opens a rule on every channel read-only, without Save or the codes', async () => {
    const asked = vi.fn()
    open({ ...rule, canManage: false }, asked)
    const name = await screen.findByLabelText('Name', {}, SLOW)
    expect(name.matches(':disabled')).toBe(true)
    expect(screen.getByText('Read-only')).toBeDefined()
    expect(screen.getByText('All channels', { selector: '[data-slot="badge"]' })).toBeDefined()
    expect(screen.getByText(/takes the promotions permission on every channel/)).toBeDefined()
    expect(screen.queryByRole('button', { name: 'Save changes' })).toBeNull()
    expect(screen.queryByRole('heading', { name: /Codes$/ })).toBeNull()
    expect(asked).not.toHaveBeenCalled()
  })

  it('opens a channel’s rule read-only for an admin who only views promotions', async () => {
    const asked = vi.fn()
    open({ ...rule, channelId: 'ch-eu', canManage: false }, asked, meMock({ superuser: false, permissions: ['promotions.view'], channelId: 'ch-eu' }))
    expect((await screen.findByLabelText('Name', {}, SLOW)).matches(':disabled')).toBe(true)
    expect(screen.getByText('Read-only')).toBeDefined()
    expect(screen.getByText(/takes the promotions permission on EU store/)).toBeDefined()
    expect(screen.queryByRole('button', { name: 'Save changes' })).toBeNull()
    expect(asked).not.toHaveBeenCalled()
  })

  it('keeps the rule on the admin’s own channel editable, with its codes', async () => {
    const asked = vi.fn()
    open({ ...rule, channelId: 'ch-eu', canManage: true }, asked)
    expect((await screen.findByLabelText('Name', {}, SLOW)).matches(':disabled')).toBe(false)
    expect(screen.queryByText('Read-only')).toBeNull()
    expect(screen.getByRole('button', { name: 'Save changes' })).toBeDefined()
    expect(screen.getByRole('heading', { name: /Codes$/ })).toBeDefined()
    expect(await screen.findByText('SPRING-1', {}, SLOW)).toBeDefined()
    expect(asked).toHaveBeenCalled()
  })
})

const tenOff = { __typename: 'PromotionAction', id: 'a1', type: 'core.fixed_off_subtotal', params: { cents: 1000 }, paramsVersion: 1, sortOrder: 0 }

// The type catalogs, with the schema that marks the amount
function typeMocks() {
  const fixedOff = {
    __typename: 'PromotionTypeDescriptor',
    slug: 'core.fixed_off_subtotal',
    label: 'Fixed amount off subtotal',
    description: '',
    paramsSchema: { type: 'object', required: ['cents'], properties: { cents: { type: 'integer', minimum: 1, title: 'Discount amount', 'x-widget': 'money' } } },
  }
  return [
    { request: { query: PromotionActionTypesDocument }, result: { data: { promotionActionTypes: [fixedOff] } }, maxUsageCount: 5 },
    { request: { query: PromotionConditionTypesDocument }, result: { data: { promotionConditionTypes: [] } }, maxUsageCount: 5 },
  ]
}

function codesMock(asked = vi.fn(), totalCount = 0) {
  const code = {
    __typename: 'PromotionCode', id: 'c1', ruleId: 'r1', code: 'SPRING-1', maxUses: null, perCustomerLimit: null, validFrom: null,
    validTo: null, restrictedToEmail: '', usedCount: 0, isActive: true, createdAt: '2026-03-01T00:00:00Z', updatedAt: '2026-03-01T00:00:00Z',
  }
  return {
    request: { query: PromotionRuleCodesDocument, variables: captureInput(asked) },
    result: { data: { promotionRule: { __typename: 'PromotionRule', id: 'r1', codes: { __typename: 'PromotionCodeList', items: totalCount ? [code] : [], totalCount } } } },
    maxUsageCount: 3,
  }
}
