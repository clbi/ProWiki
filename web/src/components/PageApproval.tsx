import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { diffWords } from 'diff'
import { BadgeCheck, CircleAlert, Clock, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { api, type PageView, type RestrictionPrincipal, type UserRef } from '../lib/api'
import { docText, draftQuery, pageQuery } from '../lib/pages'
import { DocView } from './Editor'
import { UserPicker } from './ItemBits'
import { Button, ErrorText, Input } from './ui'

/** Banner for a page whose changes wait for approval or were sent back (G-12). */
export function ApprovalBanner({ page, onEdit }: { page: PageView; onEdit: () => void }) {
  const qc = useQueryClient()
  const d = page.approval.draft
  const [show, setShow] = useState(false)
  const [comment, setComment] = useState('')
  const draft = useQuery({ ...draftQuery(page.id), enabled: show && !!d })
  const done = (p: PageView) => {
    qc.setQueryData(pageQuery(page.id).queryKey, p)
    qc.removeQueries({ queryKey: ['pages', page.id, 'draft'] })
    qc.invalidateQueries({ queryKey: ['pages', page.id, 'versions'] })
    qc.invalidateQueries({ queryKey: ['approvals'] })
    setComment('')
    setShow(false)
  }
  const decide = useMutation({
    mutationFn: (what: 'approve' | 'reject') =>
      api<PageView>(`/pages/${page.id}/draft/${what}`, { method: 'POST', body: JSON.stringify({ comment }) }),
    onSuccess: done,
  })
  const discard = useMutation({ mutationFn: () => api<PageView>(`/pages/${page.id}/draft`, { method: 'DELETE' }), onSuccess: done })
  if (!d) return null
  const pending = d.state === 'pending'
  const changes = draft.data ? diffWords(`${page.title}\n${docText(page.body)}`, `${draft.data.title}\n${docText(draft.data.body)}`) : []

  return (
    <section
      aria-label="Changes waiting for approval"
      className={pending ? 'mt-3 rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm' : 'mt-3 rounded-lg border border-red-200 bg-red-50 p-3 text-sm'}
    >
      <div className="flex flex-wrap items-center gap-2">
        {pending ? <Clock className="size-4 text-amber-700" aria-hidden /> : <CircleAlert className="size-4 text-red-700" aria-hidden />}
        <span className="min-w-0 flex-1">
          {pending ? (
            <>
              Changes by <strong>{d.authorName || 'someone'}</strong> are waiting for approval since {new Date(d.submittedAt).toLocaleString()}. Readers see
              version {page.version} until they are approved.
            </>
          ) : (
            <>
              <strong>{d.decidedByName}</strong> sent the changes by {d.authorName || 'someone'} back: “{d.decisionComment}”
            </>
          )}
        </span>
        <Button variant="secondary" className="py-1" onClick={() => setShow(!show)}>
          {show ? 'Hide changes' : 'Review changes'}
        </Button>
        {page.canEdit && (
          <Button variant="secondary" className="py-1" onClick={onEdit}>
            Edit draft
          </Button>
        )}
        {(page.canEdit || page.approval.canManage) && (
          <Button variant="danger" className="py-1" onClick={() => discard.mutate()} disabled={discard.isPending} title="Discard these changes">
            <Trash2 className="size-4" aria-hidden />
            <span className="sr-only">Discard changes</span>
          </Button>
        )}
      </div>
      {show && (
        <div className="mt-3 space-y-3">
          {draft.data && (
            <>
              <div className="max-h-60 overflow-auto whitespace-pre-wrap rounded border border-slate-200 bg-white p-2 text-xs leading-relaxed" aria-label="Word changes">
                {changes.map((c, i) => (
                  <span key={i} className={c.added ? 'bg-green-100 text-green-900' : c.removed ? 'bg-red-100 text-red-900 line-through' : ''}>
                    {c.value}
                  </span>
                ))}
              </div>
              <details className="rounded border border-slate-200 bg-white p-2">
                <summary className="cursor-pointer text-xs font-medium text-slate-600">Show the changed page</summary>
                <h2 className="mt-2 text-xl font-semibold">{draft.data.title}</h2>
                <DocView doc={draft.data.body!} />
              </details>
            </>
          )}
          <ErrorText error={draft.error} />
          {pending && page.approval.canApprove && (
            <div className="flex flex-wrap items-center gap-2">
              <Input aria-label="Approval comment" value={comment} onChange={(e) => setComment(e.target.value)} placeholder="Comment (needed to send back)" className="min-w-64 flex-1" />
              <Button onClick={() => decide.mutate('approve')} disabled={decide.isPending}>
                <BadgeCheck className="size-4" aria-hidden /> Approve and publish
              </Button>
              <Button variant="secondary" onClick={() => decide.mutate('reject')} disabled={decide.isPending || !comment.trim()}>
                Send back
              </Button>
            </div>
          )}
        </div>
      )}
      <ErrorText error={decide.error ?? discard.error} />
    </section>
  )
}

/** Approval settings for space admins: on or off, and who approves. */
export function ApprovalSettings({ page }: { page: PageView }) {
  const qc = useQueryClient()
  const [required, setRequired] = useState(page.approval.required)
  const [approvers, setApprovers] = useState<RestrictionPrincipal[]>(page.approval.approvers)
  const save = useMutation({
    mutationFn: () => api<PageView>(`/pages/${page.id}/approval`, { method: 'PUT', body: JSON.stringify({ required, approvers }) }),
    onSuccess: (p) => qc.setQueryData(pageQuery(page.id).queryKey, p),
  })
  const add = (u: UserRef | null) => {
    if (u && !approvers.some((a) => a.id === u.id)) setApprovers([...approvers, { type: 'user', id: u.id, name: u.displayName }])
  }
  const dirty = required !== page.approval.required || JSON.stringify(approvers.map((a) => a.id)) !== JSON.stringify(page.approval.approvers.map((a) => a.id))

  return (
    <div className="space-y-2 border-t border-slate-100 pt-4">
      <h3 className="font-semibold">Approval</h3>
      <label className="flex items-start gap-2">
        <input type="checkbox" className="mt-0.5" checked={required} onChange={(e) => setRequired(e.target.checked)} />
        <span>Changes need approval before they are published</span>
      </label>
      {required && (
        <>
          <div className="text-xs text-slate-500">Approvers{approvers.length === 0 && ': the space admins'}</div>
          <ul className="space-y-1">
            {approvers.map((a) => (
              <li key={a.type + a.id} className="flex items-center gap-2">
                <span className="min-w-0 flex-1 truncate">
                  {a.name}
                  {a.type === 'group' && <span className="text-xs text-slate-500"> (group)</span>}
                </span>
                <button type="button" aria-label={`Remove approver ${a.name}`} className="text-slate-400 hover:text-red-600" onClick={() => setApprovers(approvers.filter((x) => x !== a))}>
                  <X className="size-3.5" />
                </button>
              </li>
            ))}
          </ul>
          <UserPicker label="approver" value={null} onChange={add} emptyText="+ Add approver" />
        </>
      )}
      <ErrorText error={save.error} />
      {dirty && (
        <Button className="py-1" onClick={() => save.mutate()} disabled={save.isPending}>
          Save approval settings
        </Button>
      )}
    </div>
  )
}
