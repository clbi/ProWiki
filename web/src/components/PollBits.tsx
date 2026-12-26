import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { Check, MessagesSquare } from 'lucide-react'
import qrcode from 'qrcode-generator'
import { useMemo, useState } from 'react'
import { api, type RiskMatrix } from '../lib/api'
import { itemsChanged } from '../lib/items'
import {
  answerReady,
  answerText,
  disagreement,
  percent,
  pollChanged,
  type Poll,
  type PollAnswerInput,
  type PollQuestion,
  type PollRiskResult,
  type PollView,
  riskRange,
  stateLabel,
  toggleOption,
} from '../lib/polls'
import { levelFor, riskMatrixQuery } from '../lib/risks'
import { LevelBadge, RiskGrid } from './RiskBits'
import { Button, ErrorText, Select } from './ui'

export function PollStateBadge({ state }: { state: Poll['state'] }) {
  return (
    <span
      className={clsx(
        'rounded-full px-2 py-0.5 text-xs font-medium',
        state === 'draft' && 'bg-slate-100 text-slate-600',
        state === 'open' && 'bg-green-100 text-green-800',
        state === 'closed' && 'bg-sky-100 text-sky-800',
      )}
    >
      {stateLabel[state]}
    </span>
  )
}

/** A QR code, always black on white so that phones read it in dark mode too. */
export function QrCode({ text, className }: { text: string; className?: string }) {
  const { size, path } = useMemo(() => {
    const qr = qrcode(0, 'M')
    qr.addData(text)
    qr.make()
    const n = qr.getModuleCount()
    let d = ''
    for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) if (qr.isDark(y, x)) d += `M${x + 2} ${y + 2}h1v1h-1z`
    return { size: n + 4, path: d }
  }, [text])
  return (
    <svg viewBox={`0 0 ${size} ${size}`} role="img" aria-label={`QR code for ${text}`} className={clsx('rounded-lg', className)} shapeRendering="crispEdges">
      <rect width={size} height={size} fill="#ffffff" />
      <path d={path} fill="#000000" />
    </svg>
  )
}

/** The form a participant answers a question with. */
export function AnswerForm({ question: q, busy, onSubmit }: { question: PollQuestion; busy: boolean; onSubmit: (a: PollAnswerInput) => void }) {
  const matrix = useQuery({ ...riskMatrixQuery, enabled: q.type === 'risk' })
  const [a, setA] = useState<PollAnswerInput>(q.myAnswer ?? {})
  const picked = a.options ?? []
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        onSubmit(a)
      }}
      className="space-y-4"
    >
      {q.type === 'choice' && (
        <div role={q.maxChoices === 1 ? 'radiogroup' : 'group'} aria-label={q.prompt} className="space-y-2">
          {q.maxChoices > 1 && <p className="text-sm text-slate-500">Pick up to {q.maxChoices}.</p>}
          {q.options.map((o) => {
            const on = picked.includes(o.id)
            return (
              <button
                key={o.id}
                type="button"
                role={q.maxChoices === 1 ? 'radio' : 'checkbox'}
                aria-checked={on}
                disabled={!on && q.maxChoices > 1 && picked.length >= q.maxChoices}
                onClick={() => setA({ options: toggleOption(picked, o.id, q.maxChoices) })}
                className={clsx(
                  'flex w-full items-center gap-3 rounded-xl border px-4 py-3 text-left disabled:opacity-50',
                  on ? 'border-brand-600 bg-brand-50 font-medium text-brand-700' : 'border-slate-300 bg-white hover:bg-slate-50',
                )}
              >
                <span className={clsx('flex size-5 shrink-0 items-center justify-center border', q.maxChoices === 1 ? 'rounded-full' : 'rounded', on ? 'border-brand-600 bg-brand-600 text-white' : 'border-slate-400')}>
                  {on && <Check className="size-3.5" aria-hidden />}
                </span>
                {o.text}
              </button>
            )
          })}
        </div>
      )}
      {q.type === 'rating' &&
        q.options.map((o) => (
          <Steps
            key={o.id}
            label={o.text}
            steps={Array.from({ length: q.scaleMax }, (_, i) => String(i + 1))}
            value={a.ratings?.[o.id]}
            onChange={(n) => setA({ ratings: { ...a.ratings, [o.id]: n } })}
          />
        ))}
      {q.type === 'risk' && matrix.data && (
        <>
          <div className="grid grid-cols-2 gap-3">
            <Steps label="Likelihood" steps={matrix.data.likelihood} named value={a.likelihood} onChange={(likelihood) => setA({ ...a, likelihood })} />
            <Steps label="Impact" steps={matrix.data.impact} named value={a.impact} onChange={(impact) => setA({ ...a, impact })} />
          </div>
          <RiskGrid
            matrix={matrix.data}
            label="Or pick a cell in the matrix"
            compact
            selected={a.likelihood && a.impact ? [a.likelihood, a.impact] : null}
            onCell={(likelihood, impact) => setA({ likelihood, impact })}
            cell={(l, i) => (l === a.likelihood && i === a.impact ? '●' : '')}
          />
        </>
      )}
      {q.type === 'text' && (
        <textarea
          aria-label={q.prompt}
          rows={4}
          maxLength={500}
          value={a.text ?? ''}
          onChange={(e) => setA({ text: e.target.value })}
          className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 focus:border-brand-500 focus:outline-none"
        />
      )}
      <Button type="submit" disabled={busy || !answerReady(q, a)} className="w-full rounded-xl! py-3! text-base!">
        {q.myAnswer ? 'Change answer' : 'Send answer'}
      </Button>
    </form>
  )
}

