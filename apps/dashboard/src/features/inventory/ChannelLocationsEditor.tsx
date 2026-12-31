import { useMemo, useState } from 'react'
import { useMutation, useQuery } from '@apollo/client/react'
import { useStore } from '@tanstack/react-form'
import { ArrowDownIcon, ArrowUpIcon, PlusIcon, Trash2Icon } from 'lucide-react'
import { useAppForm } from '@/components/form/form'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DetailPageSection } from '@/components/layout/detail-page'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { AutocompletePicker } from '@/features/promotions/widgets/AutocompletePicker'
import { usePermissions } from '@/shared/auth/usePermissions'
import { ErrorNotice } from '@/shared/errors/ErrorNotice'
import { LoadError } from '@/shared/errors/LoadError'
import { useFormSection } from '@/shared/saving/useFormSection'
import { FlatModeDormancyBanner } from './FlatModeDormancyBanner'
import {
  ChannelWithLocationsDocument,
  InventoryLocationsDocument,
  SetChannelLocationsDocument,
  type ChannelWithLocationsQuery,
} from './Inventory.gql'
import {
  channelLocationsDiff,
  channelLocationsSchema,
  toChannelLocationsValues,
  toLocationAssignments,
} from './schemas/channelLocations'

const DESCRIPTION =
  'Locations whose stock is salable on this channel, in allocation order (top first). Stock at unassigned locations is invisible to this channel, and an inactive location sells nothing until it is switched back on. Apply edits via the header Save button.'

// The locations one channel sells from, in allocation order. setChannelLocations REPLACES the channel's whole list, so
// nothing here may build a list to send before the channel's own has been read: the form below exists only once the
// read has answered, and a read that failed or was refused shows that instead of an empty list with an Add beside it.
// Edits are staged and applied through the SettingsPage header Save + SaveConfirmDialog (docs/conventions.md)
export function ChannelLocationsEditor({ channelId }: { channelId: string }) {
  const channelQuery = useQuery(ChannelWithLocationsDocument, {
    variables: { id: channelId },
    notifyOnNetworkStatusChange: true,
  })
  const channel = channelQuery.data?.channel

  // An error wins over data still in the cache - a list that could not be re-read is not one to edit
  if (channelQuery.error || (!channel && !channelQuery.loading)) {
    return (
      <DetailPageSection>
        <LoadError
          title="Couldn't load the channel's locations"
          error={channelQuery.error ?? 'Channel not found.'}
          onRetry={() => void channelQuery.refetch()}
          retrying={channelQuery.loading}
        />
      </DetailPageSection>
    )
  }

  if (!channel) {
    return (
      <DetailPageSection description="Loading the channel's locations…">
        <div />
      </DetailPageSection>
    )
  }

  // Keyed on the channel - switching channel in the header scope picker starts a fresh form, with no staged change,
  // pick or refusal carried over
  return <ChannelLocationsForm key={channel.id} channel={channel} />
}

type Channel = NonNullable<ChannelWithLocationsQuery['channel']>
type Known = { name: string; slug: string; isActive: boolean }

