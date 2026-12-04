import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { diffWords } from 'diff'
import { BadgeCheck, History, Lock, Pencil, SlidersHorizontal, Trash2, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Attachments } from '../components/Attachments'
import { DocEditor, DocView } from '../components/Editor'
import { PageComments, PageWatchButton } from '../components/PageComments'
import { ApprovalBanner } from '../components/PageApproval'
import { PropertiesBar, PropertiesPanel } from '../components/PageProperties'
import { RestrictionsPanel } from '../components/RestrictionsPanel'
import { Button, ErrorText } from '../components/ui'
import { useUploader } from '../lib/attachments'
import { api, ApiRequestError, type Doc, type PageVersion, type PageView } from '../lib/api'
import { draftQuery, pageCommentsQuery, pageQuery, pageTreeQuery } from '../lib/pages'

export function PageScreen({ spaceKey, pageId, edit }: { spaceKey: string; pageId: string; edit: boolean }) {
  const page = useQuery(pageQuery(pageId))
  const navigate = useNavigate()
  const [panel, setPanel] = useState<'history' | 'restrictions' | 'properties' | null>(null)
  const [quote, setQuote] = useState<string | null>(null)
  const [focus, setFocus] = useState<{ id: string; n: number } | null>(null)
  const comments = useQuery({ ...pageCommentsQuery(pageId), enabled: page.isSuccess && !edit })
  const anchors = useMemo(
    () => (comments.data?.comments ?? []).filter((c) => !c.parentId && !c.resolvedAt && c.quote).map((c) => ({ id: c.id, quote: c.quote })),
    [comments.data],
  )

  if (page.isError) return <p className="text-slate-600">This page does not exist or you do not have access.</p>
  if (!page.data) return null
  const p = page.data
  const setEdit = (on: boolean) =>
    navigate({ to: '/spaces/$key/pages/$pageId', params: { key: spaceKey, pageId }, search: on ? { edit: true } : {} })

  return (
    <div className="flex gap-6">
      <article className="min-w-0 flex-1">
        <nav aria-label="Breadcrumb" className="mb-2 flex flex-wrap items-center gap-1 text-sm text-slate-500">
          <Link to="/spaces/$key" params={{ key: spaceKey }} className="hover:underline">
            {spaceKey}
          </Link>
          {p.ancestors.map((a) => (
            <span key={a.id} className="flex items-center gap-1">
              <span aria-hidden>/</span>
              <Link to="/spaces/$key/pages/$pageId" params={{ key: spaceKey, pageId: a.id }} className="hover:underline">
                {a.title}
              </Link>
            </span>
          ))}
        </nav>
        {edit && p.canEdit ? (
          <PageEditorLoader key={p.version} page={p} onDone={() => setEdit(false)} />
        ) : (
          <>
            <div className="flex flex-wrap items-center justify-end gap-1">
              {p.restricted && (
                <span title="This page or a parent has restrictions" className="mr-auto flex items-center gap-1 text-xs text-amber-700">
                  <Lock className="size-3.5" aria-hidden /> Restricted
                </span>
              )}
              {p.approval.required && !p.approval.draft && (
                <span title="Changes need approval before they are published" className="mr-2 flex items-center gap-1 text-xs text-emerald-700">
                  <BadgeCheck className="size-3.5" aria-hidden /> Approval required
                </span>
              )}
              <PageWatchButton page={p} />
              <Button variant="secondary" onClick={() => setPanel(panel === 'history' ? null : 'history')}>
                <History className="size-4" aria-hidden /> History
              </Button>
              {p.canEdit && (
                <>
                  <Button variant="secondary" onClick={() => setPanel(panel === 'properties' ? null : 'properties')}>
                    <SlidersHorizontal className="size-4" aria-hidden /> Properties
                  </Button>
                  <Button variant="secondary" onClick={() => setPanel(panel === 'restrictions' ? null : 'restrictions')}>
                    <Lock className="size-4" aria-hidden /> Restrictions
                  </Button>
                  <Button onClick={() => setEdit(true)}>
                    <Pencil className="size-4" aria-hidden /> Edit
                  </Button>
                </>
              )}
            </div>
            <h1 className="mt-2 text-3xl font-semibold tracking-tight">{p.title}</h1>
            <p className="mt-1 text-xs text-slate-500">
              Version {p.version} · updated {new Date(p.updatedAt).toLocaleString()}
            </p>
            <PropertiesBar page={p} />
            <ApprovalBanner page={p} onEdit={() => setEdit(true)} />
            <div className="mt-6">
              <DocView doc={p.body} anchors={anchors} onQuote={setQuote} onAnchorClick={(id) => setFocus((f) => ({ id, n: (f?.n ?? 0) + 1 }))} />
            </div>
            <Attachments owner={`/pages/${p.id}`} canEdit={p.canEdit} className="mt-10" />
            <PageComments page={p} quote={quote} onQuoteDone={() => setQuote(null)} focus={focus} />
            {p.canEdit && <DeletePage page={p} spaceKey={spaceKey} />}
          </>
        )}
      </article>
      {panel === 'history' && <HistoryPanel page={p} onClose={() => setPanel(null)} />}
      {panel === 'restrictions' && <RestrictionsPanel pageId={p.id} onClose={() => setPanel(null)} />}
      {panel === 'properties' && p.canEdit && <PropertiesPanel key={p.id} page={p} onClose={() => setPanel(null)} />}
    </div>
  )
}

