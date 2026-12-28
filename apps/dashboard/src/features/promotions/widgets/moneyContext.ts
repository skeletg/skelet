import { createContext } from 'react'

// What the form around a money input knows of the rule's currency: the code of the channel it runs on, or null when it
// runs on every channel and so has none. With no provider nothing says what the currency is - the tax rule form - and
// the input is the plain number of minor units
export type MoneyContextValue = { currency: string | null }

export const MoneyContext = createContext<MoneyContextValue | undefined>(undefined)
