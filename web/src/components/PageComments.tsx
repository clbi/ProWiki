import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { CheckCircle2, Eye, EyeOff, MessageSquare, Pencil, RotateCcw, Trash2, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, type Doc, type PageComment, type PageView } from '../lib/api'
import { pageCommentsQuery, pageQuery, threadsOf } from '../lib/pages'
import { useMe } from '../lib/session'
import { spaceQuery } from '../lib/spaces'
import { DocEditor, DocView } from './Editor'
import { Avatar } from './ItemBits'
import { Button, ErrorText } from './ui'

const emptyDoc: Doc = { type: 'doc', content: [{ type: 'paragraph' }] }

export function PageWatchButton({ page }: { page: PageView }) {
  const qc = useQueryClient()
  const watch = useMutation({
    mutationFn: () =>
      api<{ watching: boolean; watchers: number }>(`/pages/${page.id}/watch`, {
        method: page.watching ? 'DELETE' : 'PUT',
      }),
    onSuccess: (w) => qc.setQueryData(pageQuery(page.id).queryKey, { ...page, ...w }),
  })
  const Icon = page.watching ? EyeOff : Eye
  return (
    <Button
      variant="secondary"
      aria-pressed={page.watching}
      onClick={() => watch.mutate()}
      disabled={watch.isPending}
      title={`${page.watchers} ${page.watchers === 1 ? 'watcher' : 'watchers'}`}
    >
      <Icon className="size-4" aria-hidden /> {page.watching ? 'Unwatch' : 'Watch'}
      <span className="text-xs text-slate-500">{page.watchers}</span>
    </Button>
  )
}

/**
 * The comment section under a page. `quote` is text the reader selected in
 * the page; it opens a new inline thread. `focus` scrolls to a thread.
 */
export function PageComments({
  page,
  quote,
  onQuoteDone,
  focus,
}: {
  page: PageView
  quote: string | null
  onQuoteDone: () => void
  focus: { id: string; n: number } | null
}) {
  const me = useMe()
  const qc = useQueryClient()
  const space = useQuery(spaceQuery(page.spaceKey))
  const isAdmin = space.data?.myRole === 'admin'
  const comments = useQuery(pageCommentsQuery(page.id))
  const [showResolved, setShowResolved] = useState(false)
  const [draft, setDraft] = useState<Doc>(emptyDoc)
  const [editorKey, setEditorKey] = useState(0)
  const invalidate = () => qc.invalidateQueries({ queryKey: pageCommentsQuery(page.id).queryKey })

  const add = useMutation({
    mutationFn: (v: { body: Doc; parentId?: string; quote?: string }) =>
      api<PageComment>(`/pages/${page.id}/comments`, {
        method: 'POST',
        body: JSON.stringify(v),
      }),
    onSuccess: () => {
      invalidate()
      // Commenting makes the author watch the page.
      if (!page.watching) qc.invalidateQueries({ queryKey: pageQuery(page.id).queryKey })
    },
  })

  useEffect(() => {
    if (!focus) return
    const el = document.getElementById(`comment-${focus.id}`)
    el?.scrollIntoView({ behavior: 'smooth', block: 'center' })
    el?.classList.add('ring-2', 'ring-amber-300')
    const t = setTimeout(() => el?.classList.remove('ring-2', 'ring-amber-300'), 1500)
    return () => clearTimeout(t)
  }, [focus])
  useEffect(() => {
    if (quote) document.getElementById('new-comment')?.scrollIntoView({ behavior: 'smooth', block: 'center' })
  }, [quote])

  const threads = threadsOf(comments.data?.comments ?? [])
  const open = threads.filter((t) => !t.root.resolvedAt)
  const resolved = threads.filter((t) => t.root.resolvedAt)
  const shown = showResolved ? threads : open
  const ctx = { page, meId: me.user.id, isAdmin, invalidate, add }

  return (
    <section aria-label="Comments" className="mt-12 border-t border-slate-200 pt-6">
      <div className="mb-4 flex items-center gap-3">
        <h2 className="flex items-center gap-2 text-lg font-semibold">
          <MessageSquare className="size-5 text-slate-500" aria-hidden /> Comments
          <span className="text-sm font-normal text-slate-500">{open.length}</span>
        </h2>
        {resolved.length > 0 && (
          <label className="ml-auto flex items-center gap-1.5 text-sm text-slate-600">
            <input type="checkbox" checked={showResolved} onChange={(e) => setShowResolved(e.target.checked)} />
            Show {resolved.length} resolved
          </label>
        )}
      </div>
      <div className="space-y-4">
        {shown.map((t) => (
          <Thread key={t.root.id} root={t.root} replies={t.replies} ctx={ctx} />
        ))}
        {shown.length === 0 && <p className="text-sm text-slate-400">No comments yet. Select text in the page to comment on it.</p>}
      </div>
      <div id="new-comment" className="mt-6">
        {quote && (
          <div className="mb-2 flex items-start gap-2">
            <QuoteBlock text={quote} />
            <button type="button" aria-label="Remove quote" className="mt-1 text-slate-400 hover:text-slate-700" onClick={onQuoteDone}>
              <X className="size-4" />
            </button>
          </div>
        )}
        <DocEditor key={editorKey} doc={emptyDoc} onChange={setDraft} compact />
        <ErrorText error={add.error} />
        <Button
          className="mt-2"
          disabled={add.isPending}
          onClick={() =>
            add.mutate(
              { body: draft, quote: quote ?? undefined },
              {
                onSuccess: () => {
                  setDraft(emptyDoc)
                  setEditorKey((k) => k + 1)
                  onQuoteDone()
                },
              },
            )
          }
        >
          Comment
        </Button>
      </div>
    </section>
  )
}

