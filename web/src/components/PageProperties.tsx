import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { CalendarCheck, Plus, Shield, Tag, Trash2, User, X } from 'lucide-react'
import { useState } from 'react'
import { api, type Classification, type PageProperties as Props, type PageStatus, type PageView, type UserRef } from '../lib/api'
import { classificationLabels, pageQuery, reviewState, statusLabels, templatesQuery, todayISO } from '../lib/pages'
import { UserPicker } from './ItemBits'
import { LabelEditor, LabelList } from './Labels'
import { ApprovalSettings } from './PageApproval'
import { Button, ErrorText, Input, Select } from './ui'

const statusTone: Record<string, string> = {
  draft: 'bg-slate-100 text-slate-700',
  in_review: 'bg-amber-100 text-amber-800',
  approved: 'bg-emerald-100 text-emerald-800',
  retired: 'bg-slate-200 text-slate-500 line-through',
}

const classificationTone: Record<string, string> = {
  public: 'text-slate-600',
  internal: 'text-sky-700',
  confidential: 'text-amber-700',
  restricted: 'text-red-700',
}

export function StatusPill({ status }: { status: PageStatus }) {
  if (!status) return null
  return <span className={clsx('rounded-full px-2 py-0.5 text-xs font-medium', statusTone[status])}>{statusLabels[status]}</span>
}

export function ReviewBadge({ date }: { date: string | null }) {
  const r = reviewState(date, todayISO())
  if (r.tone === 'none') return null
  return (
    <span
      className={clsx(
        'flex items-center gap-1 text-xs',
        r.tone === 'overdue' && 'font-medium text-red-700',
        r.tone === 'soon' && 'text-amber-700',
        r.tone === 'ok' && 'text-slate-500',
      )}
    >
      <CalendarCheck className="size-3.5" aria-hidden /> {r.label}
    </span>
  )
}

/** Compact line of the page's properties under its title. */
export function PropertiesBar({ page }: { page: PageView }) {
  const qc = useQueryClient()
  const p = page.properties
  const review = useMutation({
    mutationFn: () => api<Props>(`/pages/${page.id}/review`, { method: 'POST' }),
    onSuccess: (properties) => qc.setQueryData(pageQuery(page.id).queryKey, { ...page, properties }),
  })
  const custom = Object.entries(p.custom)
  if (!p.status && !p.classification && !p.owner && !p.reviewDate && custom.length === 0) return null
  return (
    <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs text-slate-600" aria-label="Page properties">
      <StatusPill status={p.status} />
      {p.classification && (
        <span className={clsx('flex items-center gap-1 font-medium', classificationTone[p.classification])}>
          <Shield className="size-3.5" aria-hidden /> {classificationLabels[p.classification]}
        </span>
      )}
      {p.owner && (
        <span className="flex items-center gap-1">
          <User className="size-3.5" aria-hidden /> {p.owner.displayName}
        </span>
      )}
      <ReviewBadge date={p.reviewDate} />
      {page.canEdit && p.reviewDate && (
        <button
          type="button"
          className="rounded border border-slate-300 px-1.5 py-0.5 hover:bg-slate-50 disabled:opacity-50"
          onClick={() => review.mutate()}
          disabled={review.isPending}
          title={p.reviewIntervalMonths ? `Sets the next review ${p.reviewIntervalMonths} months from today` : 'Clears the review date'}
        >
          Mark reviewed
        </button>
      )}
      {custom.map(([k, v]) => (
        <span key={k}>
          <span className="text-slate-400">{k}:</span> {v}
        </span>
      ))}
      <ErrorText error={review.error} />
    </div>
  )
}

