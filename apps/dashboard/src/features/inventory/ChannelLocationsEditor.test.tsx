import { useState } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
import type { MockLink } from '@apollo/client/testing'
import { fireEvent, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SLOW, meMock, renderSection } from '@/test/page-harness'
import { ChannelLocationsEditor } from './ChannelLocationsEditor'
import {
  ChannelWithLocationsDocument,
  InventoryLocationsDocument,
  InventoryModeDocument,
  SetChannelLocationsDocument,
} from './Inventory.gql'

// What these pin: setChannelLocations replaces a channel's whole list, and this pane used to build that list from
// whatever it had on screen - nothing, while the channel's read was pending, failed or refused - so one Add left the
// channel with a single location. Now there is nothing to click until the list has loaded, every edit is staged, and
// the one write goes through the page's Save with the list before and after

const location = (id: string, name: string, isActive = true) => ({
  __typename: 'InventoryLocation' as const,
  id,
  slug: name.toLowerCase(),
  name,
  isActive,
  storefrontVisible: false,
  type: 'WAREHOUSE' as const,
  line1: '',
  line2: '',
  city: '',
  region: '',
  postalCode: '',
  countryCode: '',
  latitude: null,
  longitude: null,
  timezone: '',
  hours: {},
  email: '',
  phone: '',
  contactName: '',
  externalReference: '',
  pickupEnabled: false,
  pickupInstructions: '',
  metadata: [],
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
})
const main = location('loc-1', 'Main')
const outlet = location('loc-2', 'Outlet')
const depot = location('loc-3', 'Depot')

type Loc = typeof main
const channelOf = (id: string, assigned: Loc[]) => ({
  __typename: 'Channel' as const,
  id,
  slug: id,
  name: id,
  inventoryLocations: assigned.map((l, priority) => ({
    __typename: 'ChannelInventoryLocation' as const,
    priority,
    location: { __typename: 'InventoryLocation' as const, id: l.id, slug: l.slug, name: l.name, isActive: l.isActive, storefrontVisible: false },
  })),
})

const EMPTY_STATE = /No locations assigned/
const controls = () => screen.queryAllByRole('button', { name: /^(Move|Remove|Add)/ }).concat(screen.queryAllByRole('combobox'))
// hidden: true - behind the open save dialog the page is aria-hidden, and one test reads the button there
const saveButton = () => screen.getByRole('button', { name: 'Save changes', hidden: true }) as HTMLButtonElement
// Read off the DOM for the same reason
const order = () => [...document.querySelectorAll('tbody tr')].map((row) => row.querySelector('td:nth-child(2) span')?.textContent)

const supporting = (all: Loc[] = [main, outlet, depot]): MockLink.MockedResponse[] => [
  { request: { query: InventoryLocationsDocument }, result: { data: { inventoryLocations: all } }, maxUsageCount: 5 },
  { request: { query: InventoryModeDocument }, result: { data: { inventoryMode: 'MULTI' } }, maxUsageCount: 5 },
]

// The channel's read answers with what the last save left, as the server would
function channelMocks(id: string, assigned: Loc[], onSet = vi.fn(), refusal?: string) {
  let current = assigned
  const byId = new Map([main, outlet, depot].map((l) => [l.id, l]))
  const mocks: MockLink.MockedResponse[] = [
    { request: { query: ChannelWithLocationsDocument, variables: { id } }, result: () => ({ data: { channel: channelOf(id, current) } }), maxUsageCount: 5 },
    {
      request: {
        query: SetChannelLocationsDocument,
        variables: (vars: Record<string, unknown>) => vars.channelId === id,
      },
      maxUsageCount: 5,
      result: (vars: { assignments: { locationId: string; priority: number }[] }) => {
        onSet(vars)
        if (refusal) return { errors: [{ message: refusal, extensions: { code: 'INVALID', class: 'INVALID' } }] }
        current = [...vars.assignments].sort((a, b) => a.priority - b.priority).map((a) => byId.get(a.locationId)!)
        return { data: { setChannelLocations: channelOf(id, current) } }
      },
    },
  ]
  return { mocks, onSet }
}

const nativeScrollIntoView = HTMLElement.prototype.scrollIntoView
function pick(name: string) {
  // cmdk scrolls the highlighted option into view, which jsdom has no method for
  Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, writable: true, value: vi.fn() })
  fireEvent.click(screen.getByRole('combobox'))
  fireEvent.click(screen.getByRole('option', { name: new RegExp(name) }))
  fireEvent.click(screen.getByRole('button', { name: 'Add' }))
}

afterEach(() => {
  if (nativeScrollIntoView) HTMLElement.prototype.scrollIntoView = nativeScrollIntoView
  else Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView')
})

