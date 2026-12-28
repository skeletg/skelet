- **A dashboard session that has ended sends you back to sign-in.** When the server no longer held an admin's
  session, the dashboard kept it and every page failed with "unauthenticated", with no way out but clearing the
  browser's storage. The admin API's `refreshToken` now refuses a token it cannot honour with
  `INVALID_REFRESH_TOKEN` (it answered `INVALID_INPUT`), which is what the dashboard ends a session on. A token
  belonging to a deleted or disabled admin gets the same answer.
