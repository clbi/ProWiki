import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { ArrowDown, ArrowUp, ExternalLink, Pencil, Plus, Presentation, ShieldAlert, Trash2, X } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { ApplyScore, PollStateBadge, QrCode, QuestionResults } from '../components/PollBits'
import { LevelBadge } from '../components/RiskBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api } from '../lib/api'
import {
  formatCode,
  joinUrl,
  pollChanged,
  type PollInput,
  type PollQuestion,
  type PollQuestionInput,
  type PollQuestionType,
  pollQuery,
  pollsQuery,
  type PollView,
  questionInput,
  questionTypeLabel,
  questionTypes,
} from '../lib/polls'
import { riskRegisterQuery } from '../lib/risks'
import { spaceQuery } from '../lib/spaces'

/** The polls of a space. */
export function Polls({ spaceKey }: { spaceKey: string }) {
  const polls = useQuery(pollsQuery(spaceKey))
  const space = useQuery(spaceQuery(spaceKey))
  const navigate = useNavigate()
  const [title, setTitle] = useState<string | null>(null)
  const canEdit = space.data?.myRole === 'admin' || space.data?.myRole === 'editor'
  const create = useMutation({
    mutationFn: (body: PollInput) => api<PollView>(`/spaces/${spaceKey}/polls`, { method: 'POST', body: JSON.stringify(body) }),
    onSuccess: (p) => navigate({ to: '/spaces/$key/polls/$pollId', params: { key: spaceKey, pollId: p.id } }),
  })
  return (
    <div className="mx-auto max-w-4xl">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">Polls</h1>
        <Link to="/vote" className="ml-auto text-sm text-brand-700 hover:underline">
          Join with a code
        </Link>
        {canEdit && title === null && (
          <Button onClick={() => setTitle('')}>
            <Plus className="size-4" aria-hidden /> New poll
          </Button>
        )}
      </div>
      {title !== null && (
        <form
          className="mt-4 flex flex-wrap gap-2 rounded-lg border border-slate-200 bg-white p-3"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate({ title })
          }}
        >
          <Input autoFocus aria-label="Title" placeholder="Title, such as Risk workshop Q1" value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} className="min-w-56 flex-1" />
          <Button type="submit" disabled={!title.trim() || create.isPending}>
            Create
          </Button>
          <Button type="button" variant="secondary" onClick={() => setTitle(null)}>
            Cancel
          </Button>
          <ErrorText error={create.error} />
        </form>
      )}
      <ErrorText error={polls.error} />
      <ul className="mt-4 space-y-2">
        {polls.data?.map((p) => (
          <li key={p.id}>
            <Link
              to="/spaces/$key/polls/$pollId"
              params={{ key: spaceKey, pollId: p.id }}
              className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-slate-200 bg-white p-4 hover:border-brand-500 hover:shadow-sm"
            >
              <span className="font-medium text-slate-800">{p.title}</span>
              <PollStateBadge state={p.state} />
              <span className="text-sm text-slate-500 sm:ml-auto">
                {p.questionCount} {p.questionCount === 1 ? 'question' : 'questions'} · {p.participants} answered · {new Date(p.createdAt).toLocaleDateString()}
              </span>
            </Link>
          </li>
        ))}
      </ul>
      {polls.data?.length === 0 && title === null && (
        <p className="mt-6 rounded-lg border border-dashed border-slate-300 p-6 text-center text-sm text-slate-500">
          {canEdit ? 'No polls yet. Create one to vote between options or score risks together.' : 'No polls have started yet.'}
        </p>
      )}
    </div>
  )
}

function usePollChange(poll: PollView) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (c: { method: string; path?: string; body?: unknown }) =>
      api<PollView>(`/polls/${poll.id}${c.path ?? ''}`, { method: c.method, body: c.body === undefined ? undefined : JSON.stringify(c.body) }),
    onSuccess: (p) => pollChanged(qc, p),
  })
}

