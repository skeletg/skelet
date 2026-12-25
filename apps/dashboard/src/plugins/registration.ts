// What a registry does with a registration it can't take: a duplicate id, a bad key. Registrations run while the app's
// modules load, before anything is on screen, so a throw there is a blank page with no boundary to catch it - one
// plugin's mistake took the whole dashboard down, sign-in included.
//
// In a production build the registration is refused, logged and listed, and everything else loads. In development and
// in tests it still throws, so whoever wrote it meets it at once
const refused: string[] = []

export function refuseRegistration(message: string): void {
  if (!import.meta.env.PROD) throw new Error(message)
  refused.push(message)
  console.error(`registration refused: ${message}`)
}

export function refusedRegistrations(): readonly string[] {
  return refused
}

export function __resetRefusedRegistrationsForTests() {
  refused.length = 0
}
