import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { Home } from './Home'

afterEach(() => vi.restoreAllMocks())

function renderHome() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createRouter({ routeTree: createRootRoute({ component: Home }), history: createMemoryHistory({ initialEntries: ['/'] }) })
  return render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

/** Answers API calls by path prefix; unknown paths fail. */
function mockApi(routes: Record<string, unknown>, status = 200) {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const url = String(input)
    const hit = Object.keys(routes).find((p) => url.includes('/api/v1' + p))
    if (!hit) return new Response(JSON.stringify({ error: { code: 'x', message: 'no' } }), { status: 404 })
    return new Response(JSON.stringify(routes[hit]), { status })
  })
}

test('shows server version from the API', async () => {
  mockApi({ '/meta': { name: 'ProWiki', version: '1.2.3' } })
  renderHome()
  expect(await screen.findByText('ProWiki 1.2.3')).toBeInTheDocument()
})

test('shows the running build with a link to its commit', async () => {
  mockApi({
    '/meta': { name: 'ProWiki', version: 'ea09438', commit: 'ea09438abc', builtAt: '2026-12-05T10:00:00Z', startedAt: '2026-12-05T10:30:00Z' },
  })
  renderHome()
  const link = await screen.findByRole('link', { name: 'ea09438' })
  expect(link).toHaveAttribute('href', 'https://github.com/clbi/ProWiki/commit/ea09438abc')
  expect(link.closest('p')).toHaveTextContent(/built .+ · running since /)
})

test('shows when the server is unreachable', async () => {
  mockApi({ '/meta': { error: { code: 'x', message: 'down' } } }, 503)
  renderHome()
  expect(await screen.findByText('Server unreachable')).toBeInTheDocument()
})

test('lists my open work, upcoming activities and spaces', async () => {
  const next = `${new Date().getFullYear() + 1}-02-01`
  mockApi({
    '/meta': { name: 'ProWiki', version: '1' },
    '/me': { user: { displayName: 'Ada' }, groupIds: [] },
    '/items': {
      items: [{ id: '1', key: 'PAY-6', spaceKey: 'PAY', title: 'Swish QR code', typeColor: 'green', typeName: 'Story', priority: 'high', statusName: 'In progress', statusCategory: 'in_progress', dueDate: null }],
    },
    [`/wheel?year=${new Date().getFullYear()}`]: { events: [] },
    '/wheel': { events: [{ date: next, title: 'Internal audit', category: 'Audit', kind: 'recurrence', spaceKey: 'ISMS', done: false, planned: true }] },
    '/spaces': { spaces: [{ id: 's', key: 'PAY', name: 'Payments', type: 'product', description: 'Checkout' }], canCreate: true },
    '/activity': {
      entries: [
        { id: 'a1', at: new Date().toISOString(), action: 'page.update', objectType: 'page', title: 'Refund policy', link: '/spaces/PAY/pages/p1', spaceKey: 'PAY', spaceName: 'Payments', pageId: 'p1', itemKey: '', actor: { id: 'u', displayName: 'Bo' }, detail: 'version 4', count: 3 },
      ],
    },
  })
  renderHome()
  expect(await screen.findByText((_, el) => el?.tagName === 'H1' && el.textContent === 'Hi Ada,1 thing needs you.')).toBeInTheDocument()
  expect(await screen.findByRole('link', { name: /Swish QR code/ })).toHaveAttribute('href', '/spaces/PAY/items/PAY-6')
  expect(await screen.findByText('Internal audit')).toBeInTheDocument()
  expect(await screen.findByRole('link', { name: /Payments/ })).toHaveAttribute('href', '/spaces/PAY')
  expect(await screen.findByRole('link', { name: 'Refund policy' })).toHaveAttribute('href', '/spaces/PAY/pages/p1')
  expect(screen.getByText('Refund policy').closest('p')).toHaveTextContent('Bo edited Refund policy (3 changes)')
  expect(screen.getByText(/PAY · version 4 ·/)).toBeInTheDocument()
})
