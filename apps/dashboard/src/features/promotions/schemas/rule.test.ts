import { describe, expect, it } from 'vitest'
import { RULE_LABELS, ruleDiff, toRuleInput, toRuleUpdateInput, toRuleValues } from './rule'

// A rule made in the dashboard was always global: the form held no channel, sent none and showed none.
// The channel is a field of the record now - in the values, the input, the labels and the diff

const stored = {
  slug: 'ten-off',
  name: '10% off',
  description: '',
  publicLabel: '',
  channelId: null as string | null,
  requiresCode: true,
  priority: 10,
  stopAfterApply: 'NONE' as const,
  exclusivityGroup: '',
  validFrom: null,
  validTo: null,
  maxUses: null,
  perCustomerLimit: null,
  isActive: true,
  labelMediaId: null,
  bannerMediaId: null,
  pillText: '',
  pillTextColor: '',
  pillBgColor: '',
  contents: [],
  conditions: [],
  actions: [],
}

const names: Record<string, string> = { 'ch-us': 'US store', 'ch-eu': 'EU store' }
const channelName = (id: string) => (id ? (names[id] ?? 'Another channel') : 'All channels')

describe('a rule’s channel', () => {
  it('starts a new rule on the channel it is given, and on every channel when given none', () => {
    expect(toRuleValues(undefined, 'en', 'ch-eu').channelId).toBe('ch-eu')
    expect(toRuleValues(undefined, 'en').channelId).toBe('')
  })

  it('reads a stored rule’s own channel, whatever a new rule would start on', () => {
    expect(toRuleValues(stored, 'en', 'ch-eu').channelId).toBe('')
    expect(toRuleValues({ ...stored, channelId: 'ch-us' }, 'en', 'ch-eu').channelId).toBe('ch-us')
  })

  it('sends the channel with the rule - an empty string for every channel, which is how an update clears it', () => {
    expect(toRuleInput({ ...toRuleValues(stored, 'en'), channelId: 'ch-eu' }).channelId).toBe('ch-eu')
    expect(toRuleInput(toRuleValues(stored, 'en')).channelId).toBe('')
  })

  it('lists a move by the channels’ names', () => {
    const before = toRuleValues(stored, 'en')
    expect(RULE_LABELS.channelId).toBe('Channel')
    expect(ruleDiff(before, { ...before, channelId: 'ch-eu' }, channelName)).toEqual([
      { kind: 'change', label: 'Channel', before: 'All channels', after: 'EU store' },
    ])
    const onUs = { ...before, channelId: 'ch-us' }
    expect(ruleDiff(onUs, { ...onUs, channelId: 'ch-eu' }, channelName)).toEqual([{ kind: 'change', label: 'Channel', before: 'US store', after: 'EU store' }])
    expect(ruleDiff(onUs, onUs, channelName)).toEqual([])
  })
})

// An update reads a null date or cap as "leave it as it is", and the form sent null for an emptied field - so a start
// date, an end date, a total cap or a per-customer cap could never be taken off a rule once it had one
describe('emptying a date or a cap', () => {
  const limited = { ...stored, validFrom: '2026-03-01T09:30:00Z', validTo: '2026-03-31T21:00:00Z', maxUses: 100, perCustomerLimit: 2 }

  it('asks the update to remove each empty one by name, and leaves the rest as values', () => {
    const before = toRuleValues(limited, 'en')
    const input = toRuleUpdateInput('r1', { ...before, validTo: '', maxUses: '' })
    expect(input).toMatchObject({
      id: 'r1',
      validFrom: '2026-03-01T09:30:00.000Z',
      clearValidFrom: false,
      validTo: null,
      clearValidTo: true,
      maxUses: null,
      clearMaxUses: true,
      perCustomerLimit: 2,
      clearPerCustomerLimit: false,
    })
  })

  it('says so for a field that was empty all along - the form states the whole rule', () => {
    expect(toRuleUpdateInput('r1', toRuleValues(stored, 'en'))).toMatchObject({
      clearValidFrom: true,
      clearValidTo: true,
      clearMaxUses: true,
      clearPerCustomerLimit: true,
    })
  })

  it('keeps the flags out of a create, which has nothing to remove', () => {
    expect(Object.keys(toRuleInput(toRuleValues(limited, 'en'))).filter((k) => k.startsWith('clear'))).toEqual([])
  })

  it('lists a removal in words, not as a blank', () => {
    const before = toRuleValues(limited, 'en')
    expect(ruleDiff(before, { ...before, validFrom: '', validTo: '', maxUses: '', perCustomerLimit: '' })).toEqual([
      { kind: 'change', label: 'Valid from', before: before.validFrom, after: 'no start' },
      { kind: 'change', label: 'Valid to', before: before.validTo, after: 'no end' },
      { kind: 'change', label: 'Max uses', before: '100', after: 'unlimited' },
      { kind: 'change', label: 'Per-customer limit', before: '2', after: 'unlimited' },
    ])
    const open = toRuleValues(stored, 'en')
    expect(ruleDiff(open, { ...open, maxUses: '5' })).toEqual([{ kind: 'change', label: 'Max uses', before: 'unlimited', after: '5' }])
    expect(ruleDiff(open, open)).toEqual([])
  })
})
