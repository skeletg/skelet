import { useState } from 'react'
import { Observable, of, switchMap, throwError, timer } from 'rxjs'
import { describe, expect, it } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { ApolloClient, ApolloLink, InMemoryCache, gql as graphql } from '@apollo/client'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
import { ApolloProvider, useQuery } from '@apollo/client/react'
import { SaveConfirmDialog } from './SaveConfirmDialog'
import { SaveRegistryContext, useSaveRegistry, useSaveSection, type SectionRegistration } from './saveRegistry'
import { useSaveConfirm } from './useSaveConfirm'

// A save that fails must cost the admin nothing: the dialog stays open over what they staged, says why in the
// server's words or gives a reference to quote, and the same Apply tries again

function Section({ reg }: { reg: SectionRegistration }) {
  useSaveSection(reg)
  return null
}

function Page({ save }: { save: () => Promise<void> }) {
  const registry = useSaveRegistry()
  const confirm = useSaveConfirm(registry.saveAll)
  return (
    <SaveRegistryContext.Provider value={registry.contextValue}>
      <Section reg={{ id: 'general', title: 'General', diff: [{ label: 'Name', before: 'Old name', after: 'New name' }], save }} />
      <button onClick={confirm.open}>Save</button>
      <output data-testid="dirty">{registry.dirtySections.map((s) => s.id).join(',')}</output>
      <SaveConfirmDialog {...confirm.dialogProps} scopeLabel="Global" sections={registry.dirtySections} />
    </SaveRegistryContext.Provider>
  )
}

const gql = (message: string, extensions: Record<string, unknown>) => new CombinedGraphQLErrors({ errors: [{ message, extensions }] })

async function applyOnce(failure: unknown) {
  let fail = true
  const save = (): Promise<void> => (fail ? Promise.reject(failure) : Promise.resolve())
  render(<Page save={save} />)
  fireEvent.click(screen.getByText('Save'))
  fireEvent.click(await screen.findByText('Apply 1 change'))
  const notice = await screen.findByRole('alert')
  return { notice, fix: () => (fail = false) }
}

