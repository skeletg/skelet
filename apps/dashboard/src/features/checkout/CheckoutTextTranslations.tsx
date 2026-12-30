import { useState } from 'react'
import { useMutation, useQuery } from '@apollo/client/react'
import { useStore } from '@tanstack/react-form'
import { LanguagesIcon, PlusIcon, Trash2Icon } from 'lucide-react'
import { z } from 'zod'
import { FormDialog } from '@/components/form/FormDialog'
import { FormDialogBody } from '@/components/form/FormDialogBody'
import { useDialogForm } from '@/components/form/useDialogForm'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { LoadingState } from '@/components/ui/loading-state'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { useConfigScope } from '@/lib/config-scope'
import {
  DeliveryOptionTranslationsDocument,
  PaymentMethodTranslationsDocument,
  SaveDeliveryOptionTranslationsDocument,
  SavePaymentMethodTranslationsDocument,
  SaveShippingMethodTranslationsDocument,
  ShippingMethodTranslationsDocument,
  type CheckoutTextFieldsFragment,
} from './CheckoutText.gql'
import { errorText } from '@/shared/errors/errorText'

// What a translation words - the three things a merchant names at checkout
export type CheckoutTextSubject =
  | { kind: 'deliveryOption'; optionId: string }
  | { kind: 'shippingMethod'; methodId: string }
  | { kind: 'paymentMethod'; channelId: string; providerSlug: string }

const schema = z.object({
  rows: z.array(z.object({ locale: z.string(), name: z.string(), detail: z.string() })),
})
type Values = z.infer<typeof schema>

// The button that opens a name's translations - a CRUD dialog with its own Save, which the convention allows.
// Shoppers in a locale with no translation read the name on the option, method or payment method itself
export function CheckoutTextTranslations({
  subject,
  channelId,
  title,
  base,
  detailLabel,
  multilineDetail = false,
  canManage,
  unavailable,
}: {
  subject: CheckoutTextSubject
  /** The channel the subject belongs to - its locales are the ones that can be translated into */
  channelId: string
  /** What is being translated, for the dialog title */
  title: string
  /** The wording an untranslated locale shows - the placeholders */
  base: { name: string; detail?: string }
  /** The second field's label - leave out for a subject that only has a name */
  detailLabel?: string
  multilineDetail?: boolean
  canManage: boolean
  /** Why it can't be translated yet - an option that isn't saved has nothing for a translation to hang off */
  unavailable?: string
}) {
  const { channels } = useConfigScope()
  const channel = channels.find((c) => c.id === channelId)
  const locales = (channel?.locales ?? []).map((l) => l.code).filter((code) => code !== channel?.defaultLocale)
  // One language on the channel: nothing to translate into, so no button to wonder about
  if (locales.length === 0) return null
  return (
    <FormDialog
      className="max-h-[85vh] sm:max-w-xl"
      trigger={
        <Button type="button" variant="outline" size="sm" disabled={!!unavailable} title={unavailable}>
          <LanguagesIcon className="size-4" /> Translations
        </Button>
      }
    >
      {(close) => (
        <Translations
          subject={subject}
          locales={locales}
          title={title}
          base={base}
          detailLabel={detailLabel}
          multilineDetail={multilineDetail}
          canManage={canManage}
          close={close}
        />
      )}
    </FormDialog>
  )
}

// One hook per subject kind keeps every query and mutation typed - only the subject's own runs
function useTranslations(subject: CheckoutTextSubject) {
  const fetchPolicy = 'network-only' as const
  const option = useQuery(DeliveryOptionTranslationsDocument, {
    variables: { optionId: subject.kind === 'deliveryOption' ? subject.optionId : '' },
    skip: subject.kind !== 'deliveryOption',
    fetchPolicy,
  })
  const method = useQuery(ShippingMethodTranslationsDocument, {
    variables: { methodId: subject.kind === 'shippingMethod' ? subject.methodId : '' },
    skip: subject.kind !== 'shippingMethod',
    fetchPolicy,
  })
  const payment = useQuery(PaymentMethodTranslationsDocument, {
    variables: subject.kind === 'paymentMethod' ? { channelId: subject.channelId, providerSlug: subject.providerSlug } : { channelId: '', providerSlug: '' },
    skip: subject.kind !== 'paymentMethod',
    fetchPolicy,
  })
  const [saveOption] = useMutation(SaveDeliveryOptionTranslationsDocument)
  const [saveMethod] = useMutation(SaveShippingMethodTranslationsDocument)
  const [savePayment] = useMutation(SavePaymentMethodTranslationsDocument)

  const result = subject.kind === 'deliveryOption' ? option : subject.kind === 'shippingMethod' ? method : payment
  const stored: CheckoutTextFieldsFragment[] | undefined =
    option.data?.deliveryOptionTranslations ?? method.data?.shippingMethodTranslations ?? payment.data?.paymentMethodTranslations

  async function save(translations: { locale: string; name: string; detail: string }[]) {
    if (subject.kind === 'deliveryOption') await saveOption({ variables: { optionId: subject.optionId, translations } })
    else if (subject.kind === 'shippingMethod') await saveMethod({ variables: { methodId: subject.methodId, translations } })
    else await savePayment({ variables: { channelId: subject.channelId, providerSlug: subject.providerSlug, translations } })
  }
  return { stored, loading: result.loading, error: result.error, save }
}

