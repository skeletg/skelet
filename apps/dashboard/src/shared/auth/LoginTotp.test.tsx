import { fireEvent, screen, waitFor } from '@testing-library/react'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
import { describe, expect, it, vi } from 'vitest'
import { renderPage } from '@/test/page-harness'
import { AdminLoginDocument, AdminSsoOptionDocument } from './Login.gql'
import { Login } from './Login'

const setAuth = vi.fn()
vi.mock('@/shared/auth/auth', async (original) => ({ ...(await original<object>()), useAuth: () => ({ auth: null, setAuth }) }))

const admin = { __typename: 'AdminUser', id: 'a1', email: 'ada@example.com', firstName: 'Ada', lastName: 'Admin', isSuperuser: false, roles: [] }
const session = { __typename: 'AdminAuthPayload', accessToken: 'at', refreshToken: 'rt', firstLogin: false, admin }
const noSso = { request: { query: AdminSsoOptionDocument }, result: { data: { adminSsoOption: null } } }
const attempt = (totpCode: string | null) => ({ query: AdminLoginDocument, variables: { input: { email: 'ada@example.com', password: 'hunter22', totpCode } } })

function signIn() {
  fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'ada@example.com' } })
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'hunter22' } })
  fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))
}

// The server answers a right password on a two-factor account with TOTP_REQUIRED. The page read the code off a field
// Apollo no longer has, so the code prompt never opened and such an admin could not sign in with a password at all
describe('Login with two-factor', () => {
  it('asks for the code when the server wants one, then signs in with it', async () => {
    renderPage({
      path: '/login',
      routes: { '/login': <Login />, '/': <p>home</p> },
      mocks: [
        noSso,
        { request: attempt(null), error: new CombinedGraphQLErrors({ errors: [{ message: 'two-factor code required', extensions: { code: 'TOTP_REQUIRED', class: 'UNAUTHENTICATED' } }] }) },
        { request: attempt('123456'), result: { data: { adminLogin: session } } },
      ],
    })
    signIn()
    const code = await screen.findByLabelText('Authentication code')
    // Asking for the code is not a failed sign-in
    expect(screen.queryByText('Sign-in failed')).toBeNull()

    fireEvent.change(code, { target: { value: '123456' } })
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    await waitFor(() => expect(setAuth).toHaveBeenCalledWith(session))
  })

  it('shows a wrong password as a failed sign-in, with no code prompt', async () => {
    renderPage({
      path: '/login',
      routes: { '/login': <Login /> },
      mocks: [
        noSso,
        { request: attempt(null), error: new CombinedGraphQLErrors({ errors: [{ message: 'invalid credentials', extensions: { code: 'INVALID_CREDENTIALS', class: 'UNAUTHENTICATED' } }] }) },
      ],
    })
    signIn()
    expect(await screen.findByText('Sign-in failed')).toBeDefined()
    expect(screen.queryByLabelText('Authentication code')).toBeNull()
  })
})
