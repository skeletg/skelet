import { describe, expect, it } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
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

  it('says the server could not be reached when the request never left', async () => {
    const { notice } = await applyOnce(new TypeError('Failed to fetch'))
    expect(notice.getAttribute('data-error-kind')).toBe('unreachable')
    expect(notice.textContent).toContain('could not be reached')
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
