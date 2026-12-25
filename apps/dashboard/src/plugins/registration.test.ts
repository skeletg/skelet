import { afterEach, describe, expect, it, vi } from 'vitest'
import { __resetListExtensionsForTests, getListColumns, registerListColumn } from '@/components/data-table/extensions'
import { __resetRefusedRegistrationsForTests, refuseRegistration, refusedRegistrations } from './registration'

afterEach(() => {
  vi.unstubAllEnvs()
  vi.restoreAllMocks()
  __resetRefusedRegistrationsForTests()
  __resetListExtensionsForTests()
})

// Registrations run as the app's modules load, before any boundary is mounted - a throw there is a blank page
describe('a registration a registry cannot take', () => {
  it('throws in development and tests, so its author meets it at once', () => {
    expect(() => refuseRegistration('slots: duplicate id "acme:x"')).toThrow('duplicate id "acme:x"')
  })

  it('is refused, logged and listed in a production build - the rest of the app still loads', () => {
    vi.stubEnv('PROD', true)
    const log = vi.spyOn(console, 'error').mockImplementation(() => {})
    expect(() => refuseRegistration('slots: duplicate id "acme:x"')).not.toThrow()
    expect(refusedRegistrations()).toEqual(['slots: duplicate id "acme:x"'])
    expect(log).toHaveBeenCalledWith('registration refused: slots: duplicate id "acme:x"')
  })

  it('keeps the first of two plugins claiming one id, in production', () => {
    vi.stubEnv('PROD', true)
    vi.spyOn(console, 'error').mockImplementation(() => {})
    registerListColumn({ id: 'acme:margin', target: 'products', column: { id: 'first' } })
    registerListColumn({ id: 'acme:margin', target: 'products', column: { id: 'second' } })
    expect(getListColumns('products').map((c) => c.column.id)).toEqual(['first'])
    expect(refusedRegistrations()).toHaveLength(1)
  })
})
