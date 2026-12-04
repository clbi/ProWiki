import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { Home } from './Home'

afterEach(() => vi.restoreAllMocks())

function renderHome() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <Home />
    </QueryClientProvider>,
  )
}

test('shows server version from the API', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    new Response(JSON.stringify({ name: 'ProWiki', version: '1.2.3' }), { status: 200 }),
  )
  renderHome()
  expect(await screen.findByText('ProWiki 1.2.3')).toBeInTheDocument()
})

test('shows when the server is unreachable', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    new Response(JSON.stringify({ error: { code: 'x', message: 'down' } }), { status: 503 }),
  )
  renderHome()
  expect(await screen.findByText('Server unreachable')).toBeInTheDocument()
})
