import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { FilePlus2, LayoutTemplate, X } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { classificationLabels, groupTemplates, statusLabels, templatesQuery } from '../lib/pages'
import type { PageTemplate } from '../lib/api'

/** Dialog to start a new page blank or from a template. */
export function TemplatePicker({
  spaceKey,
  onPick,
  onClose,
  busy,
}: {
  spaceKey: string
  onPick: (templateId: string | null) => void
  onClose: () => void
  busy: boolean
}) {
  const templates = useQuery(templatesQuery(spaceKey))
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    dialog.current?.showModal()
  }, [])
  return (
    <dialog
      ref={dialog}
      aria-label="New page"
      onClose={onClose}
      className="m-auto w-[44rem] max-w-[calc(100vw-2rem)] rounded-xl border border-slate-200 p-0 shadow-xl backdrop:bg-slate-900/30"
    >
      <div className="flex items-center justify-between border-b border-slate-200 px-5 py-3">
        <h2 className="font-semibold">New page</h2>
        <button type="button" aria-label="Close" className="rounded p-1 hover:bg-slate-100" onClick={() => dialog.current?.close()}>
          <X className="size-4" />
        </button>
      </div>
      <div className="max-h-[70vh] space-y-5 overflow-auto p-5">
        <Choice icon={FilePlus2} name="Blank page" description="Start from an empty page." onClick={() => onPick(null)} disabled={busy} />
        {groupTemplates(templates.data?.templates ?? []).map((g) => (
          <div key={g.label}>
            <h3 className="mb-2 text-xs font-semibold tracking-wide text-slate-500 uppercase">{g.label}</h3>
            <div className="grid grid-cols-2 gap-2">
              {g.templates.map((t) => (
                <Choice key={t.id} icon={LayoutTemplate} name={t.name} description={t.description} meta={meta(t)} onClick={() => onPick(t.id)} disabled={busy} />
              ))}
            </div>
          </div>
        ))}
      </div>
    </dialog>
  )
}

function meta(t: PageTemplate): string {
  const p = t.properties
  return [
    p.status && statusLabels[p.status],
    p.classification && classificationLabels[p.classification],
    p.reviewIntervalMonths && `review every ${p.reviewIntervalMonths} months`,
  ]
    .filter(Boolean)
    .join(' · ')
}

function Choice({
  icon: Icon,
  name,
  description,
  meta,
  onClick,
  disabled,
}: {
  icon: typeof FilePlus2
  name: string
  description: string
  meta?: string
  onClick: () => void
  disabled: boolean
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      className={clsx(
        'flex w-full items-start gap-3 rounded-lg border border-slate-200 p-3 text-left hover:border-brand-300 hover:bg-brand-50 disabled:opacity-50',
      )}
    >
      <Icon className="mt-0.5 size-5 shrink-0 text-brand-600" aria-hidden />
      <span className="min-w-0">
        <span className="block font-medium text-slate-900">{name}</span>
        {description && <span className="block text-sm text-slate-600">{description}</span>}
        {meta && <span className="mt-1 block text-xs text-slate-500">{meta}</span>}
      </span>
    </button>
  )
}
