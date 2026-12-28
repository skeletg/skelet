import { z } from 'zod'
import { dateRangeIssues, isoToLocalInput, localInputToISO, numberText, wholeNumber } from '@/shared/schemas/fields'
import type { SectionDiffEntry } from '@/shared/saving/saveRegistry'
import { changed, display, fieldDiff } from '@/shared/saving/diff'

// Promotion rule - THE field list (docs/conventions.md, "Record forms"): identity, the channel it runs on, lifecycle,
// creative, stacking, the condition and action rows, validity and limits, and the header locale's
// storefront copy. A row's `params` are shaped by its type's schema from the backend (SchemaForm), so
// they're opaque here and validated by the service. Codes are rows with their own actions

export type StopMode = 'NONE' | 'SAME_ACTION_TYPE' | 'ALL'

// What a rule with no channel is called, wherever a channel is named
export const ALL_CHANNELS = 'All channels'

const subrow = z
  .object({
    type: z.string().min(1, 'Pick a type, or remove the row').describe('Condition or action type, from the types the backend offers'),
    params: z.unknown().describe("The type's parameters, shaped by that type's schema"),
    paramsVersion: z.number().optional().describe('Version of the params shape'),
    sortOrder: z.number().optional().describe('Position among the rows'),
  })
  .describe('One condition or action of a promotion rule')

export type RuleRow = z.infer<typeof subrow>

const optionalCount = (what: string) =>
  numberText({ optional: true, int: true, min: 1 }).describe(`${what}, a whole number written as text - empty string for no limit`)
const HEX = /^#[0-9a-f]{6}$/i

export const ruleSchema = z
  .object({
    name: z.string().trim().min(1, 'Name is required').describe('Internal name of the rule'),
    slug: z.string().trim().min(1, 'Slug is required').describe('Stable identifier of the rule'),
    description: z.string().describe('Internal description - empty string for none'),
    publicLabel: z.string().describe('Label shoppers see in the cart when no translated label exists'),
    channelId: z.string().describe('ID of the channel the rule runs on - empty string for every channel'),
    requiresCode: z.boolean().describe("Apply only when the shopper enters one of the rule's codes"),
    isActive: z.boolean().describe('Whether the rule can apply'),
    priority: wholeNumber().describe('Evaluation order - lower runs first'),
    stopAfterApply: z
      .enum(['NONE', 'SAME_ACTION_TYPE', 'ALL'])
      .describe(
        'Once this rule fires: NONE lets every other rule fire too; SAME_ACTION_TYPE skips lower-priority rules with the same action; ALL skips every lower-priority rule',
      ),
    exclusivityGroup: z
      .string()
      .describe('Rules sharing a group are mutually exclusive, only one fires - empty string always stacks'),
    // Converted to ISO on the way out
    validFrom: z.string().describe('When the rule starts, as local time "YYYY-MM-DDTHH:mm" - empty string for no start'),
    validTo: z.string().describe('When the rule ends, as local time "YYYY-MM-DDTHH:mm", after validFrom - empty string for no end'),
    maxUses: optionalCount('Total redemptions allowed'),
    perCustomerLimit: optionalCount('Redemptions allowed per customer'),
    // The backend clears the reference on an empty string
    labelMediaId: z.string().describe('Media ID of the corner sticker on product listing cards - empty string for none'),
    bannerMediaId: z.string().describe('Media ID of the hero strip on the product detail page - empty string for none'),
    pillText: z
      .string()
      .max(40, 'Keep it short - 40 characters at most')
      .describe('Text of the coloured badge shown when there is no label image, at most 40 characters - empty string for no badge'),
    pillTextColor: z.string().regex(HEX, 'A #RRGGBB colour').describe('Badge text colour, as #RRGGBB'),
    pillBgColor: z.string().regex(HEX, 'A #RRGGBB colour').describe('Badge background colour, as #RRGGBB'),
    conditions: z.array(subrow).describe('Conditions that must all match for the rule to fire'),
    actions: z.array(subrow).describe('Actions run top to bottom when the rule fires'),
    // The three below are the edited locale's wording. Each falls down the locale ladder by itself when empty - the
    // locale's language, the channel's default, the install's - ending at the rule's own publicLabel and pillText
    contentLabel: z.string().describe('Storefront label in the edited locale, edit only - empty string to take the next locale down the ladder'),
    contentTerms: z.string().describe('Storefront terms text in the edited locale, edit only - empty string for none'),
    contentPillText: z
      .string()
      .max(40, 'Keep it short - 40 characters at most')
      .describe('Badge text in the edited locale, edit only, at most 40 characters - empty string to take the next locale down the ladder'),
  })
  .describe('A promotion rule: when it applies, what it does, how it stacks, and how it is shown')
  .superRefine((v, ctx) => {
    dateRangeIssues(v.validFrom, v.validTo, ['validTo'], ctx)
  })

