import { Input } from '@/components/ui/input'
import type { WidgetProps } from '../SchemaForm'

// A money amount, stored in minor units. A params schema marks one with x-widget "money" - the same marker the backend
// reads to decide that a rule holding it needs a channel
export function MoneyAmount({ schema, value, onChange }: WidgetProps) {
  return (
    <Input
      type="number"
      value={value == null ? '' : String(value)}
      min={schema.minimum}
      max={schema.maximum}
      onChange={(e) => {
        const raw = e.target.value
        if (raw === '') {
          onChange(undefined)
          return
        }
        const parsed = parseInt(raw, 10)
        onChange(Number.isNaN(parsed) ? undefined : parsed)
      }}
    />
  )
}
