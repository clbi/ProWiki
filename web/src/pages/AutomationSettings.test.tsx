import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { AutomationRules } from './AutomationSettings'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

test('creates a new rule without the empty id and timestamps', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const url = String(input)
    let body: unknown = {}
    if (url.endsWith('/automation/rules') && init?.method === 'POST') body = { id: 'r1' }
    else if (url.endsWith('/automation/rules')) body = { rules: [], triggers: ['item.created', 'gitlab.mr.merged'], actionTypes: [] }
    else if (url.includes('/automation/runs')) body = { runs: [] }
    else if (url.endsWith('/workflows')) body = { workflows: [] }
    else if (url.includes('/integrations/webhooks')) body = { webhooks: [] }
    return new Response(JSON.stringify(body), { status: 200 })
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <AutomationRules spaceKey="PAY" />
    </QueryClientProvider>,
  )
  fireEvent.click(await screen.findByRole('button', { name: /New rule/ }))
  fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Done on merge' } })
  fireEvent.click(screen.getByRole('button', { name: 'Create rule' }))
  await waitFor(() => expect(fetch.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true))
  const [, init] = fetch.mock.calls.find(([, init]) => init?.method === 'POST')!
  const sent = JSON.parse(String(init?.body))
  expect(sent.name).toBe('Done on merge')
  expect(sent).not.toHaveProperty('createdAt')
  expect(sent).not.toHaveProperty('updatedAt')
  expect(sent).not.toHaveProperty('id')
})