function ChannelLocationsForm({ channel }: { channel: Channel }) {
  const permissions = usePermissions()
  const canManage = permissions.canAccessChannelScope('inventory.manage', channel.id)

  // Every location, for the picker and for the name of one staged but not yet saved - not read by someone who can't add
  const locationsQuery = useQuery(InventoryLocationsDocument, { skip: !canManage, notifyOnNetworkStatusChange: true })
  const allLocations = locationsQuery.data?.inventoryLocations

  const [setChannelLocations] = useMutation(SetChannelLocationsDocument, {
    refetchQueries: [{ query: ChannelWithLocationsDocument, variables: { id: channel.id } }],
  })
  const [picking, setPicking] = useState('')

  const baseline = useMemo(() => toChannelLocationsValues(channel), [channel])
  const form = useAppForm({
    defaultValues: baseline,
    validators: { onChange: channelLocationsSchema },
    onSubmit: async ({ value }) => {
      // One write carrying the whole list. A refusal throws, so the change stays staged and the dialog says why
      await setChannelLocations({ variables: { channelId: channel.id, assignments: toLocationAssignments(value) } })
      form.reset(value)
    },
  })

  const known = useMemo(() => {
    const byId = new Map<string, Known>()
    for (const l of allLocations ?? []) byId.set(l.id, l)
    // The channel's own read last: it is the one this pane is guaranteed to have
    for (const entry of channel.inventoryLocations) byId.set(entry.location.id, entry.location)
    return byId
  }, [allLocations, channel])

  useFormSection({
    id: 'channel-locations',
    title: 'Inventory locations',
    form,
    baseline,
    diff: channelLocationsDiff((id) => known.get(id)?.name ?? id),
  })

  const locationIds = useStore(form.store, (s) => s.values.locationIds)
  const stage = (next: string[]) => form.setFieldValue('locationIds', next)

  function move(index: number, by: -1 | 1) {
    const target = index + by
    if (target < 0 || target >= locationIds.length) return
    const next = [...locationIds]
    ;[next[index], next[target]] = [next[target], next[index]]
    stage(next)
  }

  function add() {
    if (!picking || locationIds.includes(picking)) return
    stage([...locationIds, picking]) // an added location goes last
    setPicking('')
  }

  const unassigned = (allLocations ?? []).filter((l) => !locationIds.includes(l.id))

  return (
    <DetailPageSection description={DESCRIPTION}>
      <FlatModeDormancyBanner />

      {locationIds.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          No locations assigned. Stock won't be reserved on this channel until at least one location is assigned.
        </p>
      ) : (
        <div className="rounded-md border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="w-16">Order</TableHead>
                <TableHead>Location</TableHead>
                <TableHead className="w-24">Status</TableHead>
                {canManage && <TableHead className="w-24" />}
              </TableRow>
            </TableHeader>
            <TableBody>
              {locationIds.map((id, index) => {
                const location = known.get(id)
                const name = location?.name ?? id
                return (
                  <TableRow key={id}>
                    <TableCell className="font-mono text-xs">{index + 1}</TableCell>
                    <TableCell>
                      <span className="font-medium">{name}</span>
                      {location && <code className="ml-2 text-xs text-muted-foreground">{location.slug}</code>}
                    </TableCell>
                    <TableCell>
                      {!location ? null : location.isActive ? (
                        <Badge variant="secondary">Active</Badge>
                      ) : (
                        <Badge variant="outline" className="text-muted-foreground">
                          Inactive
                        </Badge>
                      )}
                    </TableCell>
                    {canManage && (
                      <TableCell>
                        <div className="flex gap-1">
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon"
                            className="size-7"
                            disabled={index === 0}
                            onClick={() => move(index, -1)}
                            aria-label={`Move ${name} up`}
                          >
                            <ArrowUpIcon className="size-3.5" />
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon"
                            className="size-7"
                            disabled={index === locationIds.length - 1}
                            onClick={() => move(index, 1)}
                            aria-label={`Move ${name} down`}
                          >
                            <ArrowDownIcon className="size-3.5" />
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon"
                            className="size-7 text-destructive hover:bg-destructive/10 hover:text-destructive"
                            onClick={() => stage(locationIds.filter((other) => other !== id))}
                            aria-label={`Remove ${name}`}
                          >
                            <Trash2Icon className="size-3.5" />
                          </Button>
                        </div>
                      </TableCell>
                    )}
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        </div>
      )}

      {!canManage ? (
        <Alert>
          <AlertTitle>Read-only</AlertTitle>
          <AlertDescription>You don't have inventory.manage on this channel.</AlertDescription>
        </Alert>
      ) : locationsQuery.error ? (
        // The list above is the channel's own read and stays; only adding needs every location
        <div className="grid gap-2">
          <ErrorNotice error={locationsQuery.error} title="Couldn't load the locations to add" />
          <div>
            <Button type="button" variant="outline" size="sm" disabled={locationsQuery.loading} onClick={() => void locationsQuery.refetch()}>
              Retry
            </Button>
          </div>
        </div>
      ) : !allLocations ? (
        <p className="text-xs text-muted-foreground">Loading locations…</p>
      ) : unassigned.length > 0 ? (
        <div className="flex items-end gap-2">
          <div className="grid grow gap-1.5">
            <AutocompletePicker
              options={unassigned.map((l) => ({ value: l.id, label: l.name, hint: l.slug }))}
              value={picking}
              onChange={(v) => setPicking(v as string)}
              placeholder="Pick a location to add…"
              emptyMessage="No matching location."
            />
          </div>
          <Button type="button" onClick={add} disabled={!picking}>
            <PlusIcon className="size-4" />
            Add
          </Button>
        </div>
      ) : null}
    </DetailPageSection>
  )
}
