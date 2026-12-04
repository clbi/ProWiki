import { useQuery } from '@tanstack/react-query'
import { useParams, useRouter } from '@tanstack/react-router'
import clsx from 'clsx'
import { Check, Loader2, RotateCcw, Send, Sparkles, X } from 'lucide-react'
import { type FormEvent, type MouseEvent, useEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import { type ChatContext, type ChatMessage, messageText, type Pending, sendChat, type ToolEvent } from '../lib/assistant'
import { Markdown } from './Markdown'

const storageKey = 'prowiki.assistant'

type Saved = { messages: ChatMessage[]; pending: Pending | null }

function load(): Saved {
  try {
    const s = JSON.parse(sessionStorage.getItem(storageKey) ?? '')
    if (Array.isArray(s.messages)) return s
  } catch {
    // nothing saved
  }
  return { messages: [], pending: null }
}

/** The in-app AI assistant: a button that opens a chat panel. */
export function Assistant() {
  const info = useQuery({ queryKey: ['assistant'], queryFn: () => api<{ enabled: boolean }>('/assistant'), staleTime: 60_000 })
  const [open, setOpen] = useState(false)
  if (!info.data?.enabled) return null
  return (
    <>
      {!open && (
        <button
          type="button"
          onClick={() => setOpen(true)}
          className="fixed right-6 bottom-6 z-30 flex items-center gap-2 rounded-full bg-brand-600 px-4 py-2.5 text-sm font-medium text-white shadow-lg hover:bg-brand-700"
        >
          <Sparkles className="size-4" aria-hidden /> Ask AI
        </button>
      )}
      {open && <ChatPanel onClose={() => setOpen(false)} />}
    </>
  )
}

function useChatContext(): ChatContext {
  const params = useParams({ strict: false }) as { key?: string; pageId?: string; itemKey?: string }
  return { spaceKey: params.key, pageId: params.pageId, itemKey: params.itemKey }
}

function ChatPanel({ onClose }: { onClose: () => void }) {
  const router = useRouter()
  const context = useChatContext()
  const [saved, setSaved] = useState<Saved>(load)
  const [input, setInput] = useState('')
  const [streaming, setStreaming] = useState('')
  const [tools, setTools] = useState<ToolEvent[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [decisions, setDecisions] = useState<Record<string, boolean>>({})
  const bottom = useRef<HTMLDivElement>(null)
  const abort = useRef<AbortController | null>(null)

  useEffect(() => {
    sessionStorage.setItem(storageKey, JSON.stringify(saved))
  }, [saved])
  useEffect(() => {
    bottom.current?.scrollIntoView({ block: 'end' })
  }, [saved, streaming, tools])
  useEffect(() => () => abort.current?.abort(), [])

  async function run(req: { messages: ChatMessage[]; pending?: Pending; decisions?: Record<string, boolean> }) {
    setBusy(true)
    setError('')
    setStreaming('')
    setTools([])
    abort.current = new AbortController()
    try {
      await sendChat(
        { ...req, context },
        {
          onText: (d) => setStreaming((s) => s + d),
          onTool: (e) => setTools((list) => [...list.filter((x) => x.id !== e.id), e]),
          onDone: (messages, pending) => {
            setSaved({ messages, pending })
            setDecisions({})
          },
          onError: setError,
        },
        abort.current.signal,
      )
    } catch (e) {
      if (!(e instanceof DOMException && e.name === 'AbortError')) setError(e instanceof Error ? e.message : 'Something went wrong')
    } finally {
      setBusy(false)
      setStreaming('')
      setTools([])
    }
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    const text = input.trim()
    if (!text || busy || saved.pending) return
    setInput('')
    const messages: ChatMessage[] = [...saved.messages, { role: 'user', content: [{ text }] }]
    setSaved({ messages, pending: null })
    void run({ messages })
  }

  function decide() {
    if (!saved.pending) return
    const pending = saved.pending
    setSaved({ ...saved, pending: null })
    void run({ messages: saved.messages, pending, decisions })
  }

  function reset() {
    abort.current?.abort()
    setSaved({ messages: [], pending: null })
    setError('')
  }

  // Links to ProWiki open in the app without losing the chat.
  function followLink(e: MouseEvent) {
    const a = (e.target as HTMLElement).closest('a')
    if (!a || e.metaKey || e.ctrlKey) return
    const url = new URL(a.href, window.location.href)
    if (url.origin !== window.location.origin) return
    e.preventDefault()
    void router.navigate({ to: url.pathname + url.search })
  }

  const shown = saved.messages.filter((m) => messageText(m))
  const proposals = saved.pending?.proposals ?? []
  const allDecided = proposals.every((p) => p.toolUseId in decisions)

  return (
    <aside
      aria-label="AI assistant"
      className="fixed top-0 right-0 bottom-0 z-30 flex w-[26rem] max-w-full flex-col border-l border-slate-200 bg-white shadow-xl"
    >
      <div className="flex h-14 items-center gap-2 border-b border-slate-200 px-4">
        <Sparkles className="size-4 text-brand-600" aria-hidden />
        <span className="font-semibold">Assistant</span>
        <button type="button" onClick={reset} title="New conversation" className="ml-auto rounded-md p-1.5 text-slate-500 hover:bg-slate-100">
          <RotateCcw className="size-4" aria-hidden />
          <span className="sr-only">New conversation</span>
        </button>
        <button type="button" onClick={onClose} title="Close" className="rounded-md p-1.5 text-slate-500 hover:bg-slate-100">
          <X className="size-4" aria-hidden />
          <span className="sr-only">Close</span>
        </button>
      </div>
      <div className="flex-1 space-y-3 overflow-y-auto p-4 text-sm" onClick={followLink}>
        {shown.length === 0 && !busy && (
          <p className="text-slate-500">
            Ask about pages, items, risks and controls, or ask me to create and update items. I only see what you can see, and I ask before I change
            anything.
          </p>
        )}
        {shown.map((m, i) => (
          <div key={i} className={clsx('rounded-lg px-3 py-2', m.role === 'user' ? 'ml-8 bg-brand-50 text-slate-800' : 'mr-4 bg-slate-50')}>
            {m.role === 'user' ? <p className="whitespace-pre-wrap">{messageText(m)}</p> : <Markdown text={messageText(m)} />}
          </div>
        ))}
        {tools.length > 0 && (
          <ul className="space-y-1 text-xs text-slate-500">
            {tools.map((t) => (
              <li key={t.id} className="flex items-center gap-1.5">
                {t.status === 'running' ? <Loader2 className="size-3 animate-spin" aria-hidden /> : <Check className="size-3" aria-hidden />}
                {t.title}
                {t.status === 'error' && <span className="text-red-600">failed</span>}
              </li>
            ))}
          </ul>
        )}
        {streaming && (
          <div className="mr-4 rounded-lg bg-slate-50 px-3 py-2">
            <Markdown text={streaming} />
          </div>
        )}
        {busy && !streaming && tools.length === 0 && <Loader2 className="size-4 animate-spin text-slate-400" aria-label="Thinking" />}
        {proposals.length > 0 && !busy && (
          <div className="space-y-2 rounded-lg border border-amber-200 bg-amber-50 p-3" role="group" aria-label="Proposed changes">
            <p className="font-medium">The assistant wants to make {proposals.length === 1 ? 'this change' : 'these changes'}:</p>
            {proposals.map((p) => (
              <div key={p.toolUseId} className="rounded-md border border-amber-200 bg-white p-2">
                <p className="font-medium">{p.title}</p>
                <dl className="mt-1 grid grid-cols-[auto_1fr] gap-x-2 text-xs">
                  {Object.entries(p.input).map(([k, v]) => (
                    <div key={k} className="contents">
                      <dt className="text-slate-500">{k}</dt>
                      <dd className="break-words whitespace-pre-wrap">{typeof v === 'string' ? v : JSON.stringify(v)}</dd>
                    </div>
                  ))}
                </dl>
                <div className="mt-2 flex gap-2">
                  <button
                    type="button"
                    aria-pressed={decisions[p.toolUseId] === true}
                    onClick={() => setDecisions({ ...decisions, [p.toolUseId]: true })}
                    className={clsx(
                      'rounded-md px-2.5 py-1 text-xs font-medium',
                      decisions[p.toolUseId] === true ? 'bg-green-600 text-white' : 'border border-slate-300 bg-white hover:bg-slate-50',
                    )}
                  >
                    Approve
                  </button>
                  <button
                    type="button"
                    aria-pressed={decisions[p.toolUseId] === false}
                    onClick={() => setDecisions({ ...decisions, [p.toolUseId]: false })}
                    className={clsx(
                      'rounded-md px-2.5 py-1 text-xs font-medium',
                      decisions[p.toolUseId] === false ? 'bg-slate-700 text-white' : 'border border-slate-300 bg-white hover:bg-slate-50',
                    )}
                  >
                    Decline
                  </button>
                </div>
              </div>
            ))}
            <button
              type="button"
              disabled={!allDecided}
              onClick={decide}
              className="w-full rounded-md bg-brand-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-brand-700 disabled:opacity-50"
            >
              Continue
            </button>
          </div>
        )}
        {error && (
          <p role="alert" className="text-sm text-red-600">
            {error}
          </p>
        )}
        <div ref={bottom} />
      </div>
      <form onSubmit={submit} className="flex items-end gap-2 border-t border-slate-200 p-3">
        <textarea
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey) submit(e)
          }}
          rows={2}
          disabled={proposals.length > 0}
          placeholder={proposals.length > 0 ? 'Approve or decline the changes first' : 'Ask anything…'}
          aria-label="Message"
          className="flex-1 resize-none rounded-md border border-slate-300 px-3 py-1.5 text-sm outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-100"
        />
        <button type="submit" disabled={busy || !input.trim() || proposals.length > 0} className="rounded-md bg-brand-600 p-2 text-white hover:bg-brand-700 disabled:opacity-50">
          <Send className="size-4" aria-hidden />
          <span className="sr-only">Send</span>
        </button>
      </form>
    </aside>
  )
}
