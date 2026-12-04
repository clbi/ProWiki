import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { CircleAlert, CircleCheck, CircleX, Hourglass } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { api, type ItemView, type RiskInput, type RiskLevel, type RiskMatrix, type RiskView, type Treatment } from '../lib/api'
import { itemQuery } from '../lib/items'
import { inputOf, levelFor, levelStyle, requestsAcceptance, riskMatrixQuery, scoreOf, treatments } from '../lib/risks'
import { Avatar, UserPicker } from './ItemBits'
import { Button, ErrorText, Input, Select } from './ui'

/** A score with its level, such as "12 High". */
export function LevelBadge({ score, level, className }: { score: number | null; level: RiskLevel | null; className?: string }) {
  if (!score) return <span className={clsx('text-slate-400', className)}>Not scored</span>
  return (
    <span className={clsx('inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs font-medium text-slate-900', className)} style={levelStyle(level)}>
      <span className="tabular-nums">{score}</span>
      {level?.name}
    </span>
  )
}

/** A likelihood by impact grid, highest likelihood on top, cells tinted by level. */
export function RiskGrid({
  matrix,
  cell,
  label,
  onCell,
  selected,
  compact,
}: {
  matrix: RiskMatrix
  cell: (likelihood: number, impact: number) => ReactNode
  label: string
  onCell?: (likelihood: number, impact: number) => void
  selected?: [number, number] | null
  /** Number the axes instead of labelling them, for narrow grids. */
  compact?: boolean
}) {
  const n = matrix.likelihood.length
  const rows = Array.from({ length: n }, (_, i) => n - i)
  const cols = Array.from({ length: n }, (_, i) => i + 1)
  return (
    <figure className="min-w-0">
      <figcaption className="mb-1 text-xs font-semibold text-slate-600">{label}</figcaption>
      <div className="flex">
        <div className="flex w-4 items-center justify-center">
          <span className="-rotate-90 whitespace-nowrap text-[11px] text-slate-500">Likelihood</span>
        </div>
        <table className="w-full table-fixed border-separate border-spacing-0.5 text-xs" aria-label={label}>
          <tbody>
            {rows.map((l) => (
              <tr key={l}>
                <th scope="row" className={clsx('truncate pr-1 text-right font-normal text-slate-500', compact ? 'w-5' : 'w-24')} title={matrix.likelihood[l - 1]}>
                  {compact ? l : matrix.likelihood[l - 1]}
                </th>
                {cols.map((i) => {
                  const level = levelFor(matrix, l * i)
                  const isSel = selected?.[0] === l && selected?.[1] === i
                  const content = cell(l, i)
                  return (
                    <td
                      key={i}
                      className={clsx('h-9 rounded border text-center align-middle font-semibold text-slate-900', isSel && 'ring-2 ring-slate-900')}
                      style={levelStyle(level)}
                      title={`${matrix.likelihood[l - 1]} × ${matrix.impact[i - 1]} = ${l * i} (${level?.name ?? ''})`}
                    >
                      {onCell ? (
                        <button
                          type="button"
                          className="size-full"
                          aria-label={`${matrix.likelihood[l - 1]}, ${matrix.impact[i - 1]}`}
                          aria-pressed={isSel}
                          onClick={() => onCell(l, i)}
                        >
                          {content}
                        </button>
                      ) : (
                        content
                      )}
                    </td>
                  )
                })}
              </tr>
            ))}
            <tr>
              <td />
              {cols.map((i) => (
                <th key={i} scope="col" className="truncate px-0.5 pt-0.5 text-center font-normal text-slate-500" title={matrix.impact[i - 1]}>
                  {compact ? i : matrix.impact[i - 1]}
                </th>
              ))}
            </tr>
          </tbody>
        </table>
      </div>
      <p className="mt-0.5 text-center text-[11px] text-slate-500">Impact</p>
    </figure>
  )
}

