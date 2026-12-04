import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { Login } from './Login'

afterEach(() => vi.restoreAllMocks())

function renderLogin(props: { error?: string; redirect?: string } = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <Login {...props} />
    </QueryClientProvider>,
  )
}

test('lists identity providers with the redirect target', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    new Response(
      JSON.stringify({
        providers: [
          { id: 'entra', name: 'Microsoft', type: 'entra' },
          { id: 'kc', name: 'Keycloak', type: 'keycloak' },
        ],
        devLogin: false,
      }),
    ),
  )
  renderLogin({ redirect: '/spaces/PAY' })
  const link = await screen.findByRole('link', { name: 'Continue with Microsoft' })
  expect(link).toHaveAttribute('href', '/auth/login/entra?redirect=%2Fspaces%2FPAY')
  expect(screen.getByRole('link', { name: 'Continue with Keycloak' })).toBeInTheDocument()
  expect(screen.queryByLabelText('Development sign-in')).not.toBeInTheDocument()
})

test('shows a readable error', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ providers: [], devLogin: true })))
  renderLogin({ error: 'disabled' })
  expect(screen.getByRole('alert')).toHaveTextContent('Your account is disabled')
  expect(await screen.findByLabelText('Development sign-in')).toBeInTheDocument()
})