type Ctx = {
  page: PageView
  meId: string
  isAdmin: boolean
  invalidate: () => void
  add: ReturnType<typeof useMutation<PageComment, Error, { body: Doc; parentId?: string; quote?: string }>>
}

function QuoteBlock({ text }: { text: string }) {
  return (
    <blockquote className="flex-1 border-l-4 border-amber-300 bg-amber-50 px-3 py-1.5 text-sm whitespace-pre-line text-slate-700 italic">{text}</blockquote>
  )
}

function Thread({ root, replies, ctx }: { root: PageComment; replies: PageComment[]; ctx: Ctx }) {
  const [replying, setReplying] = useState(false)
  const [draft, setDraft] = useState<Doc>(emptyDoc)
  const resolve = useMutation({
    mutationFn: (resolved: boolean) =>
      api(`/pages/${ctx.page.id}/comments/${root.id}/resolve`, {
        method: 'POST',
        body: JSON.stringify({ resolved }),
      }),
    onSuccess: ctx.invalidate,
  })
  const canResolve = root.author?.id === ctx.meId || ctx.page.canEdit
  return (
    <div id={`comment-${root.id}`} className={clsx('rounded-lg border border-slate-200 bg-white p-4 transition-shadow', root.resolvedAt && 'opacity-70')}>
      {root.quote && (
        <div className="mb-3 flex">
          <QuoteBlock text={root.quote} />
        </div>
      )}
      <CommentRow c={root} ctx={ctx} />
      {replies.length > 0 && (
        <div className="mt-3 space-y-3 border-l-2 border-slate-100 pl-4">
          {replies.map((r) => (
            <CommentRow key={r.id} c={r} ctx={ctx} />
          ))}
        </div>
      )}
      {replying ? (
        <div className="mt-3 pl-4">
          <DocEditor doc={emptyDoc} onChange={setDraft} compact />
          <div className="mt-2 flex gap-2">
            <Button disabled={ctx.add.isPending} onClick={() => ctx.add.mutate({ body: draft, parentId: root.id }, { onSuccess: () => setReplying(false) })}>
              Reply
            </Button>
            <Button variant="secondary" onClick={() => setReplying(false)}>
              Cancel
            </Button>
          </div>
        </div>
      ) : (
        <div className="mt-3 flex items-center gap-3 text-sm">
          <button type="button" className="font-medium text-brand-600 hover:underline" onClick={() => setReplying(true)}>
            Reply
          </button>
          {canResolve &&
            (root.resolvedAt ? (
              <button type="button" className="flex items-center gap-1 text-slate-600 hover:text-slate-900" onClick={() => resolve.mutate(false)}>
                <RotateCcw className="size-3.5" aria-hidden /> Reopen
              </button>
            ) : (
              <button type="button" className="flex items-center gap-1 text-slate-600 hover:text-emerald-700" onClick={() => resolve.mutate(true)}>
                <CheckCircle2 className="size-3.5" aria-hidden /> Resolve
              </button>
            ))}
          {root.resolvedAt && (
            <span className="ml-auto text-xs text-emerald-700">
              Resolved
              {root.resolvedBy ? ` by ${root.resolvedBy.displayName}` : ''} · {new Date(root.resolvedAt).toLocaleDateString()}
            </span>
          )}
        </div>
      )}
      <ErrorText error={resolve.error} />
    </div>
  )
}

function CommentRow({ c, ctx }: { c: PageComment; ctx: Ctx }) {
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState<Doc>(c.body)
  const update = useMutation({
    mutationFn: () =>
      api(`/pages/${ctx.page.id}/comments/${c.id}`, {
        method: 'PUT',
        body: JSON.stringify({ body: draft }),
      }),
    onSuccess: () => {
      ctx.invalidate()
      setEditing(false)
    },
  })
  const remove = useMutation({
    mutationFn: () => api(`/pages/${ctx.page.id}/comments/${c.id}`, { method: 'DELETE' }),
    onSuccess: ctx.invalidate,
  })
  const mine = c.author?.id === ctx.meId
  return (
    <div className="flex gap-3">
      <Avatar user={c.author} size="md" />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 text-sm">
          <span className="font-medium">{c.author?.displayName ?? 'Unknown'}</span>
          <span className="text-xs text-slate-500">{new Date(c.createdAt).toLocaleString()}</span>
          {c.updatedAt !== c.createdAt && <span className="text-xs text-slate-400">(edited)</span>}
          {!editing && (mine || ctx.isAdmin) && (
            <span className="ml-auto flex gap-1">
              {mine && (
                <button type="button" aria-label="Edit comment" className="text-slate-400 hover:text-slate-700" onClick={() => setEditing(true)}>
                  <Pencil className="size-3.5" />
                </button>
              )}
              <button type="button" aria-label="Delete comment" className="text-slate-400 hover:text-red-600" onClick={() => remove.mutate()}>
                <Trash2 className="size-3.5" />
              </button>
            </span>
          )}
        </div>
        {editing ? (
          <div className="mt-1">
            <DocEditor doc={c.body} onChange={setDraft} compact />
            <div className="mt-2 flex gap-2">
              <Button onClick={() => update.mutate()} disabled={update.isPending}>
                Save
              </Button>
              <Button variant="secondary" onClick={() => setEditing(false)}>
                Cancel
              </Button>
            </div>
          </div>
        ) : (
          <div className="mt-0.5 text-sm">
            <DocView doc={c.body} />
          </div>
        )}
        <ErrorText error={update.error ?? remove.error} />
      </div>
    </div>
  )
}