export type RuleValues = z.infer<typeof ruleSchema>

// Which parameters are money amounts is in the type catalogs the backend sends, so the page builds the schema around
// what it loaded: a rule that must not be saved without a channel is refused on the channel field
export const ruleSchemaWith = (channelError: (v: RuleValues) => string | null) =>
  ruleSchema.superRefine((v, ctx) => {
    const message = channelError(v)
    if (message) ctx.addIssue({ code: 'custom', path: ['channelId'], message })
  })

export const RULE_LABELS: Record<keyof RuleValues, string> = {
  name: 'Name',
  slug: 'Slug',
  description: 'Description',
  publicLabel: 'Public label',
  channelId: 'Channel',
  requiresCode: 'Requires a code',
  isActive: 'Live',
  priority: 'Priority',
  stopAfterApply: 'When it fires',
  exclusivityGroup: 'Exclusivity group',
  validFrom: 'Valid from',
  validTo: 'Valid to',
  maxUses: 'Max uses',
  perCustomerLimit: 'Per-customer limit',
  labelMediaId: 'Label image',
  bannerMediaId: 'Banner image',
  pillText: 'Pill text',
  pillTextColor: 'Pill text colour',
  pillBgColor: 'Pill background',
  conditions: 'Conditions',
  actions: 'Actions',
  contentLabel: 'Storefront label',
  contentTerms: 'Terms',
  contentPillText: 'Storefront pill text',
}

type ExistingRule = {
  slug: string
  name: string
  description: string
  publicLabel: string
  channelId: string | null
  requiresCode: boolean
  priority: number
  stopAfterApply: StopMode
  exclusivityGroup: string
  validFrom: string | null
  validTo: string | null
  maxUses: number | null
  perCustomerLimit: number | null
  isActive: boolean
  labelMediaId: string | null
  bannerMediaId: string | null
  pillText: string
  pillTextColor: string
  pillBgColor: string
  contents: { locale: string; label: string; terms: string; pillText: string }[]
  conditions: { type: string; params: unknown; paramsVersion: number; sortOrder: number }[]
  actions: { type: string; params: unknown; paramsVersion: number; sortOrder: number }[]
}

const toRows = (rows: ExistingRule['conditions']): RuleRow[] =>
  rows.map((r) => ({ type: r.type, params: r.params ?? {}, paramsVersion: r.paramsVersion, sortOrder: r.sortOrder }))

// A stored rule reads its own channel; a new one starts on `newRuleChannelId` - the header's channel, '' for every channel
export function toRuleValues(rule: ExistingRule | undefined, locale: string, newRuleChannelId = ''): RuleValues {
  const content = rule?.contents.find((c) => c.locale === locale)
  return {
    name: rule?.name ?? '',
    slug: rule?.slug ?? '',
    description: rule?.description ?? '',
    publicLabel: rule?.publicLabel ?? '',
    channelId: rule ? (rule.channelId ?? '') : newRuleChannelId,
    requiresCode: rule?.requiresCode ?? true,
    isActive: rule?.isActive ?? true,
    priority: rule?.priority ?? 0,
    stopAfterApply: rule?.stopAfterApply ?? 'NONE',
    exclusivityGroup: rule?.exclusivityGroup ?? '',
    validFrom: isoToLocalInput(rule?.validFrom ?? null),
    validTo: isoToLocalInput(rule?.validTo ?? null),
    maxUses: rule?.maxUses?.toString() ?? '',
    perCustomerLimit: rule?.perCustomerLimit?.toString() ?? '',
    labelMediaId: rule?.labelMediaId ?? '',
    bannerMediaId: rule?.bannerMediaId ?? '',
    pillText: rule?.pillText ?? '',
    // Colour inputs need a valid #RRGGBB to draw a swatch - a sensible red/white pair until chosen
    pillTextColor: rule?.pillTextColor || '#ffffff',
    pillBgColor: rule?.pillBgColor || '#dc2626',
    conditions: toRows(rule?.conditions ?? []),
    actions: toRows(rule?.actions ?? []),
    contentLabel: content?.label ?? '',
    contentTerms: content?.terms ?? '',
    contentPillText: content?.pillText ?? '',
  }
}

const toRowInputs = (rows: RuleRow[]) => rows.map((r, i) => ({ type: r.type, params: r.params ?? {}, sortOrder: r.sortOrder ?? i }))

