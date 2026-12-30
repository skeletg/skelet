import { useMemo, useState } from 'react'
import { useMutation, useQuery } from '@apollo/client/react'
import { ArrowDownIcon, ArrowUpIcon, PlusIcon, TrashIcon } from 'lucide-react'

import {
  DetailPageBody,
  DetailPageHeader,
  DetailPageLayout,
  DetailPageSection,
} from '@/components/layout/detail-page'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { LoadingState } from '@/components/ui/loading-state'
import { useConfigScope } from '@/lib/config-scope'
import { ChannelRequired } from '@/shared/analytics/ChannelRequired'
import { usePermissions } from '@/shared/auth/usePermissions'
import { LoadError } from '@/shared/errors/LoadError'
import { SaveConfirmDialog } from '@/shared/saving/SaveConfirmDialog'
import { useSaveRegistry, useSaveSection } from '@/shared/saving/saveRegistry'
import { CompanyReviewAspectsDocument, SaveCompanyReviewAspectsDocument } from './CompanyReviews.gql'
import {
  MAX_ACTIVE_ASPECTS,
  MAX_ASPECT_LABEL,
  aspectIssues,
  aspectName,
  aspectsDiff,
  hasAspectIssues,
  toAspectDrafts,
  toAspectInputs,
  type AspectDraft,
} from './schemas/aspects'

const BACK = '/reviews/company'
const TITLE = 'Company review aspects'

// What a channel's buyers rate beside the overall score. Aspects are a channel's own, so with every channel in view
// the page asks for one. Every edit - a label, required, retired, the order, a row added or removed - stages here
// and goes out together through the header's Save, as one call that makes the channel's list exactly this one
export function CompanyReviewAspects() {
  const { selectedChannel, isChannel } = useConfigScope()
  if (!isChannel || !selectedChannel) {
    return (
      <DetailPageLayout>
        <DetailPageHeader backTo={BACK} backLabel="Back to company reviews" title={TITLE} />
        <DetailPageBody>
          <DetailPageSection>
            <ChannelRequired what="Company review aspects" />
          </DetailPageSection>
        </DetailPageBody>
      </DetailPageLayout>
    )
  }
  // Keyed by the channel: another channel's aspects are another list, and nothing staged for one applies to it
  return <AspectsEditor key={selectedChannel.id} channel={selectedChannel} />
}

type Channel = { id: string; name: string; defaultLocale: string; locales: { code: string }[] }

