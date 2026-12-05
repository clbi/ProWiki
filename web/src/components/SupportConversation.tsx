import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { BookPlus, CircleAlert, Clock, Inbox, Lightbulb, Mail, Send, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { api } from '../lib/api'
import type { Conversation, FAQInput, ReplyInput, SupportMessage, SupportSuggestions } from '../lib/api.gen'
import { joinAddresses, splitAddresses, waitingStatus } from '../lib/support'
import { Button, ErrorText, Input, Select } from './ui'

type Props = { itemKey: string; spaceKey: string; statuses: string[]; currentStatus: string; onChanged: () => void }

/** The email conversation of a support ticket, and the reply form. */
export function SupportConversation({ itemKey, spaceKey, statuses, currentStatus, onChanged }: Props) {
  const key = ['items', itemKey, 'conversation']
  const conv = useQuery({
    queryKey: key,
    queryFn: () => api<Conversation>(`/items/${itemKey}/conversation`),
    // Replies are sent in the background: check until they are out.
    refetchInterval: (q) => (q.state.data?.messages.some((m) => m.status === 'queued') ? 3000 : false),
  })
  if (!conv.data) return null
  const { messages, canReply } = conv.data
  return (
    <section className="mt-6" aria-label="Conversation">
      <h2 className="mb-2 flex items-center gap-2 text-sm font-semibold text-slate-700">
        <Mail className="size-4" aria-hidden /> Conversation
      </h2>
      {messages.length === 0 && <p className="text-sm text-slate-500">No emails yet. A reply goes to the requester and starts the conversation.</p>}
      <ol className="space-y-3">
        {messages.map((m) => (
          <MessageCard key={m.id} m={m} />
        ))}
      </ol>
      {canReply && <ReplyForm itemKey={itemKey} spaceKey={spaceKey} conv={conv.data} statuses={statuses} currentStatus={currentStatus} onChanged={onChanged} />}
    </section>
  )
}

function MessageCard({ m }: { m: SupportMessage }) {
  const [showQuoted, setShowQuoted] = useState(false)
  const out = m.direction === 'out'
  return (
    <li
      className={clsx('rounded-lg border p-3 text-sm', out ? 'ml-6 border-brand-200 bg-brand-50/50' : 'mr-6 border-slate-200 bg-white', m.auto && 'opacity-70')}
    >
      <div className="flex flex-wrap items-baseline gap-x-2 text-xs text-slate-500">
        <span className="font-medium text-slate-800">{out ? (m.author?.displayName ?? m.fromName) : m.fromName || m.from}</span>
        {!out && m.fromName && <span>{m.from}</span>}
        {out && <span>to {joinAddresses([...m.to, ...m.cc])}</span>}
        {!out && m.cc.length > 0 && <span>cc {joinAddresses(m.cc)}</span>}
        {m.auto && <span className="rounded bg-slate-100 px-1">automatic reply</span>}
        <time className="ml-auto" dateTime={m.createdAt}>
          {new Date(m.sentAt ?? m.createdAt).toLocaleString()}
        </time>
      </div>
      <p className="mt-2 whitespace-pre-wrap break-words text-slate-800">{m.body}</p>
      {m.quoted && (
        <button type="button" className="mt-1 text-xs text-slate-500 hover:underline" onClick={() => setShowQuoted(!showQuoted)} aria-expanded={showQuoted}>
          {showQuoted ? 'Hide quoted text' : 'Show quoted text'}
        </button>
      )}
      {showQuoted && <p className="mt-1 border-l-2 border-slate-200 pl-2 text-xs whitespace-pre-wrap break-words text-slate-500">{m.quoted}</p>}
      {out && m.status !== 'sent' && (
        <p className={clsx('mt-2 flex items-center gap-1 text-xs', m.status === 'failed' ? 'text-red-700' : 'text-slate-500')}>
          {m.status === 'failed' ? <CircleAlert className="size-3.5" aria-hidden /> : <Clock className="size-3.5" aria-hidden />}
          {m.status === 'failed' ? `Not sent: ${m.error}` : m.error ? `Sending… ${m.error}` : 'Sending…'}
        </p>
      )}
    </li>
  )
}

function ReplyForm({
  itemKey,
  spaceKey,
  conv,
  statuses,
  currentStatus,
  onChanged,
}: { itemKey: string; spaceKey: string; conv: Conversation } & Omit<Props, 'itemKey' | 'spaceKey'>) {
  const qc = useQueryClient()
  const [to, setTo] = useState(joinAddresses(conv.defaults.to))
  const [cc, setCc] = useState(joinAddresses(conv.defaults.cc))
  const [body, setBody] = useState('')
  const [mailboxId, setMailboxId] = useState(conv.defaults.mailboxId)
  const [status, setStatus] = useState(waitingStatus(statuses, currentStatus))
  const [instructions, setInstructions] = useState('')
  const [panel, setPanel] = useState<'' | 'help' | 'faq'>('')
  const send = useMutation({
    mutationFn: () => {
      const input: ReplyInput = { to: splitAddresses(to), cc: splitAddresses(cc), body, mailboxId, status }
      return api<SupportMessage>(`/items/${itemKey}/replies`, { method: 'POST', body: JSON.stringify(input) })
    },
    onSuccess: () => {
      setBody('')
      qc.invalidateQueries({ queryKey: ['items', itemKey, 'conversation'] })
      onChanged()
    },
  })
  const draft = useMutation({
    mutationFn: () =>
      api<{ draft: string; sources: SupportSuggestions }>(`/items/${itemKey}/reply-draft`, { method: 'POST', body: JSON.stringify({ instructions }) }),
    onSuccess: (r) => setBody(r.draft),
  })
  const insert = (text: string) => setBody((b) => (b.trim() ? b.trimEnd() + '\n\n' + text : text))

  if (conv.mailboxes.length === 0) {
    return (
      <p className="mt-4 flex items-center gap-2 rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm">
        <Inbox className="size-4 shrink-0" aria-hidden /> Connect a mailbox in the space settings (Mailboxes) to send replies from here.
      </p>
    )
  }
  return (
    <div className="mt-4 space-y-2 rounded-lg border border-slate-200 bg-white p-3 text-sm">
      <form
        className="space-y-2"
        onSubmit={(e) => {
          e.preventDefault()
          send.mutate()
        }}
      >
        <div className="grid gap-2 sm:grid-cols-[3rem_1fr] sm:items-center">
          <label htmlFor="reply-to" className="font-medium">
            To
          </label>
          <Input id="reply-to" value={to} onChange={(e) => setTo(e.target.value)} required placeholder="customer@example.com" />
          <label htmlFor="reply-cc" className="font-medium">
            Cc
          </label>
          <Input id="reply-cc" value={cc} onChange={(e) => setCc(e.target.value)} placeholder="Separate addresses with commas" />
          {conv.mailboxes.length > 1 && (
            <>
              <label htmlFor="reply-from" className="font-medium">
                From
              </label>
              <Select id="reply-from" value={mailboxId} onChange={(e) => setMailboxId(e.target.value)}>
                {conv.mailboxes.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.name} &lt;{m.address}&gt;
                  </option>
                ))}
              </Select>
            </>
          )}
        </div>
        <label className="sr-only" htmlFor="reply-body">
          Reply
        </label>
        <textarea
          id="reply-body"
          value={body}
          onChange={(e) => setBody(e.target.value)}
          rows={8}
          required
          placeholder="Write your reply. The mailbox signature is added."
          className="block w-full rounded-md border border-slate-300 px-3 py-2 focus:border-brand-500 focus:ring-1 focus:ring-brand-500 focus:outline-none"
        />
        {conv.aiDrafts && (
          <div className="flex flex-wrap items-center gap-2">
            <Input
              value={instructions}
              onChange={(e) => setInstructions(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault()
                  draft.mutate()
                }
              }}
              placeholder="Optional: what the reply should say"
              aria-label="Instructions for the AI draft"
              className="min-w-0 flex-1"
            />
            <Button type="button" variant="secondary" onClick={() => draft.mutate()} disabled={draft.isPending}>
              <Sparkles className="size-4" aria-hidden /> {draft.isPending ? 'Drafting…' : body.trim() ? 'Draft again with AI' : 'Draft with AI'}
            </Button>
          </div>
        )}
        {draft.data && (
          <p className="text-xs text-slate-500">
            AI draft based on {draft.data.sources.articles.length} FAQ {draft.data.sources.articles.length === 1 ? 'article' : 'articles'} and{' '}
            {draft.data.sources.tickets.length} earlier {draft.data.sources.tickets.length === 1 ? 'answer' : 'answers'}. Check it before you send.
          </p>
        )}
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" disabled={send.isPending || !body.trim()}>
            <Send className="size-4" aria-hidden /> {send.isPending ? 'Sending…' : 'Send reply'}
          </Button>
          <label className="flex items-center gap-1.5 text-slate-600">
            and set status
            <Select value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Status after sending">
              <option value="">(keep {currentStatus})</option>
              {statuses
                .filter((s) => s !== currentStatus)
                .map((s) => (
                  <option key={s} value={s}>
                    {s}
                  </option>
                ))}
            </Select>
          </label>
          <span className="ml-auto flex gap-2">
            <Button type="button" variant="secondary" aria-expanded={panel === 'help'} onClick={() => setPanel(panel === 'help' ? '' : 'help')}>
              <Lightbulb className="size-4" aria-hidden /> Suggested answers
            </Button>
            <Button type="button" variant="secondary" aria-expanded={panel === 'faq'} onClick={() => setPanel(panel === 'faq' ? '' : 'faq')}>
              <BookPlus className="size-4" aria-hidden /> Save as FAQ
            </Button>
          </span>
        </div>
        <ErrorText error={send.error ?? draft.error} />
      </form>
      {panel === 'help' && <Suggestions itemKey={itemKey} spaceKey={spaceKey} onInsert={insert} />}
      {panel === 'faq' && <SaveFAQ itemKey={itemKey} spaceKey={spaceKey} onDone={() => setPanel('')} />}
    </div>
  )
}