function DraftText({ label, value, canEdit, onSave, rows = 2 }: { label: string; value: string; canEdit: boolean; onSave: (v: string) => void; rows?: number }) {
  const [draft, setDraft] = useState<string | null>(null)
  if (!canEdit) return <p className="whitespace-pre-wrap text-sm text-slate-800">{value || '—'}</p>
  return (
    <textarea
      aria-label={label}
      rows={rows}
      className="w-full rounded-md border border-slate-300 px-2 py-1 text-sm focus:border-blue-500 focus:outline-none"
      value={draft ?? value}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => {
        if (draft !== null && draft !== value) onSave(draft)
        setDraft(null)
      }}
    />
  )
}

function ScorePicker({
  matrix,
  axis,
  value,
  canEdit,
  onChange,
}: {
  matrix: RiskMatrix
  axis: 'likelihood' | 'impact'
  value: number | null
  canEdit: boolean
  onChange: (v: number | null) => void
}) {
  const labels = matrix[axis]
  const name = axis === 'likelihood' ? 'Likelihood' : 'Impact'
  if (!canEdit) return <span>{value ? `${value} ${labels[value - 1]}` : '—'}</span>
  return (
    <Select aria-label={name} value={value ?? ''} onChange={(e) => onChange(e.target.value ? Number(e.target.value) : null)} className="w-full py-1">
      <option value="">—</option>
      {labels.map((l, i) => (
        <option key={i} value={i + 1}>
          {i + 1} {l}
        </option>
      ))}
    </Select>
  )
}

const acceptanceIcon = { pending: Hourglass, approved: CircleCheck, rejected: CircleX }

function AcceptanceBanner({ risk, itemKey, onRisk }: { risk: RiskView; itemKey: string; onRisk: (r: RiskView) => void }) {
  const [note, setNote] = useState('')
  const decide = useMutation({
    mutationFn: (approve: boolean) => api<RiskView>(`/items/${itemKey}/risk/decision`, { method: 'POST', body: JSON.stringify({ approve, note }) }),
    onSuccess: (r) => {
      setNote('')
      onRisk(r)
    },
  })
  const a = risk.acceptance
  if (!a.status) return null
  const Icon = acceptanceIcon[a.status]
  return (
    <div
      role="status"
      className={clsx(
        'mb-4 rounded-lg border p-3 text-sm',
        a.status === 'pending' && 'border-amber-300 bg-amber-50',
        a.status === 'approved' && 'border-green-300 bg-green-50',
        a.status === 'rejected' && 'border-red-300 bg-red-50',
      )}
    >
      <p className="flex items-center gap-2 font-medium">
        <Icon className="size-4" aria-hidden />
        {a.status === 'pending' && <>Risk acceptance waits for {risk.needsAdmin ? 'an administrator' : 'a space admin'}</>}
        {a.status === 'approved' && <>Risk acceptance approved</>}
        {a.status === 'rejected' && <>Risk acceptance rejected</>}
      </p>
      <p className="mt-1 text-slate-600">
        {a.requestedBy && <>Requested by {a.requestedBy.displayName}. </>}
        {a.decidedBy && (
          <>
            Decided by {a.decidedBy.displayName}
            {a.decidedAt && <> on {new Date(a.decidedAt).toLocaleDateString()}</>}.{' '}
          </>
        )}
        {risk.aboveAppetite && a.status === 'pending' && <>The residual score is above the risk appetite.</>}
      </p>
      {a.note && <p className="mt-1 whitespace-pre-wrap text-slate-800">“{a.note}”</p>}
      {risk.canDecide && (
        <div className="mt-2 flex flex-wrap items-center gap-2">
          <Input aria-label="Decision note" placeholder="Note (optional)" value={note} onChange={(e) => setNote(e.target.value)} className="min-w-48 flex-1 py-1" />
          <Button onClick={() => decide.mutate(true)}>Approve</Button>
          <Button variant="danger" onClick={() => decide.mutate(false)}>
            Reject
          </Button>
        </div>
      )}
      <ErrorText error={decide.error} />
    </div>
  )
}