// The rule itself - create and update take the same fields
export function toRuleInput(v: RuleValues) {
  const pill = v.pillText.trim()
  return {
    slug: v.slug.trim(),
    name: v.name.trim(),
    description: v.description,
    publicLabel: v.publicLabel,
    // '' is every channel - on an update that is what clears the channel, where a null would leave it as it was
    channelId: v.channelId,
    requiresCode: v.requiresCode,
    priority: v.priority,
    stopAfterApply: v.stopAfterApply,
    exclusivityGroup: v.exclusivityGroup,
    validFrom: localInputToISO(v.validFrom),
    validTo: localInputToISO(v.validTo),
    maxUses: v.maxUses.trim() ? Number(v.maxUses) : null,
    perCustomerLimit: v.perCustomerLimit.trim() ? Number(v.perCustomerLimit) : null,
    isActive: v.isActive,
    labelMediaId: v.labelMediaId,
    bannerMediaId: v.bannerMediaId,
    // Empty text = no pill, and its colours then mean "the channel's default palette"
    pillText: pill,
    pillTextColor: pill ? v.pillTextColor : '',
    pillBgColor: pill ? v.pillBgColor : '',
    conditions: toRowInputs(v.conditions),
    actions: toRowInputs(v.actions),
  }
}

// An update reads a null date or cap as "leave it as it is", so one that is empty is removed by name. The form states
// the whole rule on every save - an empty field says "none", whether it was emptied now or was never set. The text
// decides, not the parsed value: a date that fails to parse is not a request to remove it
export function toRuleUpdateInput(id: string, v: RuleValues) {
  return {
    id,
    ...toRuleInput(v),
    clearValidFrom: v.validFrom.trim() === '',
    clearValidTo: v.validTo.trim() === '',
    clearMaxUses: v.maxUses.trim() === '',
    clearPerCustomerLimit: v.perCustomerLimit.trim() === '',
  }
}

// The header locale's wording - written when it changed and any of the three has text, since each falls down the ladder
// by itself: a pill text needs no label. The three go together, so an emptied one is removed and the others stay. With
// no text left at all nothing is written - taking the locale's wording away is the Remove translation action
export function contentChange(before: RuleValues, after: RuleValues) {
  const label = after.contentLabel.trim()
  const terms = after.contentTerms.trim()
  const pillText = after.contentPillText.trim()
  const changedCopy = label !== before.contentLabel.trim() || terms !== before.contentTerms.trim() || pillText !== before.contentPillText.trim()
  return changedCopy && (label || terms || pillText) ? { label, terms: terms || null, pillText } : null
}

const RULE_FIELDS: (keyof RuleValues)[] = [
  'name',
  'slug',
  'description',
  'publicLabel',
  'requiresCode',
  'isActive',
  'priority',
  'stopAfterApply',
  'exclusivityGroup',
  'validFrom',
  'validTo',
  'maxUses',
  'perCustomerLimit',
  'labelMediaId',
  'bannerMediaId',
  'pillText',
  'pillTextColor',
  'pillBgColor',
  'contentLabel',
  'contentTerms',
  'contentPillText',
]

// What an empty date or cap means, said in the review - "Valid to: 31 March → no end" in place of a blank
const WHEN_EMPTY: Partial<Record<keyof RuleValues, string>> = {
  validFrom: 'no start',
  validTo: 'no end',
  maxUses: 'unlimited',
  perCustomerLimit: 'unlimited',
}

// Rows read as their types in order - a params-only edit still shows, as the types plus "(edited)"
function rowsEntry(label: string, before: RuleRow[], after: RuleRow[]): SectionDiffEntry | null {
  if (JSON.stringify(before) === JSON.stringify(after)) return null
  const types = (rows: RuleRow[]) => rows.map((r) => r.type || '(new)').join(', ') || 'none'
  const b = types(before)
  const a = types(after)
  return changed(label, b, a === b ? `${a} (edited)` : a)
}

// A channel reads as its name in the review - the caller knows the names, an id is all the values hold
export function ruleDiff(
  original: RuleValues,
  draft: RuleValues,
  channelName: (id: string) => string = (id) => id || ALL_CHANNELS,
): SectionDiffEntry[] {
  const move = changed(RULE_LABELS.channelId, channelName(original.channelId), channelName(draft.channelId))
  return [
    ...(original.channelId !== draft.channelId && move ? [move] : []),
    ...fieldDiff(
      original,
      draft,
      RULE_FIELDS.map((k) => ({ label: RULE_LABELS[k], value: (v: RuleValues) => v[k], format: (v: unknown) => display(v) || (WHEN_EMPTY[k] ?? '') })),
    ),
    ...[rowsEntry(RULE_LABELS.conditions, original.conditions, draft.conditions), rowsEntry(RULE_LABELS.actions, original.actions, draft.actions)].filter(
      (e) => e !== null,
    ),
  ]
}