/** One step on a scale: a row of numbers, or a column when the steps have names. */
function Steps({ label, steps, value, onChange, named }: { label: string; steps: string[]; value: number | undefined; onChange: (n: number) => void; named?: boolean }) {
  const columns = named ? 1 : steps.length > 6 ? 5 : steps.length
  return (
    <div>
      <p className="mb-1.5 font-medium text-slate-800">{label}</p>
      <div role="radiogroup" aria-label={label} className="grid gap-1.5" style={{ gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))` }}>
        {steps.map((s, i) => (
          <button
            key={i}
            type="button"
            role="radio"
            aria-checked={value === i + 1}
            aria-label={s}
            onClick={() => onChange(i + 1)}
            className={clsx(
              'min-h-11 rounded-lg border px-2 py-1.5 leading-tight',
              named && 'flex items-center gap-2 text-left text-sm',
              value === i + 1 ? 'border-brand-600 bg-brand-600 text-white' : 'border-slate-300 bg-white text-slate-700 hover:bg-slate-50',
            )}
          >
            {named && <span className="font-semibold">{i + 1}</span>}
            <span className="min-w-0 break-words">{s}</span>
          </button>
        ))}
      </div>
    </div>
  )
}

/** The result of a question. big is for the presenter's screen. */
export function QuestionResults({ question: q, big }: { question: PollQuestion; big?: boolean }) {
  const matrix = useQuery({ ...riskMatrixQuery, enabled: q.type === 'risk' })
  const r = q.results
  if (!r) return null
  if (q.votes === 0) return <p className="text-slate-500">Nobody has answered.</p>
  return (
    <div>
      {(q.type === 'choice' || q.type === 'rating') && (
        <ul className={clsx(big ? 'space-y-5' : 'space-y-3')}>
          {q.options.map((o) => {
            const x = r.options.find((y) => y.id === o.id)
            const votes = x?.votes ?? 0
            const width = q.type === 'choice' ? percent(votes, q.votes) : ((x?.average ?? 0) / q.scaleMax) * 100
            const spread = q.type === 'rating' ? (x?.counts ?? []).map((n, i) => `${i + 1}: ${n}`).join(', ') : `${votes} of ${q.votes}`
            return (
              <li key={o.id} title={`${o.text}: ${spread}`}>
                <div className={clsx('mb-1 flex items-baseline justify-between gap-3', big ? 'text-xl' : 'text-sm')}>
                  <span className="text-slate-800">{o.text}</span>
                  <span className="shrink-0 font-semibold text-slate-900 tabular-nums">
                    {q.type === 'choice' ? (
                      <>
                        {votes} <span className="font-normal text-slate-500">({width}%)</span>
                      </>
                    ) : x?.average ? (
                      <>
                        {x.average.toFixed(1)} <span className="font-normal text-slate-500">of {q.scaleMax}</span>
                      </>
                    ) : (
                      '–'
                    )}
                  </span>
                </div>
                <div className={clsx('rounded-r bg-slate-100', big ? 'h-6' : 'h-3')}>
                  <div className="h-full rounded-r bg-brand-500 transition-[width] duration-500" style={{ width: `${width}%` }} />
                </div>
              </li>
            )
          })}
        </ul>
      )}
      {q.type === 'risk' && matrix.data && r.risk && <RiskResult risk={r.risk} matrix={matrix.data} big={big} />}
      {q.type === 'text' && (
        <ul className={clsx('gap-3', big ? 'columns-2 text-lg xl:columns-3' : 'sm:columns-2')}>
          {r.texts.map((t, i) => (
            <li key={i} className="mb-3 break-inside-avoid rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 break-words whitespace-pre-wrap text-slate-800">
              {t}
            </li>
          ))}
        </ul>
      )}
      {!big && r.voters.length > 0 && (
        <details className="mt-4 text-sm">
          <summary className="cursor-pointer text-slate-600">Who answered what</summary>
          <ul className="mt-2 divide-y divide-slate-100">
            {r.voters.map((v) => (
              <li key={v.user.id} className="flex gap-3 py-1.5">
                <span className="w-40 shrink-0 font-medium text-slate-800">{v.user.displayName}</span>
                <span className="min-w-0 break-words text-slate-600">{answerText(q, v.answer, matrix.data)}</span>
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  )
}

function RiskResult({ risk, matrix, big }: { risk: PollRiskResult; matrix: RiskMatrix; big?: boolean }) {
  const score = risk.likelihood * risk.impact
  const range = riskRange(risk)
  const apart = disagreement(risk)
  return (
    <div className={clsx('grid gap-6', big ? 'lg:grid-cols-[3fr_2fr] lg:text-lg' : 'md:grid-cols-[3fr_2fr]')}>
      <RiskGrid
        matrix={matrix}
        label="Answers per cell"
        compact={!big}
        selected={[risk.likelihood, risk.impact]}
        cell={(l, i) => <span className={clsx(big && 'block py-2 text-2xl')}>{risk.cells[l - 1]?.[i - 1] || '\u00a0'}</span>}
      />
      <div className="space-y-3">
        <p>
          <span className="block text-sm text-slate-500">Median</span>
          <span className="font-medium">
            {matrix.likelihood[risk.likelihood - 1]} × {matrix.impact[risk.impact - 1]}
          </span>{' '}
          <LevelBadge score={score} level={levelFor(matrix, score)} />
        </p>
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm text-slate-600">
          {(['likelihood', 'impact'] as const).map((k) => (
            <div key={k} className="contents">
              <dt>{k === 'likelihood' ? 'Likelihood' : 'Impact'}</dt>
              <dd className="tabular-nums">
                average {(k === 'likelihood' ? risk.averageLikelihood : risk.averageImpact).toFixed(1)}, answers {range[k][0] === range[k][1] ? range[k][0] : `${range[k][0]}–${range[k][1]}`}
              </dd>
            </div>
          ))}
        </dl>
        {apart.length > 0 && (
          <p className="flex gap-2 rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900">
            <MessagesSquare className="mt-0.5 size-4 shrink-0" aria-hidden />
            <span>People see the {apart.join(' and ')} differently. Talk it through before you settle the score.</span>
          </p>
        )}
      </div>
    </div>
  )
}

/** Saves the score the group agreed on to the risk, starting from the median. */
export function ApplyScore({ poll, question: q }: { poll: PollView; question: PollQuestion }) {
  const qc = useQueryClient()
  const matrix = useQuery(riskMatrixQuery)
  const [own, setOwn] = useState<{ likelihood?: number; impact?: number }>({})
  const apply = useMutation({
    mutationFn: (score: { likelihood: number; impact: number }) =>
      api<PollView>(`/polls/${poll.id}/questions/${q.id}/apply`, { method: 'POST', body: JSON.stringify(score) }),
    onSuccess: (p) => {
      pollChanged(qc, p)
      void itemsChanged(qc)
    },
  })
  const median = q.results?.risk
  if (!poll.canEdit || !matrix.data || !median || !q.risk?.key) return null
  const m = matrix.data
  const likelihood = own.likelihood ?? median.likelihood
  const impact = own.impact ?? median.impact
  const { appliedLikelihood: al, appliedImpact: ai } = q.risk
  return (
    <div className="mt-4 rounded-xl border border-slate-200 bg-slate-50 p-3 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">
          Save as {q.residual ? 'residual' : 'inherent'} risk on {q.risk.key}
        </span>
        <Select aria-label="Agreed likelihood" value={likelihood} onChange={(e) => setOwn({ ...own, likelihood: Number(e.target.value) })}>
          {m.likelihood.map((l, i) => (
            <option key={i} value={i + 1}>
              {i + 1} {l}
            </option>
          ))}
        </Select>
        <span aria-hidden>×</span>
        <Select aria-label="Agreed impact" value={impact} onChange={(e) => setOwn({ ...own, impact: Number(e.target.value) })}>
          {m.impact.map((l, i) => (
            <option key={i} value={i + 1}>
              {i + 1} {l}
            </option>
          ))}
        </Select>
        <LevelBadge score={likelihood * impact} level={levelFor(m, likelihood * impact)} />
        <Button onClick={() => apply.mutate({ likelihood, impact })} disabled={apply.isPending}>
          Save to risk
        </Button>
      </div>
      <p className="mt-1.5 text-xs text-slate-500">
        {al && ai ? `Saved to the risk: ${m.likelihood[al - 1] ?? al} × ${m.impact[ai - 1] ?? ai}. ` : ''}
        If the risk is accepted, a new score asks for approval again.
      </p>
      <ErrorText error={apply.error} />
    </div>
  )
}
