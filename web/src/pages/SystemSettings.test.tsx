import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, expect, test, vi } from 'vitest'
import { SystemSettings } from './SystemSettings'

vi.mock('@tanstack/react-router', () => ({ Link: ({ children }: { children: ReactNode }) => <a>{children}</a> }))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const settings = {
  appName: '',
  logoUrl: '',
  defaultRole: 'member',
  membersCanCreateSpaces: true,
  sessionTtlMinutes: 60,
  attachmentMaxMb: 25,
  digestHour: 7,
  localAccounts: true,
  providers: [{ id: 'entra', type: 'entra', name: 'Contoso', issuer: '', tenantId: 't', clientId: 'c', groupsClaim: '', scopes: [], graphSync: true, trustEmail: true, fromEnv: false, callbackUrl: '' }],
  smtp: { host: '', port: 587, username: '', from: '', tls: 'starttls', passwordSet: false },
  apiKeys: { anthropicApiKey: false, openaiApiKey: false, azureOpenaiApiKey: false },
  locked: {},
  secretsEnabled: true,
  storage: { target: 'sharepoint', files: { db: 3, local: 0, s3: 2, sharepoint: 1 }, migration: null },
  localStorage: { dir: '' },
  backup: { target: '', schedule: 'daily', hour: 2, keep: 14, passphraseSet: false, problem: '' },
  s3: { bucket: 'files', endpoint: '', region: 'eu-north-1', accessKeyId: 'AKIA', pathStyle: false, prefix: '', secretSet: true, storedFiles: 2 },
  sharepoint: { siteUrl: 'https://contoso.sharepoint.com/sites/ProWiki', library: '', driveId: '', folder: 'ProWiki', providerId: 'entra', tenantId: '', clientId: '', secretSet: false },
}

test('chooses the storage and moves existing files to it', async () => {
  const calls: { url: string; method: string; body: unknown }[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const url = String(input)
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body ? JSON.parse(String(init.body)) : undefined })
    if (url.endsWith('/storage/migrate')) {
      return new Response(JSON.stringify({ id: 'm1', from: 'db', to: 'sharepoint', state: 'running', moved: 0, failed: 0 }), { status: 202 })
    }
    return new Response(JSON.stringify(settings), { status: 200 })
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <SystemSettings />
    </QueryClientProvider>,
  )
  const choice = await screen.findByRole('group', { name: 'Where new files go' })
  const radios = within(choice).getAllByRole('radio')
  expect(radios.map((r) => (r as HTMLInputElement).checked)).toEqual([false, false, false, true])
  // The server folder is not set up, so it cannot be chosen yet.
  expect((radios[1] as HTMLInputElement).disabled).toBe(true)
  expect(within(choice).getByText('Set up below first')).toBeInTheDocument()

  expect(screen.getByText('3 files in the database')).toBeInTheDocument()
  expect(screen.getByText('2 files in S3')).toBeInTheDocument()
  fireEvent.click(screen.getAllByRole('button', { name: 'Move to SharePoint' })[0])
  await vi.waitFor(() => expect(calls.some((c) => c.url.endsWith('/storage/migrate'))).toBe(true))
  expect(calls.find((c) => c.url.endsWith('/storage/migrate'))?.body).toEqual({ from: 'db', to: 'sharepoint' })

  fireEvent.click(radios[2])
  await vi.waitFor(() => expect(calls.some((c) => c.method === 'PUT')).toBe(true))
  expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ attachmentStorage: 's3' })
})