function Suggestions({ itemKey, spaceKey, onInsert }: { itemKey: string; spaceKey: string; onInsert: (text: string) => void }) {
  const s = useQuery({ queryKey: ['items', itemKey, 'suggestions'], queryFn: () => api<SupportSuggestions>(`/items/${itemKey}/suggestions`) })
  if (!s.data) return <p className="text-slate-500">Looking for answers…</p>
  if (s.data.articles.length === 0 && s.data.tickets.length === 0) {
    return (
      <p className="text-slate-500">
        No FAQ article or earlier answer matches.{' '}
        <Link to="/spaces/$key/faq" params={{ key: spaceKey }} className="text-brand-700 hover:underline">
          Browse the FAQ
        </Link>
      </p>
    )
  }
  return (
    <div className="space-y-3 border-t border-slate-100 pt-3">
      {s.data.articles.length > 0 && (
        <div>
          <h3 className="text-xs font-semibold text-slate-500 uppercase">FAQ</h3>
          <ul className="mt-1 space-y-2">
            {s.data.articles.map((a) => (
              <li key={a.pageId} className="rounded-md bg-slate-50 p-2">
                <div className="flex items-center gap-2">
                  <Link to="/spaces/$key/pages/$pageId" params={{ key: spaceKey, pageId: a.pageId }} className="font-medium text-brand-700 hover:underline">
                    {a.title}
                  </Link>
                  <button type="button" className="ml-auto text-xs text-brand-700 hover:underline" onClick={() => onInsert(a.text)}>
                    Insert
                  </button>
                </div>
                {a.snippet && <p className="mt-0.5 line-clamp-2 text-xs text-slate-600">{a.snippet}</p>}
              </li>
            ))}
          </ul>
        </div>
      )}
      {s.data.tickets.length > 0 && (
        <div>
          <h3 className="text-xs font-semibold text-slate-500 uppercase">Answered tickets</h3>
          <ul className="mt-1 space-y-2">
            {s.data.tickets.map((t) => (
              <li key={t.key} className="rounded-md bg-slate-50 p-2">
                <div className="flex items-center gap-2">
                  <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: t.key }} className="font-medium text-brand-700 hover:underline">
                    {t.key} {t.title}
                  </Link>
                  <span className="text-xs text-slate-500">{t.statusName}</span>
                  <button type="button" className="ml-auto text-xs text-brand-700 hover:underline" onClick={() => onInsert(t.answer)}>
                    Insert
                  </button>
                </div>
                <p className="mt-0.5 line-clamp-2 text-xs whitespace-pre-wrap text-slate-600">{t.answer}</p>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}

function SaveFAQ({ itemKey, spaceKey, onDone }: { itemKey: string; spaceKey: string; onDone: () => void }) {
  const defaults = useQuery({ queryKey: ['items', itemKey, 'faq'], queryFn: () => api<FAQInput>(`/items/${itemKey}/faq`) })
  if (!defaults.data) return null
  return <FAQForm key={itemKey} itemKey={itemKey} spaceKey={spaceKey} initial={defaults.data} onDone={onDone} />
}

function FAQForm({ itemKey, spaceKey, initial, onDone }: { itemKey: string; spaceKey: string; initial: FAQInput; onDone: () => void }) {
  const qc = useQueryClient()
  const [f, setF] = useState(initial)
  const save = useMutation({
    mutationFn: () => api<{ pageId: string }>(`/items/${itemKey}/faq`, { method: 'POST', body: JSON.stringify(f) }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['search'] })
      qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'pages'] })
    },
  })
  if (save.data) {
    return (
      <p className="border-t border-slate-100 pt-3 text-green-800">
        Saved to the FAQ.{' '}
        <Link to="/spaces/$key/pages/$pageId" params={{ key: spaceKey, pageId: save.data.pageId }} className="text-brand-700 hover:underline">
          Open the article
        </Link>
        <button type="button" className="ml-3 text-slate-500 hover:underline" onClick={onDone}>
          Close
        </button>
      </p>
    )
  }
  const area = 'block w-full rounded-md border border-slate-300 px-3 py-2 focus:border-brand-500 focus:ring-1 focus:ring-brand-500 focus:outline-none'
  return (
    <div className="space-y-2 border-t border-slate-100 pt-3">
      <p className="text-slate-600">Make an FAQ article from this ticket. Remove names and details that only concern this customer.</p>
      <label className="block">
        <span className="font-medium">Title</span>
        <Input value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} className="mt-1 block w-full" />
      </label>
      <label className="block">
        <span className="font-medium">Question</span>
        <textarea value={f.question} onChange={(e) => setF({ ...f, question: e.target.value })} rows={3} className={clsx(area, 'mt-1')} />
      </label>
      <label className="block">
        <span className="font-medium">Answer</span>
        <textarea value={f.answer} onChange={(e) => setF({ ...f, answer: e.target.value })} rows={5} className={clsx(area, 'mt-1')} />
      </label>
      <div className="flex gap-2">
        <Button type="button" onClick={() => save.mutate()} disabled={save.isPending}>
          Save article
        </Button>
        <Button type="button" variant="secondary" onClick={onDone}>
          Cancel
        </Button>
      </div>
      <ErrorText error={save.error} />
    </div>
  )
}
