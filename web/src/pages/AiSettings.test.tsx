import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { AiSettings } from './AiSettings'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const view = {
  mcpEnabled: true,
  mcpWrite: true,
  mcpWriteAccess: 'everyone',
  mcpWriteGroups: [],
  assistantEnabled: false,
  provider: 'bedrock',
  bedrockRegion: '',
  bedrockModel: '',
  model: '',
  baseUrl: '',
  autoApply: [],
  keys: { anthropic: true, openai: false, azureOpenai: false },
  writeTools: [],
}

const system = {
  apiKeys: { anthropicApiKey: true, openaiApiKey: false, azureOpenaiApiKey: false },
  locked: { anthropicApiKey: 'PROWIKI_ANTHROPIC_API_KEY' },
  secretsEnabled: true,
}

test('shows the fields and key status of the chosen provider', async () => {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const url = String(input)
    const body = url.includes('ai-runs') ? { runs: [] } : url.includes('system-settings') ? system : url.endsWith('/groups') ? { groups: [] } : view
    return new Response(JSON.stringify(body), { status: 200 })
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <AiSettings />
    </QueryClientProvider>,
  )
  const select = await screen.findByLabelText('Model provider')
  expect(screen.getByText('Region')).toBeInTheDocument()

  fireEvent.change(select, { target: { value: 'anthropic' } })
  expect(await screen.findByText('PROWIKI_ANTHROPIC_API_KEY')).toBeInTheDocument()
  expect(screen.getByText('A key is set.')).toBeInTheDocument()

  fireEvent.change(select, { target: { value: 'azure-openai' } })
  expect(screen.getByText('Deployment name')).toBeInTheDocument()
  expect(screen.getByText('No key is set yet.')).toBeInTheDocument()
  expect(screen.getByLabelText('API key')).toBeInTheDocument()
})

test('limits MCP changes to chosen groups', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const url = String(input)
    let body: unknown = view
    if (url.includes('ai-runs')) body = { runs: [] }
    else if (url.endsWith('/groups')) body = { groups: [{ id: 'g1', name: 'MCP writers' }] }
    else if (init?.method === 'PUT') body = { ...view, ...JSON.parse(String(init.body)) }
    return new Response(JSON.stringify(body), { status: 200 })
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <AiSettings />
    </QueryClientProvider>,
  )
  fireEvent.click(await screen.findByLabelText('Only members of these groups'))
  expect(screen.getByText(/nobody can change data through MCP/)).toBeInTheDocument()
  fireEvent.click(await screen.findByLabelText('MCP writers'))
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText('Saved')
  const put = fetch.mock.calls.find(([, init]) => init?.method === 'PUT')
  expect(JSON.parse(String(put?.[1]?.body))).toMatchObject({ mcpWriteAccess: 'groups', mcpWriteGroups: ['g1'] })
})