/** Opens the editor on the draft when there is one, else on the published version. */
function PageEditorLoader({ page, onDone }: { page: PageView; onDone: () => void }) {
  const draft = useQuery({ ...draftQuery(page.id), enabled: !!page.approval.draft })
  if (page.approval.draft && !draft.data) return draft.error ? <ErrorText error={draft.error} /> : null
  return <PageEditor page={page} start={draft.data ? { title: draft.data.title, body: draft.data.body! } : { title: page.title, body: page.body }} onDone={onDone} />
}

function PageEditor({ page, start, onDone }: { page: PageView; start: { title: string; body: Doc }; onDone: () => void }) {
  const qc = useQueryClient()
  const upload = useUploader(`/pages/${page.id}`)
  const [title, setTitle] = useState(start.title)
  const [doc, setDoc] = useState<Doc>(start.body)
  const needsApproval = page.approval.required
  const save = useMutation({
    mutationFn: () =>
      api<PageView>(`/pages/${page.id}`, {
        method: 'PUT',
        body: JSON.stringify({ title, body: doc, baseVersion: page.version }),
      }),
    onSuccess: (p) => {
      qc.setQueryData(pageQuery(page.id).queryKey, p)
      qc.removeQueries({ queryKey: ['pages', page.id, 'draft'] })
      qc.invalidateQueries({ queryKey: pageTreeQuery(p.spaceKey).queryKey })
      onDone()
    },
  })
  const conflict = save.error instanceof ApiRequestError && save.error.status === 409

  return (
    <div>
      <input
        aria-label="Title"
        value={title}
        maxLength={300}
        onChange={(e) => setTitle(e.target.value)}
        placeholder="Page title"
        className="mb-3 w-full bg-transparent text-3xl font-semibold tracking-tight outline-none placeholder:text-slate-300"
      />
      <DocEditor doc={start.body} onChange={setDoc} upload={upload} />
      <div className="mt-3 flex items-center gap-2">
        <Button onClick={() => save.mutate()} disabled={save.isPending || !title.trim()}>
          {needsApproval ? 'Submit for approval' : 'Save'}
        </Button>
        <Button variant="secondary" onClick={onDone}>
          Cancel
        </Button>
        {conflict ? (
          <p role="alert" className="text-sm text-red-600">
            Someone else saved this page while you were editing. Copy your changes, then{' '}
            <button className="underline" onClick={() => qc.invalidateQueries({ queryKey: pageQuery(page.id).queryKey })}>
              load the latest version
            </button>
            .
          </p>
        ) : (
          <ErrorText error={save.error} />
        )}
      </div>
    </div>
  )
}