function AspectsEditor({ channel }: { channel: Channel }) {
  const { has } = usePermissions()
  const canManage = has('reviews.manage')
  const defaultLocale = channel.defaultLocale.toLowerCase()
  // The default language first: it is the one every aspect needs
  const locales = useMemo(
    () => [defaultLocale, ...channel.locales.map((l) => l.code.toLowerCase()).filter((code) => code !== defaultLocale)],
    [channel.locales, defaultLocale],
  )

  const { data, loading, error, refetch } = useQuery(CompanyReviewAspectsDocument, {
    variables: { channelId: channel.id },
    fetchPolicy: 'cache-and-network',
  })
  const stored = useMemo(() => toAspectDrafts(data?.companyReviewAspects ?? []), [data])
  // The mutation answers with the list as it now stands, which becomes what the query holds
  const [saveAspects] = useMutation(SaveCompanyReviewAspectsDocument, {
    update(cache, { data: saved }) {
      if (!saved) return
      cache.writeQuery({ query: CompanyReviewAspectsDocument, variables: { channelId: channel.id }, data: { companyReviewAspects: saved.saveCompanyReviewAspects } })
    },
  })

  // Null follows what is stored; an edit copies it. A refetch therefore never wipes staged work
  const [draft, setDraft] = useState<AspectDraft[] | null>(null)
  const [added, setAdded] = useState(0)
  const rows = draft ?? stored
  const edit = (fn: (rows: AspectDraft[]) => AspectDraft[]) => setDraft((prev) => fn(prev ?? stored))
  const patch = (key: string, change: Partial<AspectDraft>) => edit((list) => list.map((a) => (a.key === key ? { ...a, ...change } : a)))
  const move = (index: number, by: -1 | 1) =>
    edit((list) => {
      const next = [...list]
      const [row] = next.splice(index, 1)
      next.splice(index + by, 0, row)
      return next
    })
  const add = () => {
    setAdded((n) => n + 1)
    edit((list) => [...list, { key: `new-${added + 1}`, id: null, labels: {}, isRequired: false, retired: false, ratingCount: 0 }])
  }

  const active = rows.filter((a) => !a.retired).length
  const issues = aspectIssues({ defaultLocale, aspects: rows })
  const invalid = hasAspectIssues(issues)

  const registry = useSaveRegistry(TITLE)
  const [confirming, setConfirming] = useState(false)
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<unknown>(null) // the error as it was thrown - the save dialog's ErrorNotice reads it
  useSaveSection(
    {
      id: 'aspects',
      title: 'Aspects',
      diff: draft ? aspectsDiff(stored, draft, defaultLocale) : [],
      save: async () => {
        await saveAspects({ variables: { channelId: channel.id, aspects: toAspectInputs(rows) } })
        setDraft(null)
      },
    },
    registry.contextValue,
  )

  async function onConfirm() {
    setSaving(true)
    setSaveError(null)
    try {
      await registry.saveAll()
      setConfirming(false)
    } catch (e) {
      // The server's own words: an aspect that has ratings can't be removed, a channel the admin doesn't manage
      setSaveError(e ?? new Error(''))
    } finally {
      setSaving(false)
    }
  }

  return (
    <DetailPageLayout>
      <DetailPageHeader
        backTo={BACK}
        backLabel="Back to company reviews"
        title={TITLE}
        meta={<span>What buyers on {channel.name} rate beside the overall score.</span>}
        actions={
          canManage ? (
            <>
              {registry.isDirty ? (
                <Button type="button" size="sm" variant="outline" disabled={saving} onClick={() => setDraft(null)}>
                  Discard changes
                </Button>
              ) : null}
              <Button type="button" size="sm" disabled={!registry.isDirty || saving || invalid} onClick={() => setConfirming(true)}>
                Save
              </Button>
            </>
          ) : null
        }
      />
      <DetailPageBody>
        <DetailPageSection
          title="Aspects"
          description={`Asked in this order on the review form, each rated 1 to 5. Up to ${MAX_ACTIVE_ASPECTS} at once - ${active} now. A retired aspect is no longer asked and is left out of the averages; its ratings are kept.`}
        >
          {error && !data ? (
            <LoadError title="Couldn't load the aspects" error={error} onRetry={() => void refetch()} retrying={loading} />
          ) : loading && !data ? (
            <LoadingState />
          ) : (
            <div className="grid gap-3">
              {issues.list ? (
                <Alert variant="destructive">
                  <AlertTitle>Too many aspects</AlertTitle>
                  <AlertDescription>{issues.list}</AlertDescription>
                </Alert>
              ) : null}
              {rows.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  No aspects yet - buyers give the overall rating only.{canManage ? ' Add one below.' : ''}
                </p>
              ) : (
                <ol className="divide-y rounded-md border">
                  {rows.map((a, i) => {
                    const name = aspectName(a, defaultLocale)
                    const others = Object.entries(a.labels).filter(([locale, label]) => !locales.includes(locale) && label.trim())
                    return (
                      <li key={a.key} className="grid gap-3 p-3" data-testid="aspect-row" aria-label={name}>
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="w-5 text-sm tabular-nums text-muted-foreground">{i + 1}</span>
                          {canManage ? (
                            <>
                              <Button type="button" size="icon-sm" variant="ghost" aria-label={`Move ${name} up`} disabled={i === 0} onClick={() => move(i, -1)}>
                                <ArrowUpIcon className="size-4" />
                              </Button>
                              <Button type="button" size="icon-sm" variant="ghost" aria-label={`Move ${name} down`} disabled={i === rows.length - 1} onClick={() => move(i, 1)}>
                                <ArrowDownIcon className="size-4" />
                              </Button>
                            </>
                          ) : null}
                          {a.id === null ? <Badge variant="secondary">New</Badge> : null}
                          {a.retired ? <Badge variant="outline">Retired</Badge> : null}
                          {a.ratingCount > 0 ? (
                            <span className="text-xs text-muted-foreground">
                              Rated {a.ratingCount} {a.ratingCount === 1 ? 'time' : 'times'}
                            </span>
                          ) : null}
                          <div className="ml-auto flex flex-wrap items-center gap-3">
                            <label className="flex items-center gap-2 text-sm">
                              <Checkbox
                                checked={a.isRequired}
                                disabled={!canManage}
                                onCheckedChange={(checked) => patch(a.key, { isRequired: checked === true })}
                                aria-label={`${name} is required`}
                              />
                              Required
                            </label>
                            {canManage ? (
                              <Button type="button" size="sm" variant="outline" onClick={() => patch(a.key, { retired: !a.retired })}>
                                {a.retired ? 'Restore' : 'Retire'}
                              </Button>
                            ) : null}
                            {canManage && a.ratingCount === 0 ? (
                              <Button
                                type="button"
                                size="icon-sm"
                                variant="ghost"
                                className="text-muted-foreground hover:text-destructive"
                                aria-label={`Remove ${name}`}
                                onClick={() => edit((list) => list.filter((row) => row.key !== a.key))}
                              >
                                <TrashIcon className="size-4" />
                              </Button>
                            ) : null}
                          </div>
                        </div>
                        <div className="grid gap-3 sm:grid-cols-2">
                          {locales.map((locale) => {
                            const issue = issues.labels[a.key]?.[locale]
                            const label = `Label in ${locale}${locale === defaultLocale ? ' (default)' : ''}`
                            return (
                              <div key={locale} className="grid gap-1">
                                <span className="text-xs text-muted-foreground">{label}</span>
                                <Input
                                  aria-label={`${name}: ${label}`}
                                  aria-invalid={issue ? true : undefined}
                                  value={a.labels[locale] ?? ''}
                                  disabled={!canManage}
                                  maxLength={MAX_ASPECT_LABEL * 2}
                                  placeholder={locale === defaultLocale ? 'e.g. Delivery' : `Shown in ${defaultLocale} when left blank`}
                                  onChange={(e) => patch(a.key, { labels: { ...a.labels, [locale]: e.target.value } })}
                                />
                                {issue ? <span className="text-xs text-destructive">{issue}</span> : null}
                              </div>
                            )
                          })}
                        </div>
                        {a.ratingCount > 0 && canManage ? (
                          <p className="text-xs text-muted-foreground">It has ratings, so it can be retired but not removed.</p>
                        ) : null}
                        {others.length > 0 ? (
                          <p className="text-xs text-muted-foreground">
                            Also labelled in a language this channel no longer sells in, kept as it is: {others.map(([locale, label]) => `${locale}: ${label}`).join(', ')}
                          </p>
                        ) : null}
                      </li>
                    )
                  })}
                </ol>
              )}
              {canManage ? (
                <div className="flex flex-wrap items-center gap-3">
                  <Button type="button" size="sm" variant="outline" disabled={active >= MAX_ACTIVE_ASPECTS} onClick={add}>
                    <PlusIcon className="size-4" /> Add aspect
                  </Button>
                  {active >= MAX_ACTIVE_ASPECTS ? (
                    <span className="text-xs text-muted-foreground">{MAX_ACTIVE_ASPECTS} are asked already - retire or remove one first.</span>
                  ) : null}
                </div>
              ) : null}
            </div>
          )}
        </DetailPageSection>
      </DetailPageBody>

      <SaveConfirmDialog
        open={confirming}
        scopeLabel={channel.name}
        sections={registry.dirtySections}
        saving={saving}
        error={saveError}
        onCancel={() => setConfirming(false)}
        onConfirm={() => void onConfirm()}
      />
    </DetailPageLayout>
  )
}