describe('ChannelLocationsEditor', () => {
  it('offers nothing to click, and claims no empty list, while the list is still loading', async () => {
    renderSection(<ChannelLocationsEditor channelId="c1" />, [
      meMock(),
      ...supporting(),
      { request: { query: ChannelWithLocationsDocument, variables: { id: 'c1' } }, result: { data: { channel: channelOf('c1', [main]) } }, delay: Infinity },
    ])
    expect(await screen.findByText("Loading the channel's locations…")).toBeDefined()
    expect(screen.queryByText(EMPTY_STATE)).toBeNull()
    expect(controls()).toEqual([])
  })

  it('shows a failed or refused read as that, not as a channel with no locations', async () => {
    renderSection(
      <MemoryRouter>
        <ChannelLocationsEditor channelId="c1" />
      </MemoryRouter>,
      [
        meMock(),
        ...supporting(),
        {
          request: { query: ChannelWithLocationsDocument, variables: { id: 'c1' } },
          error: new CombinedGraphQLErrors({ errors: [{ message: 'missing channels.view on this channel', extensions: { code: 'FORBIDDEN', class: 'FORBIDDEN' } }] }),
        },
      ],
    )
    expect(await screen.findByText("Couldn't load the channel's locations", {}, SLOW)).toBeDefined()
    expect(screen.getByRole('button', { name: /Retry/ })).toBeDefined()
    expect(screen.queryByText(EMPTY_STATE)).toBeNull()
    expect(controls()).toEqual([])
  })

  it('stages adds, moves and removes, then writes the whole list once through the page Save', async () => {
    const { mocks, onSet } = channelMocks('c1', [main, outlet])
    renderSection(<ChannelLocationsEditor channelId="c1" />, [meMock(), ...supporting(), ...mocks])

    await screen.findByRole('button', { name: 'Move Outlet up' }, SLOW)
    expect(order()).toEqual(['Main', 'Outlet'])
    expect(saveButton().disabled).toBe(true)

    await screen.findByRole('combobox', {}, SLOW)
    pick('Depot')
    fireEvent.click(screen.getByRole('button', { name: 'Move Depot up' }))
    fireEvent.click(screen.getByRole('button', { name: 'Remove Main' }))
    expect(order()).toEqual(['Depot', 'Outlet'])
    expect(onSet).not.toHaveBeenCalled()

    fireEvent.click(saveButton())
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('1. Main, 2. Outlet')).toBeDefined()
    expect(within(dialog).getByText('1. Depot, 2. Outlet')).toBeDefined()
    expect(onSet).not.toHaveBeenCalled()

    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    await vi.waitFor(() => expect(onSet).toHaveBeenCalledTimes(1), SLOW)
    expect(onSet).toHaveBeenCalledWith({
      channelId: 'c1',
      assignments: [
        { locationId: 'loc-3', priority: 0 },
        { locationId: 'loc-2', priority: 1 },
      ],
    })
    await vi.waitFor(() => expect(saveButton().disabled).toBe(true), SLOW)
    expect(order()).toEqual(['Depot', 'Outlet'])
  })

  it('keeps the change staged, and says why, when the save is refused', async () => {
    const { mocks, onSet } = channelMocks('c1', [main, outlet], vi.fn(), 'location loc-2 is archived')
    renderSection(<ChannelLocationsEditor channelId="c1" />, [meMock(), ...supporting(), ...mocks])

    fireEvent.click(await screen.findByRole('button', { name: 'Move Outlet up' }, SLOW))
    fireEvent.click(saveButton())
    const dialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))

    expect(await within(dialog).findByText('location loc-2 is archived', {}, SLOW)).toBeDefined()
    expect(onSet).toHaveBeenCalledTimes(1)
    expect(order()).toEqual(['Outlet', 'Main'])
    expect(saveButton().disabled).toBe(false)
  })

  it('starts from the new channel alone when the header switches channel', async () => {
    const first = channelMocks('c1', [main, outlet])
    const second = channelMocks('c2', [depot])
    function Switching() {
      const [id, setId] = useState('c1')
      return (
        <>
          <button type="button" onClick={() => setId('c2')}>
            Switch channel
          </button>
          <ChannelLocationsEditor channelId={id} />
        </>
      )
    }
    renderSection(<Switching />, [meMock(), ...supporting(), ...first.mocks, ...second.mocks])

    fireEvent.click(await screen.findByRole('button', { name: 'Remove Main' }, SLOW))
    expect(saveButton().disabled).toBe(false)

    fireEvent.click(screen.getByRole('button', { name: 'Switch channel' }))
    await screen.findByRole('button', { name: 'Remove Depot' }, SLOW)
    expect(order()).toEqual(['Depot'])
    expect(saveButton().disabled).toBe(true)
    expect(first.onSet).not.toHaveBeenCalled()
    expect(second.onSet).not.toHaveBeenCalled()
  })

  it('is a plain list without inventory.manage on the channel', async () => {
    const { mocks } = channelMocks('c1', [main, location('loc-2', 'Outlet', false)])
    renderSection(<ChannelLocationsEditor channelId="c1" />, [
      // The grant is for another channel - holding it somewhere is not holding it here
      meMock({ superuser: false, permissions: ['inventory.manage'], channelId: 'c2' }),
      ...supporting(),
      ...mocks,
    ])
    expect(await screen.findByText('Read-only', {}, SLOW)).toBeDefined()
    expect(order()).toEqual(['Main', 'Outlet'])
    expect(screen.getByText('Inactive')).toBeDefined()
    expect(controls()).toEqual([])
  })
})