/** The page's labels; editors can change them in place (not versioned). */
export function PageLabels({ page }: { page: PageView }) {
  const qc = useQueryClient()
  const [editing, setEditing] = useState(false)
  const save = useMutation({
    mutationFn: (labels: string[]) => api<{ labels: string[] }>(`/pages/${page.id}/labels`, { method: 'PUT', body: JSON.stringify({ labels }) }),
    onSuccess: ({ labels }) => {
      qc.setQueryData(pageQuery(page.id).queryKey, (old) => (old ? { ...old, labels } : old))
      qc.invalidateQueries({ queryKey: ['labels'] })
    },
  })
  if (editing && page.canEdit) {
    return (
      <div className="mt-3 flex max-w-xl items-start gap-2" aria-label="Page labels">
        <div className="flex-1">
          <LabelEditor labels={page.labels} onChange={(l) => save.mutate(l)} disabled={save.isPending} />
          <ErrorText error={save.error} />
        </div>
        <Button variant="secondary" onClick={() => setEditing(false)}>
          Done
        </Button>
      </div>
    )
  }
  if (page.labels.length === 0 && !page.canEdit) return null
  return (
    <div className="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-slate-500" aria-label="Page labels">
      <Tag className="size-3.5" aria-hidden />
      <LabelList labels={page.labels} />
      {page.canEdit && (
        <button type="button" className="rounded px-1 text-slate-500 hover:bg-slate-100 hover:text-brand-700" onClick={() => setEditing(true)}>
          {page.labels.length ? 'Edit labels' : 'Add labels'}
        </button>
      )}
    </div>
  )
}

type Draft = {
  owner: UserRef | null
  status: PageStatus
  classification: Classification
  reviewDate: string
  reviewIntervalMonths: string
  custom: [string, string][]
}

/** Side panel to edit the page's properties and save the page as a template. */
export function PropertiesPanel({ page, onClose }: { page: PageView; onClose: () => void }) {
  const qc = useQueryClient()
  const p = page.properties
  const [d, setD] = useState<Draft>({
    owner: p.owner,
    status: p.status,
    classification: p.classification,
    reviewDate: p.reviewDate ?? '',
    reviewIntervalMonths: p.reviewIntervalMonths ? String(p.reviewIntervalMonths) : '',
    custom: Object.entries(p.custom),
  })
  const save = useMutation({
    mutationFn: () =>
      api<Props>(`/pages/${page.id}/properties`, {
        method: 'PUT',
        body: JSON.stringify({
          ownerId: d.owner?.id ?? null,
          status: d.status,
          classification: d.classification,
          reviewDate: d.reviewDate || null,
          reviewIntervalMonths: d.reviewIntervalMonths ? Number(d.reviewIntervalMonths) : null,
          custom: Object.fromEntries(d.custom.filter(([k]) => k.trim())),
        }),
      }),
    onSuccess: (properties) => qc.setQueryData(pageQuery(page.id).queryKey, { ...page, properties }),
  })
  const set = (patch: Partial<Draft>) => setD((x) => ({ ...x, ...patch }))

  return (
    <aside className="w-full shrink-0 space-y-4 rounded-lg lg:w-80 border border-slate-200 bg-white p-4 text-sm" aria-label="Properties">
      <div className="flex items-center justify-between">
        <h2 className="font-semibold">Properties</h2>
        <button onClick={onClose} aria-label="Close properties" className="rounded p-1 hover:bg-slate-100">
          <X className="size-4" aria-hidden />
        </button>
      </div>
      <Field label="Owner">
        <UserPicker label="owner" value={d.owner} onChange={(owner) => set({ owner })} />
      </Field>
      <Field label="Status">
        <Select aria-label="Status" value={d.status} onChange={(e) => set({ status: e.target.value as PageStatus })}>
          <option value="">None</option>
          {Object.entries(statusLabels).map(([v, l]) => (
            <option key={v} value={v}>
              {l}
            </option>
          ))}
        </Select>
      </Field>
      <Field label="Classification">
        <Select aria-label="Classification" value={d.classification} onChange={(e) => set({ classification: e.target.value as Classification })}>
          <option value="">None</option>
          {Object.entries(classificationLabels).map(([v, l]) => (
            <option key={v} value={v}>
              {l}
            </option>
          ))}
        </Select>
      </Field>
      <div className="grid grid-cols-2 gap-2">
        <Field label="Next review">
          <Input type="date" aria-label="Next review" value={d.reviewDate} onChange={(e) => set({ reviewDate: e.target.value })} />
        </Field>
        <Field label="Every (months)">
          <Input
            type="number"
            min={1}
            max={120}
            aria-label="Review interval in months"
            value={d.reviewIntervalMonths}
            onChange={(e) => set({ reviewIntervalMonths: e.target.value })}
          />
        </Field>
      </div>
      <Field label="Custom properties">
        <div className="space-y-1.5">
          {d.custom.map(([k, v], i) => (
            <div key={i} className="flex gap-1">
              <Input
                aria-label="Property name"
                placeholder="Name"
                value={k}
                className="w-28"
                onChange={(e) => set({ custom: d.custom.map((c, j) => (j === i ? [e.target.value, c[1]] : c)) })}
              />
              <Input
                aria-label="Property value"
                placeholder="Value"
                value={v}
                className="min-w-0 flex-1"
                onChange={(e) => set({ custom: d.custom.map((c, j) => (j === i ? [c[0], e.target.value] : c)) })}
              />
              <button type="button" aria-label="Remove property" className="text-slate-400 hover:text-red-600" onClick={() => set({ custom: d.custom.filter((_, j) => j !== i) })}>
                <Trash2 className="size-4" />
              </button>
            </div>
          ))}
          <button type="button" className="flex items-center gap-1 text-brand-600 hover:underline" onClick={() => set({ custom: [...d.custom, ['', '']] })}>
            <Plus className="size-3.5" aria-hidden /> Add property
          </button>
        </div>
      </Field>
      <div className="flex items-center gap-2">
        <Button onClick={() => save.mutate()} disabled={save.isPending}>
          Save
        </Button>
        {save.isSuccess && !save.isPending && <span className="text-xs text-emerald-700">Saved</span>}
      </div>
      <ErrorText error={save.error} />
      <SaveAsTemplate page={page} />
      {page.approval.canManage && <ApprovalSettings key={String(page.approval.required)} page={page} />}
    </aside>
  )
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div>
      <div className="mb-1 text-xs font-medium text-slate-500">{label}</div>
      {children}
    </div>
  )
}