function Translations({
  subject,
  locales,
  title,
  base,
  detailLabel,
  multilineDetail,
  canManage,
  close,
}: {
  subject: CheckoutTextSubject
  locales: string[]
  title: string
  base: { name: string; detail?: string }
  detailLabel?: string
  multilineDetail: boolean
  canManage: boolean
  close: () => void
}) {
  const { stored, loading, error, save } = useTranslations(subject)
  if (error) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {errorText(error)}
      </p>
    )
  }
  if (!stored || loading) return <LoadingState label="Loading translations…" />
  return (
    <TranslationsForm
      stored={stored}
      locales={locales}
      title={title}
      base={base}
      detailLabel={detailLabel}
      multilineDetail={multilineDetail}
      canManage={canManage}
      save={save}
      close={close}
    />
  )
}

// Mounted once the stored rows are in, so the form's baseline is what the server has
function TranslationsForm({
  stored,
  locales,
  title,
  base,
  detailLabel,
  multilineDetail,
  canManage,
  save,
  close,
}: {
  stored: CheckoutTextFieldsFragment[]
  locales: string[]
  title: string
  base: { name: string; detail?: string }
  detailLabel?: string
  multilineDetail: boolean
  canManage: boolean
  save: (translations: { locale: string; name: string; detail: string }[]) => Promise<void>
  close: () => void
}) {
  const [baseline] = useState<Values>(() => ({ rows: stored.map((t) => ({ locale: t.locale, name: t.name, detail: t.detail })) }))
  const dialog = useDialogForm({
    baseline,
    schema,
    submit: async (values) => {
      const rows = values.rows.map((r) => ({ locale: r.locale, name: r.name.trim(), detail: r.detail.trim() }))
      const empty = rows.find((r) => !r.name && !r.detail)
      if (empty) throw new Error(`The ${empty.locale} translation is empty - fill it in or remove it.`)
      await save(rows)
    },
    onSaved: close,
  })
  const { form } = dialog
  const rows = useStore(form.store, (s) => s.values.rows)
  const remaining = locales.filter((code) => !rows.some((r) => r.locale === code))
  const [adding, setAdding] = useState(remaining[0] ?? '')
  const next = remaining.includes(adding) ? adding : (remaining[0] ?? '')
  const patch = (locale: string, p: Partial<Values['rows'][number]>) =>
    form.setFieldValue('rows', (prev) => prev.map((r) => (r.locale === locale ? { ...r, ...p } : r)))

  return (
    <FormDialogBody
      dialog={dialog}
      title={`Translations · ${title}`}
      description="Shoppers browsing in one of these languages read this wording at checkout, and their order keeps it. A field left empty uses the original."
      submitLabel="Save translations"
      onCancel={close}
      canSubmit={canManage}
      scrollable
    >
      <fieldset disabled={!canManage} className="grid gap-3">
        {rows.length === 0 && <p className="text-sm text-muted-foreground">No translations yet - every language reads "{base.name}".</p>}
        {rows.map((row) => (
          <div key={row.locale} className="grid gap-2 rounded-md border p-3">
            <div className="flex items-center justify-between gap-2">
              <span className="font-mono text-xs text-muted-foreground">{row.locale}</span>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="size-7 text-destructive"
                aria-label={`Remove ${row.locale} translation`}
                onClick={() => form.setFieldValue('rows', (prev) => prev.filter((r) => r.locale !== row.locale))}
              >
                <Trash2Icon className="size-3.5" />
              </Button>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor={`text-name-${row.locale}`}>Name</Label>
              <Input id={`text-name-${row.locale}`} value={row.name} placeholder={base.name} onChange={(e) => patch(row.locale, { name: e.target.value })} />
            </div>
            {detailLabel && (
              <div className="grid gap-1.5">
                <Label htmlFor={`text-detail-${row.locale}`}>{detailLabel}</Label>
                {multilineDetail ? (
                  <Textarea id={`text-detail-${row.locale}`} rows={3} value={row.detail} placeholder={base.detail} onChange={(e) => patch(row.locale, { detail: e.target.value })} />
                ) : (
                  <Input id={`text-detail-${row.locale}`} value={row.detail} placeholder={base.detail} onChange={(e) => patch(row.locale, { detail: e.target.value })} />
                )}
              </div>
            )}
          </div>
        ))}
        {remaining.length > 0 && (
          <div className="flex items-center gap-2">
            <Select value={next} onValueChange={setAdding}>
              <SelectTrigger className="w-32" aria-label="Language to translate into">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {remaining.map((code) => (
                  <SelectItem key={code} value={code}>
                    {code}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Button type="button" variant="outline" size="sm" onClick={() => form.setFieldValue('rows', (prev) => [...prev, { locale: next, name: '', detail: '' }])}>
              <PlusIcon className="size-4" /> Add translation
            </Button>
          </div>
        )}
      </fieldset>
    </FormDialogBody>
  )
}
