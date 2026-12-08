import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import type { SystemSettings } from '../lib/api.gen'
import { generatePassphrase } from '../lib/backup'
import { BackupSettings } from './BackupSettings'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const base = {
  locked: {},
  localStorage: { dir: '/data/prowiki' },
  s3: { bucket: '' },
  sharepoint: { siteUrl: '', driveId: '' },
  backup: { target: '', schedule: 'daily', hour: 2, keep: 14, passphraseSet: false, problem: '' },
} as unknown as SystemSettings

function renderWith(s: SystemSettings) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <BackupSettings s={s} />
    </QueryClientProvider>,
  )
}

test('generates readable passphrases', () => {
  const p = generatePassphrase()
  expect(p).toMatch(/^[a-zA-Z2-9]{8}(-[a-zA-Z2-9]{8}){3}$/)
  expect(generatePassphrase()).not.toBe(p)
})

test('turns backups on only with a passphrase the user says is saved', async () => {
  const calls: { url: string; method: string; body: unknown }[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const url = String(input)
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body ? JSON.parse(String(init.body)) : undefined })
    if (url.endsWith('/admin/backups')) return new Response(JSON.stringify({ runs: [], next: null }))
    return new Response(JSON.stringify({ ...base, backup: { ...base.backup, target: 'local', passphraseSet: true } }))
  })
  renderWith(base)
  const where = screen.getByLabelText('Save backups in') as HTMLSelectElement
  // Only storages that are set up can be picked.
  expect((screen.getByRole('option', { name: /S3 bucket/ }) as HTMLOptionElement).disabled).toBe(true)
  fireEvent.change(where, { target: { value: 'local' } })
  const saveButton = screen.getByRole('button', { name: 'Save' })
  expect(saveButton).toHaveProperty('disabled', true)
  fireEvent.click(screen.getByRole('button', { name: 'Generate' }))
  const pass = (screen.getByLabelText('Passphrase') as HTMLInputElement).value
  expect(pass.length).toBeGreaterThanOrEqual(16)
  expect(saveButton).toHaveProperty('disabled', true)
  fireEvent.click(screen.getByLabelText(/saved this passphrase/))
  expect(saveButton).toHaveProperty('disabled', false)
  fireEvent.click(saveButton)
  await screen.findByText('Saved.')
  const put = calls.find((c) => c.method === 'PUT')
  expect(put?.body).toEqual({ backup: { target: 'local', schedule: 'daily', hour: 2, keep: 14, passphrase: pass } })
})

test('shows the history and backs up now', async () => {
  const calls: string[] = []
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    calls.push(`${init?.method ?? 'GET'} ${String(input)}`)
    if (init?.method === 'POST') return new Response(JSON.stringify({ id: 'r2', state: 'running' }), { status: 202 })
    return new Response(
      JSON.stringify({
        next: '2026-12-09T02:00:00Z',
        runs: [
          { id: 'r1', name: 'prowiki-20261208-020000-abcdef', trigger: 'scheduled', state: 'failed', target: 'local', startedBy: null, startedAt: '2026-12-08T02:00:00Z', finishedAt: null, parts: 0, size: 0, tables: 0, rows: 0, files: 0, missing: 0, error: 'upload part-00001.age: disk full', deletedAt: null },
        ],
      }),
    )
  })
  renderWith({ ...base, backup: { ...base.backup, target: 'local', passphraseSet: true } } as SystemSettings)
  expect(await screen.findByText('upload part-00001.age: disk full')).toBeTruthy()
  expect(screen.getByText('A passphrase is saved.')).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'Back up now' }))
  await vi.waitFor(() => expect(calls).toContain('POST /api/v1/admin/backups'))
})