/** Risk assessment of an item of a risk type. */
export function RiskAssessment({ view }: { view: ItemView }) {
  const matrix = useQuery(riskMatrixQuery)
  const qc = useQueryClient()
  const itemKey = view.item.key
  const risk = view.risk
  const onRisk = (r: RiskView) => {
    qc.setQueryData(itemQuery(itemKey).queryKey, (v) => (v ? { ...v, risk: r } : v))
    qc.invalidateQueries({ queryKey: ['risks'] })
  }
  const save = useMutation({
    mutationFn: (body: RiskInput) => api<RiskView>(`/items/${itemKey}/risk`, { method: 'PUT', body: JSON.stringify(body) }),
    onSuccess: onRisk,
  })
  if (!risk || !matrix.data) return null
  const m = matrix.data
  const canEdit = view.canEdit
  const set = (patch: Partial<RiskInput>) => {
    const next = { ...inputOf(risk), ...patch }
    if (requestsAcceptance(risk, next) && !window.confirm('Accepting this risk asks for approval. Continue?')) return
    save.mutate(next)
  }
  const inherent = scoreOf(risk.likelihood, risk.impact)
  const residual = scoreOf(risk.residualLikelihood, risk.residualImpact)
  const hint = treatments.find((t) => t.value === risk.treatment)?.hint

  return (
    <section className="mt-6" aria-labelledby="risk-heading">
      <h2 id="risk-heading" className="mb-2 text-sm font-semibold text-slate-700">
        Risk assessment
      </h2>
      <AcceptanceBanner risk={risk} itemKey={itemKey} onRisk={onRisk} />
      <ErrorText error={save.error} />
      <div className="rounded-lg border border-slate-200 bg-white p-4">
        <div className="grid gap-x-6 gap-y-4 md:grid-cols-2">
          <Field label="Threat">
            <DraftText label="Threat" value={risk.threat} canEdit={canEdit} onSave={(threat) => set({ threat })} />
          </Field>
          <Field label="Vulnerability">
            <DraftText label="Vulnerability" value={risk.vulnerability} canEdit={canEdit} onSave={(vulnerability) => set({ vulnerability })} />
          </Field>
          <Field label="Affected assets">
            <DraftText label="Affected assets" value={risk.assets} canEdit={canEdit} onSave={(assets) => set({ assets })} />
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field label="Category">
              {canEdit ? (
                <Input
                  aria-label="Category"
                  defaultValue={risk.category}
                  key={risk.category}
                  className="w-full py-1"
                  placeholder="e.g. Supplier"
                  onBlur={(e) => e.target.value !== risk.category && set({ category: e.target.value })}
                />
              ) : (
                <span className="text-sm">{risk.category || '—'}</span>
              )}
            </Field>
            <Field label="Next review">
              {canEdit ? (
                <Input
                  aria-label="Next review"
                  type="date"
                  value={risk.reviewDate ?? ''}
                  className="w-full py-1"
                  onChange={(e) => set({ reviewDate: e.target.value || null })}
                />
              ) : (
                <span className="text-sm">{risk.reviewDate ?? '—'}</span>
              )}
              {risk.reviewDue && (
                <span className="mt-1 flex items-center gap-1 text-xs text-amber-700">
                  <CircleAlert className="size-3.5" aria-hidden /> Review due
                </span>
              )}
            </Field>
            <div className="col-span-2">
              <Field label="Risk owner">
                {canEdit ? (
                  <UserPicker label="risk owner" value={risk.owner} onChange={(u) => set({ ownerId: u?.id ?? null })} />
                ) : risk.owner ? (
                  <span className="flex items-center gap-2 text-sm">
                    <Avatar user={risk.owner} /> {risk.owner.displayName}
                  </span>
                ) : (
                  <span className="text-sm">—</span>
                )}
              </Field>
            </div>
          </div>
        </div>

        <div className="mt-6 grid gap-6 md:grid-cols-2">
          <div>
            <h3 className="mb-2 flex items-center justify-between text-sm font-semibold">
              Inherent risk <LevelBadge score={inherent} level={levelFor(m, inherent)} />
            </h3>
            <div className="mb-3 grid grid-cols-2 gap-2 text-sm">
              <Field label="Likelihood">
                <ScorePicker matrix={m} axis="likelihood" value={risk.likelihood} canEdit={canEdit} onChange={(likelihood) => set({ likelihood })} />
              </Field>
              <Field label="Impact">
                <ScorePicker matrix={m} axis="impact" value={risk.impact} canEdit={canEdit} onChange={(impact) => set({ impact })} />
              </Field>
            </div>
            <RiskGrid
              matrix={m}
              label="Inherent risk matrix"
              compact
              selected={risk.likelihood && risk.impact ? [risk.likelihood, risk.impact] : null}
              onCell={canEdit ? (likelihood, impact) => set({ likelihood, impact }) : undefined}
              cell={(l, i) => (l === risk.likelihood && i === risk.impact ? '●' : '')}
            />
          </div>
          <div>
            <h3 className="mb-2 flex items-center justify-between text-sm font-semibold">
              Residual risk <LevelBadge score={residual} level={levelFor(m, residual)} />
            </h3>
            <div className="mb-3 grid grid-cols-2 gap-2 text-sm">
              <Field label="Likelihood">
                <ScorePicker
                  matrix={m}
                  axis="likelihood"
                  value={risk.residualLikelihood}
                  canEdit={canEdit}
                  onChange={(residualLikelihood) => set({ residualLikelihood })}
                />
              </Field>
              <Field label="Impact">
                <ScorePicker matrix={m} axis="impact" value={risk.residualImpact} canEdit={canEdit} onChange={(residualImpact) => set({ residualImpact })} />
              </Field>
            </div>
            <RiskGrid
              matrix={m}
              label="Residual risk matrix"
              compact
              selected={risk.residualLikelihood && risk.residualImpact ? [risk.residualLikelihood, risk.residualImpact] : null}
              onCell={canEdit ? (residualLikelihood, residualImpact) => set({ residualLikelihood, residualImpact }) : undefined}
              cell={(l, i) => (l === risk.residualLikelihood && i === risk.residualImpact ? '●' : '')}
            />
            {residual !== null && residual > m.appetite && (
              <p className="mt-2 flex items-center gap-1 text-xs text-red-700">
                <CircleAlert className="size-3.5" aria-hidden /> Above the risk appetite ({m.appetite}).
              </p>
            )}
          </div>
        </div>

        <div className="mt-6 grid gap-x-6 gap-y-4 md:grid-cols-[14rem_1fr]">
          <Field label="Treatment">
            {canEdit ? (
              <Select aria-label="Treatment" value={risk.treatment} onChange={(e) => set({ treatment: e.target.value as Treatment })} className="w-full py-1">
                {treatments.map((t) => (
                  <option key={t.value} value={t.value}>
                    {t.label}
                  </option>
                ))}
              </Select>
            ) : (
              <span className="text-sm">{treatments.find((t) => t.value === risk.treatment)?.label}</span>
            )}
            {hint && <p className="mt-1 text-xs text-slate-500">{hint}</p>}
          </Field>
          <Field label="Treatment plan">
            <DraftText label="Treatment plan" rows={3} value={risk.treatmentPlan} canEdit={canEdit} onSave={(treatmentPlan) => set({ treatmentPlan })} />
          </Field>
        </div>
      </div>
    </section>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <div className="mb-1 text-xs font-medium text-slate-500">{label}</div>
      {children}
    </div>
  )
}