function SaveAsTemplate({ page }: { page: PageView }) {
  const qc = useQueryClient()
  const templates = useQuery(templatesQuery(page.spaceKey))
  const [name, setName] = useState('')
  const [global, setGlobal] = useState(false)
  const create = useMutation({
    mutationFn: () => {
      const p = page.properties
      return api(`/spaces/${page.spaceKey}/templates`, {
        method: 'POST',
        body: JSON.stringify({
          name,
          global,
          title: '',
          body: page.body,
          properties: { status: p.status, classification: p.classification, reviewIntervalMonths: p.reviewIntervalMonths, custom: p.custom },
        }),
      })
    },
    onSuccess: () => {
      setName('')
      qc.invalidateQueries({ queryKey: templatesQuery(page.spaceKey).queryKey })
    },
  })
  if (!templates.data?.canManage) return null
  return (
    <div className="border-t border-slate-200 pt-4">
      <h3 className="mb-2 font-medium">Save as template</h3>
      <div className="flex gap-2">
        <Input aria-label="Template name" placeholder="Template name" value={name} onChange={(e) => setName(e.target.value)} className="min-w-0 flex-1" />
        <Button variant="secondary" onClick={() => create.mutate()} disabled={!name.trim() || create.isPending}>
          Save template
        </Button>
      </div>
      {templates.data.canManageGlobal && (
        <label className="mt-2 flex items-center gap-1.5 text-xs text-slate-600">
          <input type="checkbox" checked={global} onChange={(e) => setGlobal(e.target.checked)} /> Available in all spaces
        </label>
      )}
      {create.isSuccess && <p className="mt-1 text-xs text-emerald-700">Template saved.</p>}
      <ErrorText error={create.error} />
    </div>
  )
}