/** One poll: its settings, questions and results, and the way in to presenting and answering it. */
export function PollScreen({ spaceKey, id }: { spaceKey: string; id: string }) {
  const poll = useQuery(pollQuery(id))
  if (!poll.data) return poll.error ? <p className="text-slate-600">This poll does not exist, or it has not started.</p> : null
  return <PollBody poll={poll.data} spaceKey={spaceKey} />
}

function PollBody({ poll, spaceKey }: { poll: PollView; spaceKey: string }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const change = usePollChange(poll)
  const [adding, setAdding] = useState<'question' | 'risks' | null>(null)
  const [editing, setEditing] = useState(false)
  const remove = useMutation({
    mutationFn: () => api(`/polls/${poll.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['polls', 'space'] })
      return navigate({ to: '/spaces/$key/polls', params: { key: spaceKey } })
    },
  })
  const setState = (state: 'open' | 'closed') => change.mutate({ method: 'PUT', path: '/state', body: { state } })
  const move = (i: number, by: number) => {
    const ids = poll.questions.map((q) => q.id)
    ;[ids[i], ids[i + by]] = [ids[i + by], ids[i]]
    change.mutate({ method: 'PUT', path: '/question-order', body: { questions: ids } })
  }
  return (
    <div className="mx-auto max-w-4xl">
      <Link to="/spaces/$key/polls" params={{ key: spaceKey }} className="text-sm text-slate-500 hover:underline">
        Polls
      </Link>
      <div className="mt-1 flex flex-wrap items-center gap-2">
        <h1 className="text-2xl font-semibold tracking-tight">{poll.title}</h1>
        <PollStateBadge state={poll.state} />
        {poll.canEdit && (
          <div className="ml-auto flex flex-wrap items-center gap-2">
            {poll.state === 'open' ? (
              <Button variant="secondary" onClick={() => setState('closed')}>
                Close poll
              </Button>
            ) : (
              <Button variant="secondary" disabled={poll.questions.length === 0} onClick={() => setState('open')}>
                {poll.state === 'draft' ? 'Start' : 'Reopen'}
              </Button>
            )}
            {poll.questions.length > 0 && (
              <Link to="/present/$pollId" params={{ pollId: poll.id }} className="inline-flex items-center gap-1.5 rounded-md bg-brand-600 px-3.5 py-1.5 text-sm font-medium text-white hover:bg-brand-700">
                <Presentation className="size-4" aria-hidden /> Present
              </Link>
            )}
          </div>
        )}
      </div>
      {poll.description && <p className="mt-2 whitespace-pre-wrap text-slate-700">{poll.description}</p>}
      <ErrorText error={change.error ?? remove.error} />

      <section className="mt-4 flex flex-wrap items-center gap-5 rounded-lg border border-slate-200 bg-white p-4" aria-label="Join">
        <QrCode text={joinUrl(poll.code)} className="size-24" />
        <div className="min-w-0 flex-1 basis-56 text-sm break-words text-slate-600">
          <p className="font-mono text-2xl font-semibold text-slate-900">{formatCode(poll.code)}</p>
          <Link to="/vote/$code" params={{ code: poll.code }} className="mt-1 inline-flex items-center gap-1 text-brand-700 hover:underline">
            {joinUrl(poll.code)} <ExternalLink className="size-3.5" aria-hidden />
          </Link>
          <p className="mt-1">
            {poll.pace === 'live' ? 'Live: everyone answers the question you are on' : 'Self-paced: people answer all questions when it suits them'} ·{' '}
            {poll.access === 'space' ? 'for people with access to this space' : 'for anyone signed in who has the code'} · {poll.anonymous ? 'anonymous' : 'names shown to editors'}
          </p>
        </div>
        {poll.canEdit && !editing && (
          <Button variant="secondary" className="ml-auto" onClick={() => setEditing(true)}>
            <Pencil className="size-4" aria-hidden /> Edit
          </Button>
        )}
      </section>
      {editing && (
        <PollSettings
          poll={poll}
          onSave={(body) => change.mutateAsync({ method: 'PATCH', body }).then(() => setEditing(false), () => {})}
          onCancel={() => setEditing(false)}
          onDelete={() => window.confirm('Delete this poll with all its answers?') && remove.mutate()}
        />
      )}

      <ol className="mt-6 space-y-3">
        {poll.questions.map((q, i) => (
          <QuestionCard key={q.id} poll={poll} question={q} index={i} onMove={move} />
        ))}
      </ol>
      {poll.questions.length === 0 && !adding && (
        <p className="rounded-lg border border-dashed border-slate-300 p-6 text-center text-sm text-slate-500">No questions yet.</p>
      )}
      {poll.canEdit && (
        <div className="mt-4">
          {adding === 'question' && (
            <QuestionForm
              onSave={(q) => change.mutateAsync({ method: 'POST', path: '/questions', body: { questions: [q] } }).then(() => setAdding(null), () => {})}
              onCancel={() => setAdding(null)}
              error={change.error}
            />
          )}
          {adding === 'risks' && (
            <RiskPicker
              used={poll.questions.map((q) => q.risk?.key ?? '')}
              onAdd={(questions) => change.mutateAsync({ method: 'POST', path: '/questions', body: { questions } }).then(() => setAdding(null), () => {})}
              onCancel={() => setAdding(null)}
            />
          )}
          {!adding && (
            <div className="flex gap-2">
              <Button variant="secondary" onClick={() => setAdding('question')}>
                <Plus className="size-4" aria-hidden /> Add question
              </Button>
              <Button variant="secondary" onClick={() => setAdding('risks')}>
                <ShieldAlert className="size-4" aria-hidden /> Add risks to score
              </Button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

function PollSettings({ poll, onSave, onCancel, onDelete }: { poll: PollView; onSave: (p: PollInput) => void; onCancel: () => void; onDelete: () => void }) {
  const [v, setV] = useState({ title: poll.title, description: poll.description, pace: poll.pace, access: poll.access, anonymous: poll.anonymous })
  return (
    <form
      className="mt-3 grid gap-3 rounded-lg border border-slate-200 bg-white p-4 text-sm sm:grid-cols-2"
      onSubmit={(e) => {
        e.preventDefault()
        onSave(v)
      }}
    >
      <label className="sm:col-span-2">
        Title
        <Input className="mt-1 w-full" value={v.title} maxLength={200} onChange={(e) => setV({ ...v, title: e.target.value })} />
      </label>
      <label className="sm:col-span-2">
        Description
        <textarea
          rows={2}
          maxLength={2000}
          className="mt-1 w-full rounded-md border border-slate-300 bg-white px-3 py-1.5"
          value={v.description}
          onChange={(e) => setV({ ...v, description: e.target.value })}
        />
      </label>
      <label>
        Pace
        <Select className="mt-1 w-full" value={v.pace} onChange={(e) => setV({ ...v, pace: e.target.value as PollView['pace'] })}>
          <option value="live">Live, one question at a time</option>
          <option value="self">Self-paced, all questions at once</option>
        </Select>
      </label>
      <label>
        Who can answer
        <Select className="mt-1 w-full" value={v.access} onChange={(e) => setV({ ...v, access: e.target.value as PollView['access'] })}>
          <option value="space">People with access to this space</option>
          <option value="signed_in">Anyone signed in who has the code</option>
        </Select>
      </label>
      <label className="flex items-center gap-2 sm:col-span-2">
        <input type="checkbox" checked={v.anonymous} disabled={poll.participants > 0} onChange={(e) => setV({ ...v, anonymous: e.target.checked })} />
        Anonymous: nobody sees who answered what
        {poll.participants > 0 && <span className="text-slate-500">(fixed once people have answered)</span>}
      </label>
      <div className="flex gap-2 sm:col-span-2">
        <Button type="submit" disabled={!v.title.trim()}>
          Save
        </Button>
        <Button type="button" variant="secondary" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="button" variant="danger" className="ml-auto" onClick={onDelete}>
          <Trash2 className="size-4" aria-hidden /> Delete poll
        </Button>
      </div>
    </form>
  )
}

function QuestionCard({ poll, question: q, index, onMove }: { poll: PollView; question: PollQuestion; index: number; onMove: (i: number, by: number) => void }) {
  const change = usePollChange(poll)
  const [editing, setEditing] = useState(false)
  // Editors can always look at the votes, but have to ask while voting is on.
  const [peek, setPeek] = useState(false)
  const shown = q.results && (peek || q.revealed || poll.state === 'closed')
  const path = `/questions/${q.id}`
  if (editing) {
    return (
      <li>
        <QuestionForm
          question={q}
          onSave={(body) => change.mutateAsync({ method: 'PUT', path, body }).then(() => setEditing(false), () => {})}
          onCancel={() => setEditing(false)}
          error={change.error}
        />
      </li>
    )
  }
  const icon = 'rounded p-1.5 text-slate-500 hover:bg-slate-100 disabled:opacity-30'
  return (
    <li className="rounded-lg border border-slate-200 bg-white p-4">
      <div className="flex items-start gap-3">
        <span className="mt-0.5 text-sm text-slate-400 tabular-nums">{index + 1}</span>
        <div className="min-w-0 flex-1">
          <h2 className="font-medium break-words text-slate-900">{q.prompt}</h2>
          <p className="mt-0.5 text-sm text-slate-500">
            {questionTypeLabel(q.type)}
            {q.type === 'risk' && (q.residual ? ', residual' : ', inherent')}
            {q.risk?.key && (
              <>
                {' · '}
                <Link to="/spaces/$key/items/$itemKey" params={{ key: q.risk.key.replace(/-\d+$/, ''), itemKey: q.risk.key }} className="font-mono text-xs text-brand-700 hover:underline">
                  {q.risk.key}
                </Link>
              </>
            )}
            {' · '}
            {q.votes} {q.votes === 1 ? 'answer' : 'answers'}
          </p>
          {q.description && <p className="mt-1 text-sm whitespace-pre-wrap text-slate-700">{q.description}</p>}
        </div>
        {poll.canEdit && (
          <div className="flex shrink-0">
            <button type="button" className={icon} title="Move up" disabled={index === 0} onClick={() => onMove(index, -1)}>
              <ArrowUp className="size-4" aria-hidden />
              <span className="sr-only">Move up</span>
            </button>
            <button type="button" className={icon} title="Move down" disabled={index === poll.questions.length - 1} onClick={() => onMove(index, 1)}>
              <ArrowDown className="size-4" aria-hidden />
              <span className="sr-only">Move down</span>
            </button>
            <button type="button" className={icon} title="Edit question" onClick={() => setEditing(true)}>
              <Pencil className="size-4" aria-hidden />
              <span className="sr-only">Edit question</span>
            </button>
            <button
              type="button"
              className={icon}
              title="Remove question"
              onClick={() => (q.votes === 0 || window.confirm('Remove this question and its answers?')) && change.mutate({ method: 'DELETE', path })}
            >
              <Trash2 className="size-4" aria-hidden />
              <span className="sr-only">Remove question</span>
            </button>
          </div>
        )}
      </div>
      {!shown && q.options.length > 0 && (
        <ul className="mt-2 ml-6 list-disc pl-4 text-sm text-slate-700">
          {q.options.map((o) => (
            <li key={o.id}>{o.text}</li>
          ))}
        </ul>
      )}
      {shown && (
        <div className="mt-4 sm:ml-6">
          <QuestionResults question={q} />
          <ApplyScore poll={poll} question={q} />
        </div>
      )}
      {poll.canEdit && q.votes > 0 && (
        <div className="mt-3 flex gap-2 sm:ml-6">
          {!q.revealed && poll.state !== 'closed' && (
            <Button variant="secondary" onClick={() => setPeek(!peek)}>
              {peek ? 'Hide votes' : 'Look at votes'}
            </Button>
          )}
          <Button variant="danger" onClick={() => window.confirm('Clear all answers to this question?') && change.mutate({ method: 'DELETE', path: `${path}/votes` })}>
            Clear answers
          </Button>
        </div>
      )}
      <ErrorText error={change.error} />
    </li>
  )
}

const emptyOptions = [
  { id: '', text: '' },
  { id: '', text: '' },
]

/** Makes or changes a question. Once people have answered, only its text can change. */
function QuestionForm({ question, onSave, onCancel, error }: { question?: PollQuestion; onSave: (q: PollQuestionInput) => void; onCancel: () => void; error: unknown }) {
  const [v, setV] = useState<PollQuestionInput>(() => (question ? questionInput(question) : { type: 'choice', prompt: '', description: '', options: emptyOptions, maxChoices: 1, scaleMax: 5 }))
  const locked = (question?.votes ?? 0) > 0
  const options = v.options ?? []
  const filled = options.filter((o) => o.text.trim())
  const hasOptions = v.type === 'choice' || v.type === 'rating'
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!hasOptions) return onSave({ ...v, options: [], maxChoices: 1, scaleMax: 5 })
    onSave({ ...v, options: filled, maxChoices: v.type === 'choice' ? Math.min(v.maxChoices ?? 1, filled.length) : 1 })
  }
  return (
    <form onSubmit={submit} className="space-y-3 rounded-lg border border-brand-200 bg-white p-4 text-sm">
      {!question && (
        <label className="block">
          Type
          <Select className="mt-1 block w-full" value={v.type} onChange={(e) => setV({ ...v, type: e.target.value as PollQuestionType })}>
            {questionTypes
              .filter((t) => t.value !== 'risk')
              .map((t) => (
                <option key={t.value} value={t.value}>
                  {t.label}: {t.hint}
                </option>
              ))}
          </Select>
        </label>
      )}
      <label className="block">
        Question
        <Input autoFocus className="mt-1 w-full" value={v.prompt} maxLength={500} onChange={(e) => setV({ ...v, prompt: e.target.value })} />
      </label>
      <label className="block">
        Description (optional)
        <Input className="mt-1 w-full" value={v.description ?? ''} maxLength={2000} onChange={(e) => setV({ ...v, description: e.target.value })} />
      </label>
      {locked && <p className="text-slate-500">People have already answered, so only the text can change. Clear the answers to change the rest.</p>}
      {hasOptions && !locked && (
        <fieldset className="space-y-2">
          <legend className="mb-1">{v.type === 'choice' ? 'Options' : 'What to rate'}</legend>
          {options.map((o, i) => (
            <div key={i} className="flex gap-2">
              <Input
                aria-label={`Option ${i + 1}`}
                className="flex-1"
                value={o.text}
                maxLength={200}
                onChange={(e) => setV({ ...v, options: options.map((x, j) => (j === i ? { ...x, text: e.target.value } : x)) })}
              />
              <button type="button" className="px-1 text-slate-400 hover:text-slate-700" title="Remove option" onClick={() => setV({ ...v, options: options.filter((_, j) => j !== i) })}>
                <X className="size-4" aria-hidden />
                <span className="sr-only">Remove option {i + 1}</span>
              </button>
            </div>
          ))}
          {options.length < 20 && (
            <Button type="button" variant="secondary" onClick={() => setV({ ...v, options: [...options, { id: '', text: '' }] })}>
              <Plus className="size-4" aria-hidden /> Add option
            </Button>
          )}
        </fieldset>
      )}
      {v.type === 'choice' && !locked && filled.length > 1 && (
        <label className="flex items-center gap-2">
          Each person can pick up to
          <Select value={Math.min(v.maxChoices ?? 1, filled.length)} onChange={(e) => setV({ ...v, maxChoices: Number(e.target.value) })}>
            {filled.map((_, i) => (
              <option key={i} value={i + 1}>
                {i + 1}
              </option>
            ))}
          </Select>
        </label>
      )}
      {v.type === 'rating' && !locked && (
        <label className="flex items-center gap-2">
          Scale from 1 to
          <Select value={v.scaleMax} onChange={(e) => setV({ ...v, scaleMax: Number(e.target.value) })}>
            {[3, 4, 5, 6, 7, 10].concat([3, 4, 5, 6, 7, 10].includes(v.scaleMax ?? 5) ? [] : [v.scaleMax ?? 5]).map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </Select>
        </label>
      )}
      {v.type === 'risk' && !locked && <ResidualSelect value={!!v.residual} onChange={(residual) => setV({ ...v, residual })} />}
      <ErrorText error={error} />
      <div className="flex gap-2">
        <Button type="submit" disabled={!v.prompt.trim() || (hasOptions && filled.length < (v.type === 'choice' ? 2 : 1))}>
          {question ? 'Save' : 'Add'}
        </Button>
        <Button type="button" variant="secondary" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function ResidualSelect({ value, onChange }: { value: boolean; onChange: (residual: boolean) => void }) {
  return (
    <label className="flex flex-wrap items-center gap-2">
      Score the
      <Select value={value ? 'residual' : 'inherent'} onChange={(e) => onChange(e.target.value === 'residual')}>
        <option value="inherent">inherent risk, before treatment</option>
        <option value="residual">residual risk, after treatment</option>
      </Select>
    </label>
  )
}

/** Picks risks from the register; each becomes a question. */
function RiskPicker({ used, onAdd, onCancel }: { used: string[]; onAdd: (q: PollQuestionInput[]) => void; onCancel: () => void }) {
  const register = useQuery(riskRegisterQuery('', true))
  const [q, setQ] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [residual, setResidual] = useState(false)
  const risks = register.data?.risks ?? []
  const shown = risks.filter((r) => `${r.key} ${r.title} ${r.category}`.toLowerCase().includes(q.toLowerCase()))
  return (
    <form
      className="space-y-3 rounded-lg border border-brand-200 bg-white p-4 text-sm"
      onSubmit={(e) => {
        e.preventDefault()
        onAdd(risks.filter((r) => picked.includes(r.key)).map((r) => ({ type: 'risk', prompt: r.title, risk: r.key, residual })))
      }}
    >
      <Input autoFocus aria-label="Filter risks" placeholder="Filter risks" className="w-full" value={q} onChange={(e) => setQ(e.target.value)} />
      <ul className="max-h-72 divide-y divide-slate-100 overflow-y-auto rounded-md border border-slate-200">
        {shown.map((r) => (
          <li key={r.key}>
            <label className="flex cursor-pointer items-center gap-3 px-3 py-2 hover:bg-slate-50">
              <input type="checkbox" checked={picked.includes(r.key)} onChange={(e) => setPicked(e.target.checked ? [...picked, r.key] : picked.filter((k) => k !== r.key))} />
              <span className="font-mono text-xs whitespace-nowrap text-slate-500">{r.key}</span>
              <span className="min-w-0 flex-1 text-slate-800">
                {r.title}
                {used.includes(r.key) && <span className="text-slate-400"> (already in the poll)</span>}
              </span>
              <LevelBadge score={residual ? r.residualScore : r.inherentScore} level={residual ? r.residualLevel : r.inherentLevel} />
            </label>
          </li>
        ))}
        {shown.length === 0 && <li className="p-4 text-center text-slate-500">{register.isPending ? 'Loading…' : 'No open risks that you can see match.'}</li>}
      </ul>
      <ResidualSelect value={residual} onChange={setResidual} />
      <p className="text-slate-500">Everyone who answers sees the title of the risk, also people without access to it.</p>
      <div className="flex gap-2">
        <Button type="submit" disabled={picked.length === 0}>
          Add {picked.length || ''} {picked.length === 1 ? 'risk' : 'risks'}
        </Button>
        <Button type="button" variant="secondary" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  )
}
