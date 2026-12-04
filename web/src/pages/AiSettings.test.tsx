import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { AiSettings } from './AiSettings'

afterEach(() => vi.restoreAllMocks())

const view = {
  mcpEnabled: true,
  mcpWrite: true,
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

test('shows the fields and key status of the chosen provider', async () => {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const body = String(input).includes('ai-runs') ? { runs: [] } : view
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
  expect(screen.getByText('PROWIKI_ANTHROPIC_API_KEY')).toBeInTheDocument()
  expect(screen.getByText('A key is set.')).toBeInTheDocument()

  fireEvent.change(select, { target: { value: 'azure-openai' } })
  expect(screen.getByText('Deployment name')).toBeInTheDocument()
  expect(screen.getByText('No key is set yet.')).toBeInTheDocument()
})
