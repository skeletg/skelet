import { describe, expect, it } from 'vitest'
import { reasonSchema, toReasonCreateInput, toReasonUpdateInput, toReasonValues } from './adjustment-reason'

const issuesOf = (values: unknown) => reasonSchema.safeParse(values).error?.issues.map((i) => i.message) ?? []

describe('adjustment reason schema', () => {
  it('starts a new reason active, at the top', () => {
    expect(toReasonValues()).toEqual({ code: '', name: '', sortOrder: 0, isActive: true })
  })

  it('holds the code to what the server takes', () => {
    const base = { ...toReasonValues(), name: 'Sample' }
    expect(issuesOf({ ...base, code: 'sample_given-2' })).toEqual([])
    expect(issuesOf({ ...base, code: 'Sample Given' })).toEqual(['Lowercase letters, numbers, underscores and hyphens only'])
    expect(issuesOf({ ...base, code: '' })).toContain('Slug is required')
    expect(issuesOf({ ...base, code: 'sample', name: '  ' })).toEqual(['Name is required'])
  })

  it('sends the code on create and never on update', () => {
    const values = { code: 'sample', name: ' Sample given away ', sortOrder: 70, isActive: false }
    expect(toReasonCreateInput(values)).toEqual({ code: 'sample', name: 'Sample given away', sortOrder: 70, isActive: false })
    expect(toReasonUpdateInput('r1', values)).toEqual({ id: 'r1', name: 'Sample given away', sortOrder: 70, isActive: false })
  })
})
