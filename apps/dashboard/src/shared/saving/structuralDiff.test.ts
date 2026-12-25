import { describe, expect, it } from 'vitest'
import { humanize, structuralDiff } from './structuralDiff'

describe('structuralDiff', () => {
  it('reports each field that differs, by where it sits, and nothing for what is the same', () => {
    const before = { name: 'Welcome', coverage: 50, goalEvent: '' }
    expect(structuralDiff('', before, { ...before, name: 'Welcome back', coverage: 80 })).toEqual([
      { kind: 'change', label: 'Name', before: 'Welcome', after: 'Welcome back' },
      { kind: 'change', label: 'Coverage', before: '50', after: '80' },
    ])
    expect(structuralDiff('', before, { ...before })).toEqual([])
  })

  it('walks a list by item: changed inside, added, removed', () => {
    const before = { steps: [{ id: 'a', type: 'email', data: { subject: 'Hi' } }, { id: 'b', type: 'wait', data: { hours: 2 } }] }
    const after = { steps: [{ id: 'a', type: 'email', data: { subject: 'Hello' } }, { id: 'c', type: 'sms', data: {} }] }
    expect(structuralDiff('', before, after)).toEqual([
      { kind: 'change', label: 'Steps · email · Data · Subject', before: 'Hi', after: 'Hello' },
      { kind: 'add', label: 'Steps · sms', before: '', after: 'sms' },
      { kind: 'remove', label: 'Steps · wait', before: 'wait', after: '' },
    ])
  })

  it('says when the same items are only in another order', () => {
    const a = { id: 'a', name: 'Email' }
    const b = { id: 'b', name: 'Phone' }
    expect(structuralDiff('Fields', [a, b], [b, a])).toEqual([{ kind: 'change', label: 'Fields · order', before: 'Email, Phone', after: 'Phone, Email' }])
  })

  it('names things the caller\'s way, leaves out what it is told to, and never prints JSON', () => {
    const before = { steps: [{ id: 'a', type: 'send_email', position: { x: 1, y: 1 }, data: null }] }
    const after = { steps: [{ id: 'a', type: 'send_email', position: { x: 9, y: 9 }, data: { subject: 'Hi' } }] }
    const rows = structuralDiff('', before, after, { skip: ['position'], labels: { data: 'Settings' }, nameOf: (s) => (s.type === 'send_email' ? 'Send email' : undefined) })
    expect(rows).toEqual([{ kind: 'add', label: 'Steps · Send email · Settings', before: '', after: '' }])
    expect(JSON.stringify(rows)).not.toContain('{\\"')
  })

  it('stops at a readable number of rows and says how many more there are', () => {
    const many = (n: number) => ({ items: Array.from({ length: 60 }, (_, i) => ({ id: `i${i}`, name: `Item ${i}`, value: n })) })
    const rows = structuralDiff('', many(1), many(2), { max: 10 })
    expect(rows).toHaveLength(11)
    expect(rows.at(-1)).toEqual({ kind: 'change', label: 'More', before: '', after: '50 more changes' })
  })

  it('puts a key in plain words', () => {
    expect([humanize('buttonLabel'), humanize('delay_seconds'), humanize('name')]).toEqual(['Button label', 'Delay seconds', 'Name'])
  })
})
