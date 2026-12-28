import type { JSONSchema } from './SchemaForm'

// Which parameters of a rule are money amounts - the dashboard's copy of the backend's promotion.HoldsMoney, over the same
// schemas the backend publishes. A type marks an amount with "x-widget": "money", and with "x-money-when" when it is one
// only while its siblings say so (core.bogo's value is cents when get_kind is "fixed", basis points otherwise). An amount is
// in one currency, so a rule holding one has to belong to a channel: the form says so before the backend refuses the save

export const AMOUNT_NEEDS_CHANNEL = 'A rule with a money amount needs a channel - an amount is in one currency'

const NESTED_CONDITION = 'nested-condition'

type TypeSchema = { slug: string; paramsSchema?: unknown }
export type MoneyTypes = { conditions: TypeSchema[]; actions: TypeSchema[] }
type Row = { type: string; params?: unknown }

const isRecord = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v)

// Whether two JSON values say the same thing, whatever their key order
function sameValue(a: unknown, b: unknown): boolean {
  if (Array.isArray(a) && Array.isArray(b)) return a.length === b.length && a.every((x, i) => sameValue(x, b[i]))
  if (isRecord(a) && isRecord(b)) {
    const keys = Object.keys(a)
    return keys.length === Object.keys(b).length && keys.every((k) => k in b && sameValue(a[k], b[k]))
  }
  return a === b
}

// A property marked as money is one while every sibling its schema names holds the value it names - always, when it names none
export function moneyWhenHolds(schema: JSONSchema, siblings: Record<string, unknown> | undefined): boolean {
  const when = schema['x-money-when']
  if (!when) return true
  return Object.entries(when).every(([sibling, want]) => !!siblings && sibling in siblings && sameValue(siblings[sibling], want))
}

// An amount of nothing is nothing in every currency
const nonZero = (v: unknown) => typeof v === 'number' && v !== 0

function paramsHoldMoney(conditions: TypeSchema[], schema: unknown, params: unknown): boolean {
  if (!isRecord(schema) || !isRecord(schema.properties) || !isRecord(params)) return false
  for (const [name, prop] of Object.entries(schema.properties as Record<string, JSONSchema>)) {
    if (!(name in params) || !isRecord(prop)) continue
    const value = params[name]
    if (prop['x-widget'] === 'money') {
      if (moneyWhenHolds(prop, params) && nonZero(value)) return true
    } else if (prop['x-widget'] === NESTED_CONDITION) {
      if (nestedHoldsMoney(conditions, value)) return true
    } else if (prop.items?.['x-widget'] === NESTED_CONDITION && Array.isArray(value)) {
      if (value.some((child) => nestedHoldsMoney(conditions, child))) return true
    }
  }
  return false
}

// A nested condition is { type, params }, read by its own type's schema
function nestedHoldsMoney(conditions: TypeSchema[], child: unknown): boolean {
  return isRecord(child) && typeof child.type === 'string' && rowHoldsMoney(conditions, conditions, { type: child.type, params: child.params })
}

// A type that marks nothing, or that the catalog does not hold, has no amount
function rowHoldsMoney(catalog: TypeSchema[], conditions: TypeSchema[], row: Row): boolean {
  const type = catalog.find((t) => t.slug === row.type)
  return !!type && paramsHoldMoney(conditions, type.paramsSchema, row.params)
}

export function holdsMoney(types: MoneyTypes, conditions: Row[], actions: Row[]): boolean {
  return (
    conditions.some((c) => rowHoldsMoney(types.conditions, types.conditions, c)) || actions.some((a) => rowHoldsMoney(types.actions, types.conditions, a))
  )
}

type RuleShape = { channelId: string; conditions: Row[]; actions: Row[] }

// The backend's rule for refusing the save: a rule on every channel that holds an amount - always on a create (`stored` is
// null), and on an update only when it changes the channel, the conditions or the actions. A rule that is already like
// that can still be paused or renamed
export function amountNeedsChannel(types: MoneyTypes, stored: RuleShape | null, draft: RuleShape): boolean {
  if (draft.channelId !== '' || !holdsMoney(types, draft.conditions, draft.actions)) return false
  if (!stored) return true
  const rows = (list: Row[]) => list.map((r) => ({ type: r.type, params: r.params ?? {} }))
  return stored.channelId !== '' || !sameValue(rows(stored.conditions), rows(draft.conditions)) || !sameValue(rows(stored.actions), rows(draft.actions))
}
