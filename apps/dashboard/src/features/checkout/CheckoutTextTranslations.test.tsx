import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { SLOW, globalScope, renderDialog } from '@/test/page-harness'
import type { ConfigScopeContextValue } from '@/lib/config-scope'
import { PaymentMethodTranslationsDocument, SavePaymentMethodTranslationsDocument, ShippingMethodTranslationsDocument } from './CheckoutText.gql'
import { CheckoutTextTranslations } from './CheckoutTextTranslations'

const channel = (locales: string[]) => ({ id: 'ch1', name: 'EU', defaultLocale: 'en', locales: locales.map((code) => ({ code })), isActive: true })
const scope = (locales: string[]): ConfigScopeContextValue => ({ ...globalScope, channels: [channel(locales)] })

const stored = { __typename: 'CheckoutTextTranslation' as const, locale: 'de', name: 'Nachnahme', detail: '' }

describe('checkout text translations', () => {
  it('offers nothing on a channel that sells in one language', () => {
    renderDialog(
      <CheckoutTextTranslations subject={{ kind: 'shippingMethod', methodId: 'm1' }} channelId="ch1" title="Standard" base={{ name: 'Standard' }} canManage />,
      [],
      scope(['en']),
    )
    expect(screen.queryByRole('button', { name: /Translations/ })).toBeNull()
  })

  it('saves the whole set - an edited row, an added language', async () => {
    const onSave = vi.fn()
    renderDialog(
      <CheckoutTextTranslations
        subject={{ kind: 'paymentMethod', channelId: 'ch1', providerSlug: 'cod' }}
        channelId="ch1"
        title="Cash on delivery"
        base={{ name: 'Cash on delivery' }}
        detailLabel="Payment instructions"
        multilineDetail
        canManage
      />,
      [
        {
          request: { query: PaymentMethodTranslationsDocument, variables: { channelId: 'ch1', providerSlug: 'cod' } },
          result: { data: { paymentMethodTranslations: [stored] } },
        },
        {
          request: {
            query: SavePaymentMethodTranslationsDocument,
            variables: (vars: { translations: unknown }) => {
              onSave(vars.translations)
              return true
            },
          },
          result: { data: { savePaymentMethodTranslations: [stored] } },
        },
      ],
      scope(['en', 'de', 'fr']),
    )
    fireEvent.click(screen.getByRole('button', { name: /Translations/ }))
    // The stored German row, with the original as the hint of what an empty field shows
    const name = await screen.findByDisplayValue('Nachnahme')
    expect(name.getAttribute('placeholder')).toBe('Cash on delivery')
    fireEvent.change(screen.getAllByLabelText('Payment instructions')[0], { target: { value: 'Bitte passend bereithalten.' } })

    // The default language is the original, so only fr is left to add
    fireEvent.click(screen.getByRole('button', { name: /Add translation/ }))
    fireEvent.change(screen.getAllByLabelText('Name')[1], { target: { value: ' Paiement à la livraison ' } })
    expect(screen.queryByRole('button', { name: /Add translation/ })).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Save translations' }))
    await vi.waitFor(
      () =>
        expect(onSave).toHaveBeenCalledWith([
          { locale: 'de', name: 'Nachnahme', detail: 'Bitte passend bereithalten.' },
          { locale: 'fr', name: 'Paiement à la livraison', detail: '' },
        ]),
      SLOW,
    )
  })

  it('refuses an empty translation instead of saving it', async () => {
    const onSave = vi.fn()
    renderDialog(
      <CheckoutTextTranslations subject={{ kind: 'shippingMethod', methodId: 'm1' }} channelId="ch1" title="Standard" base={{ name: 'Standard' }} canManage />,
      [{ request: { query: ShippingMethodTranslationsDocument, variables: { methodId: 'm1' } }, result: { data: { shippingMethodTranslations: [] } } }],
      scope(['en', 'de']),
    )
    fireEvent.click(screen.getByRole('button', { name: /Translations/ }))
    fireEvent.click(await screen.findByRole('button', { name: /Add translation/ }))
    // A shipping method has a name and nothing else to translate
    expect(screen.queryByLabelText('Payment instructions')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Save translations' }))
    expect(await screen.findByText(/The de translation is empty/)).toBeTruthy()
    expect(onSave).not.toHaveBeenCalled()
  })
})
