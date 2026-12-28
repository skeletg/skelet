import { describe, expect, it } from 'vitest'
import { RULE_LABELS, ruleDiff, toRuleInput, toRuleValues } from './rule'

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