describe('useSaveConfirm', () => {
  it("keeps the dialog open over the staged change and says why, in the server's words", async () => {
    const { notice } = await applyOnce(gql('name is already in use', { code: 'NAME_TAKEN', class: 'CONFLICT', request_id: 'req-1' }))
    expect(notice.textContent).toBe('name is already in use')
    expect(screen.getByText('Save 1 change?')).toBeTruthy()
    expect(screen.getByText('New name')).toBeTruthy()
    expect(screen.getByTestId('dirty').textContent).toBe('general')
  })

  it("gives a reference to quote when the server failed, and never the server's own words up front", async () => {
    const { notice } = await applyOnce(gql('pq: connection refused', { code: 'INTERNAL', class: 'INTERNAL', request_id: 'req-2' }))
    expect(notice.querySelector('p')?.textContent).toBe('Save failed.')
    expect(screen.getByText('req-2')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Copy reference' })).toBeTruthy()
    expect(notice.querySelector('details')?.open).toBe(false)
    expect(screen.getByTestId('dirty').textContent).toBe('general')
  })

  it('says it could not confirm the save when the answer never came, and not that the save failed', async () => {
    const { notice } = await applyOnce(new TypeError('Failed to fetch'))
    expect(notice.getAttribute('data-error-kind')).toBe('unreachable')
    expect(notice.textContent).toContain('We could not confirm whether this was saved')
    expect(notice.textContent).toContain('could not be reached')
    expect(notice.textContent).not.toContain('Save failed')
    // What was staged is still staged, and still listed
    expect(screen.getByText('New name')).toBeTruthy()
    expect(screen.getByTestId('dirty').textContent).toBe('general')
  })

  it('tries again with the same Apply, and closes once the save goes through', async () => {
    const { fix } = await applyOnce(gql('boom', { code: 'INTERNAL', class: 'INTERNAL', request_id: 'req-3' }))
    fix()
    fireEvent.click(screen.getByText('Apply 1 change'))
    await waitFor(() => expect(screen.queryByText('Save 1 change?')).toBeNull())
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('still says something when what was thrown says nothing', async () => {
    const { notice } = await applyOnce(undefined)
    expect(notice.textContent).toBe('Save failed.')
  })

  it('forgets the reason once the dialog is cancelled', async () => {
    await applyOnce(gql('name is already in use', { code: 'NAME_TAKEN', class: 'CONFLICT' }))
    fireEvent.click(screen.getByText('Cancel'))
    await waitFor(() => expect(screen.queryByText('Save 1 change?')).toBeNull())
    fireEvent.click(screen.getByText('Save'))
    await screen.findByText('Save 1 change?')
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.getByTestId('dirty').textContent).toBe('general')
  })
})

// The answer to a save never came. The record is a query the page holds; what is staged is the page's own state. The
// server here applies what the test tells it to, then loses the answer, so "was it saved?" has a different truth each time

const RECORD = graphql`
  query Record {
    record {
      id
      name
      note
    }
  }
`
type Stored = { name: string; note: string }

function server(stored: Stored) {
  const state = { stored, down: false, asked: 0 }
  // Answers a moment later, as a network does: an answer in the same tick would hide a page that unmounts while it waits
  const link = new ApolloLink((): Observable<ApolloLink.Result> => {
    state.asked++
    const answer = state.down
      ? throwError(() => new TypeError('Failed to fetch'))
      : of({ data: { record: { __typename: 'Record', id: 'r1', ...state.stored } } })
    return timer(5).pipe(switchMap(() => answer))
  })
  // The dashboard's own defaults (lib/apollo.ts): every read goes to the network
  const client = new ApolloClient({
    link,
    cache: new InMemoryCache(),
    defaultOptions: { watchQuery: { fetchPolicy: 'network-only', nextFetchPolicy: 'network-only' }, query: { fetchPolicy: 'network-only' } },
  })
  return { state, client }
}

// Shaped like the detail pages: the query lives in a wrapper that shows a placeholder while it is loading, and the form -
// with what is staged in it, and the dialog - lives underneath. A reload that turned `loading` on would unmount all of it
function RecordPage({ save }: { save: () => Promise<void> }) {
  const { data, loading } = useQuery<{ record: Stored }>(RECORD, { notifyOnNetworkStatusChange: true })
  if (loading || !data) return <p>Loading record…</p>
  return <RecordForm stored={data.record} save={save} />
}

function RecordForm({ stored, save }: { stored: Stored; save: () => Promise<void> }) {
  const registry = useSaveRegistry()
  const confirm = useSaveConfirm(registry.saveAll)
  const [staged] = useState<Stored>({ name: 'New name', note: 'New note' })
  const diff = (['name', 'note'] as const).filter((k) => stored[k] !== staged[k]).map((k) => ({ label: k, before: stored[k], after: staged[k] }))
  return (
    <SaveRegistryContext.Provider value={registry.contextValue}>
      <Section reg={{ id: 'general', title: 'General', diff, save }} />
      <button onClick={confirm.open}>Save</button>
      <output data-testid="staged">{`${staged.name}|${staged.note}`}</output>
      <SaveConfirmDialog {...confirm.dialogProps} scopeLabel="Global" sections={registry.dirtySections} />
    </SaveRegistryContext.Provider>
  )
}

// Stages two changes, applies them, and loses the answer after the server did `applied` with them
async function loseTheAnswer(applied: Partial<Stored>, failure: unknown = new TypeError('Failed to fetch')) {
  const s = server({ name: 'Old name', note: 'Old note' })
  const save = (): Promise<void> => {
    s.state.stored = { ...s.state.stored, ...applied }
    return Promise.reject(failure)
  }
  render(
    <ApolloProvider client={s.client}>
      <RecordPage save={save} />
    </ApolloProvider>,
  )
  fireEvent.click(await screen.findByText('Save'))
  fireEvent.click(await screen.findByText('Apply 2 changes'))
  await screen.findByRole('alert')
  return s
}

describe('a save whose answer never came', () => {
  it('offers to reload the record, and then lists only what is still unsaved', async () => {
    await loseTheAnswer({ name: 'New name' })
    expect(screen.getByText('We could not confirm whether this was saved')).toBeTruthy()
    expect(screen.getByText('Save 2 changes?')).toBeTruthy()

    fireEvent.click(screen.getByRole('button', { name: 'Reload record' }))

    // The name reached the record, the note did not
    expect(await screen.findByText('Save 1 change?')).toBeTruthy()
    expect(screen.queryByText('New name')).toBeNull()
    expect(screen.getByText('New note')).toBeTruthy()
    expect(screen.getByRole('status').textContent).toContain('The record was reloaded')
    expect(screen.queryByRole('alert')).toBeNull()
    // Nothing the admin staged was touched by the reload
    expect(screen.getByTestId('staged').textContent).toBe('New name|New note')
    expect(screen.getByText('Apply 1 change')).toBeTruthy()
  })

  it('says the save went through when the reloaded record holds everything that was staged', async () => {
    await loseTheAnswer({ name: 'New name', note: 'New note' })

    fireEvent.click(screen.getByRole('button', { name: 'Reload record' }))

    expect((await screen.findByRole('status')).textContent).toContain('The save went through')
    expect(screen.getByText('Nothing is left to save.')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Close' })).toBeTruthy()
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('keeps everything listed when the reloaded record holds none of it', async () => {
    await loseTheAnswer({})

    fireEvent.click(screen.getByRole('button', { name: 'Reload record' }))

    expect((await screen.findByRole('status')).textContent).toContain('What is listed above is not in it yet')
    expect(screen.getByText('Save 2 changes?')).toBeTruthy()
    expect(screen.getByText('New name')).toBeTruthy()
    expect(screen.getByText('New note')).toBeTruthy()
  })

  it('says so when the record cannot be reloaded either, and keeps offering', async () => {
    const s = await loseTheAnswer({ name: 'New name' })
    s.state.down = true

    fireEvent.click(screen.getByRole('button', { name: 'Reload record' }))

    expect(await screen.findByText(/could not be reloaded/)).toBeTruthy()
    expect(screen.getByText('We could not confirm whether this was saved')).toBeTruthy()
    expect(screen.getByText('Save 2 changes?')).toBeTruthy()
    expect((screen.getByRole('button', { name: 'Reload record' }) as HTMLButtonElement).disabled).toBe(false)
    expect(screen.getByTestId('staged').textContent).toBe('New name|New note')
  })

  it('treats a gateway answering for the server the same way', async () => {
    const { ServerError } = await import('@apollo/client/errors')
    const gateway = new ServerError('Response not successful: Received status code 504', {
      response: new Response('', { status: 504, headers: { 'content-type': 'text/html' } }),
      bodyText: '<html>Gateway Timeout</html>',
    })
    await loseTheAnswer({ name: 'New name' }, gateway)
    expect(screen.getByText('We could not confirm whether this was saved')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Reload record' })).toBeTruthy()
  })

  it('offers no reload for a save the server answered: a refusal and a fault say what they said', async () => {
    await loseTheAnswer({}, gql('name is already in use', { code: 'NAME_TAKEN', class: 'CONFLICT', request_id: 'req-9' }))
    expect(screen.getByRole('alert').textContent).toBe('name is already in use')
    expect(screen.queryByRole('button', { name: 'Reload record' })).toBeNull()
    expect(screen.queryByText('We could not confirm whether this was saved')).toBeNull()
  })
})