function DeletePage({ page, spaceKey }: { page: PageView; spaceKey: string }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [confirm, setConfirm] = useState(false)
  const del = useMutation({
    mutationFn: () => api(`/pages/${page.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: pageTreeQuery(spaceKey).queryKey })
      navigate({ to: '/spaces/$key', params: { key: spaceKey } })
    },
  })
  return (
    <div className="mt-12 border-t border-slate-200 pt-4 text-sm">
      {confirm ? (
        <span className="flex items-center gap-2">
          Delete this page and all pages under it?
          <Button variant="danger" onClick={() => del.mutate()}>
            Delete
          </Button>
          <Button variant="secondary" onClick={() => setConfirm(false)}>
            Keep
          </Button>
        </span>
      ) : (
        <Button variant="danger" onClick={() => setConfirm(true)}>
          <Trash2 className="size-4" aria-hidden /> Delete page
        </Button>
      )}
    </div>
  )
}

function HistoryPanel({ page, onClose }: { page: PageView; onClose: () => void }) {
  const qc = useQueryClient()
  const versions = useQuery({
    queryKey: ['pages', page.id, 'versions'],
    queryFn: () => api<{ versions: PageVersion[] }>(`/pages/${page.id}/versions`),
  })
  const [selected, setSelected] = useState<number | null>(null)
  const restore = useMutation({
    mutationFn: (v: number) => api<PageView>(`/pages/${page.id}/versions/${v}/restore`, { method: 'POST' }),
    onSuccess: (p) => {
      qc.setQueryData(pageQuery(page.id).queryKey, p)
      qc.invalidateQueries({ queryKey: ['pages', page.id, 'versions'] })
      setSelected(null)
    },
  })

  return (
    <aside className="w-96 shrink-0 rounded-lg border border-slate-200 bg-white p-4 text-sm" aria-label="Page history">
      <div className="flex items-center justify-between">
        <h2 className="font-semibold">History</h2>
        <button onClick={onClose} aria-label="Close history" className="rounded p-1 hover:bg-slate-100">
          <X className="size-4" aria-hidden />
        </button>
      </div>
      <ol className="mt-3 space-y-1">
        {versions.data?.versions.map((v) => (
          <li key={v.version}>
            <button
              onClick={() => setSelected(selected === v.version ? null : v.version)}
              className="w-full rounded px-2 py-1 text-left hover:bg-slate-100"
            >
              <span className="font-medium">v{v.version}</span> · {v.authorName || 'Unknown'} ·{' '}
              <span className="text-slate-500">{new Date(v.createdAt).toLocaleString()}</span>
              {v.approvedByName && (
                <span className="mt-0.5 flex items-center gap-1 text-xs text-emerald-700">
                  <BadgeCheck className="size-3.5" aria-hidden /> Approved by {v.approvedByName}
                </span>
              )}
            </button>
            {selected === v.version && (
              <VersionDiff pageId={page.id} version={v.version} canRestore={page.canEdit && v.version !== page.version} onRestore={() => restore.mutate(v.version)} />
            )}
          </li>
        ))}
      </ol>
      <ErrorText error={restore.error} />
    </aside>
  )
}

/** Shows what changed in a version compared to the one before it. */
function VersionDiff({ pageId, version, canRestore, onRestore }: { pageId: string; version: number; canRestore: boolean; onRestore: () => void }) {
  const load = (v: number) => api<PageVersion>(`/pages/${pageId}/versions/${v}`)
  const data = useQuery({
    queryKey: ['pages', pageId, 'diff', version],
    queryFn: async () => {
      const cur = await load(version)
      const prev = version > 1 ? await load(version - 1) : null
      return { cur, prev }
    },
  })
  if (!data.data) return null
  const { cur, prev } = data.data
  const parts = diffWords(`${prev?.title ?? ''}\n${prev?.text ?? ''}`, `${cur.title}\n${cur.text ?? ''}`)
  return (
    <div className="mx-2 my-2 rounded border border-slate-200 bg-slate-50 p-2">
      <pre className="font-sans text-xs whitespace-pre-wrap" data-testid="version-diff">
        {parts.map((p, i) => (
          <span key={i} className={p.added ? 'bg-green-100 text-green-900' : p.removed ? 'bg-red-100 text-red-900 line-through' : ''}>
            {p.value}
          </span>
        ))}
      </pre>
      {canRestore && (
        <Button variant="secondary" className="mt-2" onClick={onRestore}>
          Restore this version
        </Button>
      )}
    </div>
  )
}
