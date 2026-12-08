import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, type ReactNode, useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api } from '../lib/api'
import type { BackupRun, BackupSchedule, BackupTarget, SystemSettings as Settings } from '../lib/api.gen'
import { formatSize } from '../lib/attachments'
import { generatePassphrase, MIN_PASSPHRASE, passphraseLongEnough } from '../lib/backup'
import { useSaveSystemSettings } from '../lib/systemSettings'

type BackupList = { runs: BackupRun[]; next: string | null }

const targets: { value: Exclude<BackupTarget, ''>; label: string }[] = [
  { value: 'local', label: 'The server folder' },
  { value: 's3', label: 'The S3 bucket' },
  { value: 'sharepoint', label: 'SharePoint or OneDrive' },
]

const schedules: { value: BackupSchedule; label: string }[] = [
  { value: 'daily', label: 'Every day' },
  { value: 'monday', label: 'Every Monday' },
  { value: 'tuesday', label: 'Every Tuesday' },
  { value: 'wednesday', label: 'Every Wednesday' },
  { value: 'thursday', label: 'Every Thursday' },
  { value: 'friday', label: 'Every Friday' },
  { value: 'saturday', label: 'Every Saturday' },
  { value: 'sunday', label: 'Every Sunday' },
]

/** Whether the storage a backup could go to is set up under attachment storage. */
function storageReady(s: Settings, t: Exclude<BackupTarget, ''>) {
  switch (t) {
    case 'local':
      return s.localStorage.dir !== ''
    case 's3':
      return s.s3.bucket !== ''
    case 'sharepoint':
      return s.sharepoint.siteUrl !== '' || s.sharepoint.driveId !== ''
  }
}

function Field({ label, help, children }: { label: ReactNode; help?: string; children: ReactNode }) {
  return (
    <label className="block">
      <span className="text-sm font-medium">{label}</span>
      <div className="mt-1">{children}</div>
      {help && <span className="mt-1 block text-xs text-slate-500">{help}</span>}
    </label>
  )
}

function useBackups() {
  return useQuery({
    queryKey: ['backups'],
    queryFn: () => api<BackupList>('/admin/backups'),
    refetchInterval: (q) => (q.state.data?.runs?.some((r) => r.state === 'running') ? 3000 : false),
  })
}

