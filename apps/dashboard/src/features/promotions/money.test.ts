import { describe, expect, it } from 'vitest'
import { amountNeedsChannel, holdsMoney, type MoneyTypes } from './money'

// The walk the backend's promotion.HoldsMoney makes, over the same schemas it publishes: a property marked
// "x-widget": "money" with a value other than zero, at the top level or in a condition nested in another type's parameters

const types: MoneyTypes = {
  conditions: [
    { slug: 'core.cart_subtotal_range', paramsSchema: { type: 'object', properties: { min_cents: { type: 'integer', 'x-widget': 'money' }, max_cents: { type: 'integer', 'x-widget': 'money' } } } },
    { slug: 'core.country_in', paramsSchema: { type: 'object', properties: { countries: { type: 'array', items: { type: 'string' } } } } },
    { slug: 'core.all_of', paramsSchema: { type: 'object', properties: { children: { type: 'array', items: { type: 'object', 'x-widget': 'nested-condition' } } } } },
    { slug: 'core.not', paramsSchema: { type: 'object', properties: { child: { type: 'object', 'x-widget': 'nested-condition' } } } },
  ],
  actions: [
    { slug: 'core.fixed_off_subtotal', paramsSchema: { type: 'object', properties: { cents: { type: 'integer', 'x-widget': 'money' } } } },
    { slug: 'core.percent_off_subtotal', paramsSchema: { type: 'object', properties: { bps: { type: 'integer' }, max_cents: { type: 'integer', 'x-widget': 'money' } } } },
    {
      slug: 'core.bogo',
      paramsSchema: {
        type: 'object',
        properties: {
          target_condition: { type: 'object', 'x-widget': 'nested-condition' },
          get_kind: { type: 'string' },
          value: { type: 'integer', 'x-widget': 'money', 'x-money-when': { get_kind: 'fixed' } },
        },
      },
    },
    { slug: 'acme.unmarked', paramsSchema: { type: 'object', properties: { cents: { type: 'integer' } } } },
  ],
}

const row = (type: string, params: unknown) => ({ type, params })

describe('holdsMoney', () => {
  it.each([
    ['a fixed amount off', [], [row('core.fixed_off_subtotal', { cents: 1000 })], true],
    ['an amount of nothing', [], [row('core.fixed_off_subtotal', { cents: 0 })], false],
    ['a percentage', [], [row('core.percent_off_subtotal', { bps: 1000 })], false],
    ['a percentage with a cap', [], [row('core.percent_off_subtotal', { bps: 1000, max_cents: 500 })], true],
    ['a subtotal floor', [row('core.cart_subtotal_range', { min_cents: 5000 })], [], true],
    ['a condition with no amount', [row('core.country_in', { countries: ['DE'] })], [], false],
    ['an amount nested in all_of', [row('core.all_of', { children: [{ type: 'core.country_in', params: {} }, { type: 'core.cart_subtotal_range', params: { max_cents: 1 } }] })], [], true],
    ['an amount nested twice', [row('core.not', { child: { type: 'core.all_of', params: { children: [{ type: 'core.cart_subtotal_range', params: { min_cents: 1 } }] } } })], [], true],
    ['nothing nested', [row('core.not', { child: { type: 'core.country_in', params: {} } })], [], false],
    ['a fixed buy-one-get-one', [], [row('core.bogo', { get_kind: 'fixed', value: 500 })], true],
    ['a percentage buy-one-get-one, whose value is basis points', [], [row('core.bogo', { get_kind: 'percent', value: 5000 })], false],
    ['a buy-one-get-one with no kind yet', [], [row('core.bogo', { value: 500 })], false],
    ['an amount in the condition a buy-one-get-one targets', [], [row('core.bogo', { get_kind: 'free', target_condition: { type: 'core.cart_subtotal_range', params: { min_cents: 100 } } })], true],
    ['a type that marks nothing', [], [row('acme.unmarked', { cents: 1000 })], false],
    ['a type this build does not know', [], [row('acme.gone', { cents: 1000 })], false],
    ['a row with no type yet', [row('', {})], [row('', {})], false],
    ['an amount typed as text', [], [row('core.fixed_off_subtotal', { cents: '1000' })], false],
  ])('%s', (_name, conditions, actions, want) => {
    expect(holdsMoney(types, conditions, actions)).toBe(want)
  })
})

// The backend's rule for when a rule on every channel is refused for holding an amount: on a create, and on an update
// that changes the channel, the conditions or the actions - a pause or a rename of a rule already like that goes through
describe('amountNeedsChannel', () => {
  const amount = { channelId: '', conditions: [], actions: [row('core.fixed_off_subtotal', { cents: 1000 })] }

  it('refuses a new rule on every channel with an amount', () => {
    expect(amountNeedsChannel(types, null, amount)).toBe(true)
  })
  it('takes a new rule on a channel, and one with no amount', () => {
    expect(amountNeedsChannel(types, null, { ...amount, channelId: 'ch-eu' })).toBe(false)
    expect(amountNeedsChannel(types, null, { ...amount, actions: [row('core.percent_off_subtotal', { bps: 500 })] })).toBe(false)
  })
  it('lets a rule that is already like that be saved when its channel, conditions and actions are as they were', () => {
    expect(amountNeedsChannel(types, amount, amount)).toBe(false)
  })
  it('refuses a move to every channel, and a changed amount on a rule already there', () => {
    expect(amountNeedsChannel(types, { ...amount, channelId: 'ch-eu' }, amount)).toBe(true)
    expect(amountNeedsChannel(types, amount, { ...amount, actions: [row('core.fixed_off_subtotal', { cents: 2000 })] })).toBe(true)
    expect(amountNeedsChannel(types, amount, { ...amount, conditions: [row('core.country_in', { countries: ['DE'] })] })).toBe(true)
  })
})
