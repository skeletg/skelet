import { describe, expect, it } from 'vitest'
import { CMS_BLOCK_TYPES, blockCategory, blockDescriptor, blockLabel, newBlock, shortPreview } from './page-blocks'

// What these pin: the catalogue the page builder offers. Every type is offered once and filed under a group, and the
// company-reviews block carries the three things an admin decides about it - its heading, whether the reviews are
// listed under the rating, and how many at a time

describe('the block catalogue', () => {
  it('offers each type once, with a name, a hint and a group of its own choosing', () => {
    const types = CMS_BLOCK_TYPES.map((d) => d.type)
    expect(new Set(types).size).toBe(types.length)
    for (const d of CMS_BLOCK_TYPES) {
      expect(d.label, d.type).not.toBe('')
      expect(d.hint, d.type).not.toBe('')
    }
    // 'Advanced' is where an unfiled type lands - only these three are meant to be there
    expect(types.filter((t) => blockCategory(t) === 'Advanced').sort()).toEqual(['form', 'html', 'ref'])
  })

  it('offers company reviews: a heading, what to show and how many at a time', () => {
    const d = blockDescriptor('company_reviews')
    expect(d?.label).toBe('Company reviews')
    expect(blockLabel('company_reviews')).toBe('Company reviews')
    expect(blockCategory('company_reviews')).toBe('Content')
    expect(d?.container).toBeUndefined()
    expect(d?.fields.map((f) => [f.key, f.kind])).toEqual([
      ['heading', 'text'],
      ['show', 'select'],
      ['pageSize', 'number'],
    ])
    expect(d?.fields[1].options?.map((o) => o.value)).toEqual(['reviews', 'summary'])
    // The page size only means something when the reviews are listed
    expect(d?.fields[2].showIf).toEqual({ key: 'show', equals: 'reviews' })
  })

  it('starts a new company-reviews block listing the reviews, so its page size is offered at once', () => {
    const block = newBlock('company_reviews')
    expect(block.type).toBe('company_reviews')
    expect(block.props).toEqual({ show: 'reviews' })
    expect(block.id).not.toBe('')
  })

  it('summarises a company-reviews block by its heading and what it shows', () => {
    const block = (props: Record<string, unknown>) => ({ id: 'b1', type: 'company_reviews', props })
    expect(shortPreview(block({ show: 'reviews' }))).toBe('rating and reviews')
    expect(shortPreview(block({ show: 'summary', heading: 'Trusted by buyers' }))).toBe('Trusted by buyers · rating only')
    // A block that came in through the API with nothing set lists the reviews, as the storefront does
    expect(shortPreview(block({}))).toBe('rating and reviews')
  })
})
