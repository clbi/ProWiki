import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { CheckCircle2, Siren } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { StatusPill, TypeIcon, UserPicker } from '../components/ItemBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type FieldDef, type Report as ReportRow, type ReportForm, type UserRef } from '../lib/api'
import { formKey, reportFieldValues } from '../lib/reports'

const formsQuery = { queryKey: ['reports', 'forms'], queryFn: () => api<{ forms: ReportForm[] }>('/reports/forms').then((r) => r.forms) }
const mineQuery = { queryKey: ['reports', 'mine'], queryFn: () => api<{ reports: ReportRow[] }>('/reports').then((r) => r.reports) }

/** Report a security incident (or another reportable item) without access to the space that handles it. */
export function Report({ form: chosen }: { form?: string }) {
  const forms = useQuery(formsQuery)
  const [pick, setPick] = useState(chosen)
  const [sent, setSent] = useState<ReportRow | null>(null)
  if (!forms.data) return <ErrorText error={forms.error} />
  const list = forms.data
  const form = list.length === 1 ? list[0] : list.find((f) => formKey(f) === pick)
  return (
    <div className="mx-auto max-w-2xl space-y-8">
      <div>
        <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
          <Siren className="size-6 text-red-600" aria-hidden /> Report
        </h1>
        <p className="mt-1 text-sm text-slate-600">
          Seen something that could harm our information, systems or people's personal data? Report it right away, even if you are not sure. The people who handle it
          are told at once.
        </p>
      </div>
      {sent ? (
        <div className="rounded-lg border border-green-200 bg-green-50 p-4" role="status">
          <p className="flex items-center gap-2 font-medium text-green-900">
            <CheckCircle2 className="size-5" aria-hidden /> Thank you. Your report {sent.key} has been sent.
          </p>
          <p className="mt-1 text-sm text-green-900">You can follow its status under My reports below. Someone may contact you for more details.</p>
          <Button variant="secondary" className="mt-3" onClick={() => setSent(null)}>
            Report something else
          </Button>
        </div>
      ) : list.length === 0 ? (
        <p className="rounded-lg border border-slate-200 bg-white p-4 text-sm text-slate-600">
          Nothing can be reported here yet. A space admin turns on reporting for an item type, such as Security incident in an ISMS space, under Space settings.
        </p>
      ) : (
        <>
          {list.length > 1 && (
            <fieldset className="grid gap-2 sm:grid-cols-2">
              <legend className="mb-2 text-sm font-semibold">What do you want to report?</legend>
              {list.map((f) => (
                <label
                  key={formKey(f)}
                  className={clsx(
                    'flex cursor-pointer gap-3 rounded-lg border bg-white p-3',
                    form && formKey(form) === formKey(f) ? 'border-brand-500 ring-2 ring-brand-100' : 'border-slate-200',
                  )}
                >
                  <input type="radio" name="form" className="mt-1" checked={!!form && formKey(form) === formKey(f)} onChange={() => setPick(formKey(f))} />
                  <span>
                    <span className="flex items-center gap-1.5 text-sm font-medium">
                      <TypeIcon color={f.color} name={f.typeName} />
                      {f.typeName}
                    </span>
                    <span className="block text-xs text-slate-500">{f.spaceName}</span>
                  </span>
                </label>
              ))}
            </fieldset>
          )}
          {form && <ReportFormView key={formKey(form)} form={form} onSent={setSent} />}
        </>
      )}
      <MyReports />
    </div>
  )
}