/** Encrypted backups of the database and every attachment, for superadmins. */
export function BackupSettings({ s }: { s: Settings }) {
  const save = useSaveSystemSettings()
  const qc = useQueryClient()
  const locked = Boolean(s.locked.backup)
  const b = s.backup
  const [target, setTarget] = useState<BackupTarget>(b.target)
  const [schedule, setSchedule] = useState<BackupSchedule>(b.schedule)
  const [hour, setHour] = useState(b.hour)
  const [keep, setKeep] = useState(b.keep)
  const [changing, setChanging] = useState(!b.passphraseSet)
  const [passphrase, setPassphrase] = useState('')
  const [stored, setStored] = useState(false)
  const [saved, setSaved] = useState(false)
  const backups = useBackups()
  const start = useMutation({
    mutationFn: () => api<BackupRun>('/admin/backups', { method: 'POST' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['backups'] }),
  })
  const newPassphrase = changing && passphrase !== ''
  const needsPassphrase = target !== '' && !b.passphraseSet && !newPassphrase
  const running = backups.data?.runs?.some((r) => r.state === 'running') ?? false

  function submit(e: FormEvent) {
    e.preventDefault()
    setSaved(false)
    save.mutate(
      { backup: { target, schedule, hour, keep, passphrase: newPassphrase ? passphrase : null } },
      {
        onSuccess: () => {
          setSaved(true)
          setPassphrase('')
          setStored(false)
          setChanging(false)
          void qc.invalidateQueries({ queryKey: ['backups'] })
        },
      },
    )
  }

  return (
    <section id="backups" className="mt-6 rounded-lg border border-slate-200 bg-white p-5" aria-label="Backups">
      <h2 className="text-lg font-semibold">
        Backups
        {s.locked.backup && (
          <span className="ml-2 rounded bg-slate-100 px-1.5 py-0.5 text-xs font-normal text-slate-600" title="Fixed by an environment variable on the server">
            Set by <code>{s.locked.backup}</code>
          </span>
        )}
      </h2>
      <p className="mt-1 text-sm text-slate-600">
        Back up the whole database and every attachment, wherever it is kept, to one of the storages set up above. Each backup is encrypted with your passphrase
        before it leaves the server and is saved in a <code>backups</code> folder there. Older backups are deleted once newer ones succeed.
      </p>

      <form onSubmit={submit} aria-label="Backup settings" className="mt-4">
        <fieldset disabled={locked} className="space-y-4">
          <Field label="Save backups in">
            <Select value={target} onChange={(e) => setTarget(e.target.value as BackupTarget)} className="w-full">
              <option value="">Off: no backups</option>
              {targets.map((t) => (
                <option key={t.value} value={t.value} disabled={!storageReady(s, t.value)}>
                  {t.label}
                  {storageReady(s, t.value) ? '' : ' (set it up above first)'}
                </option>
              ))}
            </Select>
          </Field>
          {target !== '' && (
            <>
              <div className="grid gap-4 sm:grid-cols-3">
                <Field label="When">
                  <Select value={schedule} onChange={(e) => setSchedule(e.target.value as BackupSchedule)} className="w-full">
                    {schedules.map((o) => (
                      <option key={o.value} value={o.value}>
                        {o.label}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="At (UTC)">
                  <Select value={hour} onChange={(e) => setHour(Number(e.target.value))} className="w-full">
                    {Array.from({ length: 24 }, (_, h) => (
                      <option key={h} value={h}>
                        {String(h).padStart(2, '0')}:00
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="Keep the latest">
                  <Input type="number" min={1} max={1000} value={keep} onChange={(e) => setKeep(Number(e.target.value))} className="w-full" />
                </Field>
              </div>

              <div className="rounded-md border border-amber-200 bg-amber-50 p-3 text-sm text-amber-900">
                <h3 className="font-medium">Encryption passphrase</h3>
                <p className="mt-1">
                  Backups can only be restored with this passphrase. ProWiki saves it encrypted and never shows it again. Keep a copy outside ProWiki, such as in a
                  password manager: if it is lost, every backup is useless. A new passphrase applies to new backups; older ones still need the old one.
                </p>
                {b.passphraseSet && !changing ? (
                  <div className="mt-2 flex flex-wrap items-center gap-3">
                    <span className="text-green-800">A passphrase is saved.</span>
                    <Button type="button" variant="secondary" onClick={() => setChanging(true)}>
                      Change passphrase
                    </Button>
                  </div>
                ) : (
                  <div className="mt-2 space-y-2">
                    <div className="flex flex-wrap gap-2">
                      <Input
                        aria-label="Passphrase"
                        value={passphrase}
                        onChange={(e) => {
                          setPassphrase(e.target.value)
                          setStored(false)
                        }}
                        placeholder={`At least ${MIN_PASSPHRASE} characters`}
                        autoComplete="new-password"
                        spellCheck={false}
                        className="min-w-0 flex-1 font-mono"
                      />
                      <Button type="button" variant="secondary" onClick={() => setPassphrase(generatePassphrase())}>
                        Generate
                      </Button>
                    </div>
                    {passphrase !== '' && (
                      <label className="flex items-start gap-2">
                        <input type="checkbox" className="mt-1" checked={stored} onChange={(e) => setStored(e.target.checked)} />
                        <span>I have saved this passphrase somewhere safe outside ProWiki.</span>
                      </label>
                    )}
                  </div>
                )}
              </div>
            </>
          )}
        </fieldset>
        {b.problem && b.target !== '' && <p className="mt-3 text-sm text-red-600">Backups cannot run: {b.problem}</p>}
        <div className="mt-4 flex flex-wrap items-center gap-3">
          {!locked && (
            <Button
              type="submit"
              disabled={save.isPending || needsPassphrase || (newPassphrase && (!passphraseLongEnough(passphrase) || !stored))}
              title={needsPassphrase ? 'Enter or generate a passphrase first' : undefined}
            >
              Save
            </Button>
          )}
          {saved && <span className="text-sm text-green-700">Saved.</span>}
          <ErrorText error={save.error} />
        </div>
      </form>

      {b.target !== '' && (
        <div className="mt-6 border-t border-slate-200 pt-4">
          <div className="flex flex-wrap items-center gap-3">
            <Button type="button" variant="secondary" disabled={running || start.isPending || Boolean(b.problem)} onClick={() => start.mutate()}>
              Back up now
            </Button>
            {backups.data?.next && (
              <span className="text-sm text-slate-600">Next scheduled backup: {new Date(backups.data.next).toLocaleString()}</span>
            )}
          </div>
          <ErrorText error={start.error ?? backups.error} />
          <BackupHistory runs={backups.data?.runs ?? []} />
        </div>
      )}
      <p className="mt-4 text-xs text-slate-500">
        To restore, start an empty database and run <code>prowiki backup restore --from &lt;folder&gt;</code> with the backup's files, the passphrase and the
        server's <code>PROWIKI_SECRET_KEY</code>. See the backup guide in <code>docs/backup.md</code>.
      </p>
    </section>
  )
}

const stateLabels: Record<BackupRun['state'], string> = { running: 'Running', succeeded: 'Succeeded', failed: 'Failed' }

function BackupHistory({ runs }: { runs: BackupRun[] }) {
  if (runs.length === 0) return <p className="mt-3 text-sm text-slate-500">No backups yet.</p>
  return (
    <table className="mt-3 w-full text-left text-sm" aria-label="Backup history">
      <thead className="text-xs text-slate-500">
        <tr>
          <th className="py-1 font-medium">Started</th>
          <th className="py-1 font-medium">Status</th>
          <th className="py-1 font-medium">Size</th>
          <th className="py-1 font-medium">Name</th>
        </tr>
      </thead>
      <tbody>
        {runs.slice(0, 15).map((r) => (
          <tr key={r.id} className="border-t border-slate-100 align-top">
            <td className="py-1.5 pr-3 whitespace-nowrap">
              {new Date(r.startedAt).toLocaleString()}
              <span className="block text-xs text-slate-500">{r.trigger === 'manual' ? `By ${r.startedBy?.displayName ?? 'the command line'}` : 'Scheduled'}</span>
            </td>
            <td className="py-1.5 pr-3">
              <span className={r.state === 'failed' ? 'text-red-600' : r.state === 'succeeded' ? 'text-green-700' : 'text-slate-700'}>{stateLabels[r.state]}</span>
              {r.deletedAt && <span className="block text-xs text-slate-500">Deleted by retention</span>}
              {r.missing > 0 && <span className="block text-xs text-amber-700">{r.missing} attachments could not be read</span>}
              {r.error && <span className="block text-xs text-red-600">{r.error}</span>}
            </td>
            <td className="py-1.5 pr-3 whitespace-nowrap">{r.state === 'succeeded' ? formatSize(r.size) : ''}</td>
            <td className="py-1.5 font-mono text-xs break-all text-slate-600">{r.name}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