function ReportFormView({ form, onSent }: { form: ReportForm; onSent: (r: ReportRow) => void }) {
  const qc = useQueryClient()
  const [title, setTitle] = useState('')
  const [description, setDescription] = useState('')
  const [values, setValues] = useState<Record<string, unknown>>({})
  const [users, setUsers] = useState<Record<string, UserRef | null>>({})
  const send = useMutation({
    mutationFn: () =>
      api<ReportRow>('/reports', {
        method: 'POST',
        body: JSON.stringify({ spaceKey: form.spaceKey, type: form.typeKey, title: title.trim(), description, fields: reportFieldValues(form.fields, values) }),
      }),
    onSuccess: (r) => {
      qc.invalidateQueries({ queryKey: ['reports', 'mine'] })
      onSent(r)
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    if (title.trim()) send.mutate()
  }
  const set = (key: string, v: unknown) => setValues({ ...values, [key]: v })
  return (
    <form onSubmit={submit} className="space-y-4 rounded-lg border border-slate-200 bg-white p-4" aria-label={`Report ${form.typeName.toLowerCase()}`}>
      {form.description && <p className="text-sm text-slate-600">{form.description}</p>}
      <label className="block text-sm font-medium">
        What happened? <span className="text-red-600">*</span>
        <Input className="mt-1 w-full" value={title} onChange={(e) => setTitle(e.target.value)} placeholder="A short summary, such as “Phishing mail asking for my password”" maxLength={300} />
      </label>
      <label className="block text-sm font-medium">
        Details
        <textarea
          className="mt-1 block min-h-28 w-full rounded-md border border-slate-300 px-3 py-2 text-sm font-normal focus:border-brand-500 focus:outline-none focus:ring-2 focus:ring-brand-100"
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          placeholder="When and where did you notice it? What did you see or do? Who else knows?"
        />
      </label>
      {form.fields.map((f) => (
        <FieldInput
          key={f.key}
          def={f}
          value={values[f.key]}
          user={users[f.key] ?? null}
          onChange={(v) => set(f.key, v)}
          onUser={(u) => {
            setUsers({ ...users, [f.key]: u })
            set(f.key, u?.id)
          }}
        />
      ))}
      <ErrorText error={send.error} />
      <Button type="submit" disabled={!title.trim() || send.isPending}>
        Send report
      </Button>
    </form>
  )
}

function FieldInput({
  def,
  value,
  user,
  onChange,
  onUser,
}: {
  def: FieldDef
  value: unknown
  user: UserRef | null
  onChange: (v: unknown) => void
  onUser: (u: UserRef | null) => void
}) {
  switch (def.type) {
    case 'select':
      return (
        <label className="block text-sm font-medium">
          {def.name}
          <Select className="mt-1 w-full font-normal" value={(value as string) ?? ''} onChange={(e) => onChange(e.target.value || undefined)}>
            <option value="">Don't know</option>
            {def.options.map((o) => (
              <option key={o}>{o}</option>
            ))}
          </Select>
        </label>
      )
    case 'multi_select': {
      const list = (value as string[]) ?? []
      return (
        <fieldset className="text-sm">
          <legend className="font-medium">{def.name}</legend>
          <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1">
            {def.options.map((o) => (
              <label key={o} className="flex items-center gap-1">
                <input type="checkbox" checked={list.includes(o)} onChange={(e) => onChange(e.target.checked ? [...list, o] : list.filter((x) => x !== o))} />
                {o}
              </label>
            ))}
          </div>
        </fieldset>
      )
    }
    case 'yes_no':
      return (
        <fieldset className="text-sm">
          <legend className="font-medium">{def.name}</legend>
          <div className="mt-1 flex gap-4">
            {[
              { label: 'Yes', v: true },
              { label: 'No', v: false },
              { label: "Don't know", v: undefined },
            ].map((o) => (
              <label key={o.label} className="flex items-center gap-1">
                <input type="radio" name={def.key} checked={value === o.v} onChange={() => onChange(o.v)} />
                {o.label}
              </label>
            ))}
          </div>
        </fieldset>
      )
    case 'user':
      return (
        <div className="text-sm">
          <span className="font-medium">{def.name}</span>
          <div className="mt-1">
            <UserPicker label={def.name} value={user} onChange={onUser} emptyText="Nobody" />
          </div>
        </div>
      )
    case 'rating':
      return (
        <div className="text-sm">
          <span className="font-medium">{def.name}</span>
          <span className="mt-1 flex gap-0.5" role="group" aria-label={def.name}>
            {[1, 2, 3, 4, 5].map((n) => (
              <button
                key={n}
                type="button"
                aria-label={`${n} of 5`}
                className={clsx('text-lg leading-none', (value as number) >= n ? 'text-amber-500' : 'text-slate-300')}
                onClick={() => onChange(value === n ? undefined : n)}
              >
                ★
              </button>
            ))}
          </span>
        </div>
      )
  }
  const type = def.type === 'number' ? 'number' : def.type === 'date' ? 'date' : def.type === 'url' ? 'url' : 'text'
  return (
    <label className="block text-sm font-medium">
      {def.name}
      <Input
        className="mt-1 w-full font-normal"
        type={type}
        value={value === undefined ? '' : String(value)}
        onChange={(e) => onChange(e.target.value === '' ? undefined : def.type === 'number' ? Number(e.target.value) : e.target.value)}
      />
    </label>
  )
}

function MyReports() {
  const mine = useQuery(mineQuery)
  if (!mine.data) return null
  return (
    <section>
      <h2 className="text-lg font-semibold">My reports</h2>
      {mine.data.length === 0 ? (
        <p className="mt-1 text-sm text-slate-500">You have not reported anything yet.</p>
      ) : (
        <div className="mt-2 overflow-x-auto"><table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-sm">
          <thead className="bg-slate-50 text-left text-xs text-slate-500">
            <tr>
              <th className="px-3 py-2 font-medium">Report</th>
              <th className="px-3 py-2 font-medium">Status</th>
              <th className="px-3 py-2 font-medium">Reported</th>
            </tr>
          </thead>
          <tbody>
            {mine.data.map((r) => (
              <tr key={r.key} className="border-t border-slate-100">
                <td className="px-3 py-2">
                  <span className="flex items-center gap-1.5">
                    <TypeIcon color={r.typeColor} name={r.typeName} />
                    <span className="font-mono text-xs text-slate-500">{r.key}</span>
                    {r.title}
                  </span>
                </td>
                <td className="px-3 py-2">
                  <StatusPill name={r.statusName} category={r.statusCategory} />
                </td>
                <td className="px-3 py-2 text-slate-500">{new Date(r.createdAt).toLocaleDateString()}</td>
              </tr>
            ))}
          </tbody>
        </table></div>
      )}
      <p className="mt-2 text-xs text-slate-500">
        Questions about a report? Comment on it if you can open it, or contact the security team. <Link to="/settings/notifications" className="text-brand-700 hover:underline">Notification settings</Link>
      </p>
    </section>
  )
}
