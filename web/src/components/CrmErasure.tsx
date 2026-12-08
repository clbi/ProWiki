import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ShieldX, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import type { CrmContact, CrmErasure, CrmErasureCounts } from '../lib/api.gen'
import { crmKeys, useCrm, useCrmMutation } from '../lib/crmData'
import { CrmShell } from './CrmBits'
import { Button, ErrorText, Input } from './ui'

/** Dialog that erases a contact's personal data (GDPR right to erasure).
 * It shows what will go, asks for a case reference and the contact's name
 * typed again, because erasure cannot be undone. */
export function EraseContactDialog({ contact, onClose, onErased }: { contact: CrmContact; onClose: () => void; onErased: () => void }) {
  const { base } = useCrm()
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    dialog.current?.showModal()
  }, [])
  const preview = useQuery({
    queryKey: ['crm', 'erasure-preview', contact.id],
    queryFn: () => api<CrmErasureCounts>(`${base}/contacts/${contact.id}/erasure`),
    gcTime: 0,
  })
  const [caseReference, setCaseReference] = useState('')
  const [requestItem, setRequestItem] = useState('')
  const [confirmName, setConfirmName] = useState('')
  const erase = useCrmMutation(
    () =>
      api<CrmErasure>(`${base}/contacts/${contact.id}/erasure`, {
        method: 'POST',
        body: JSON.stringify({ caseReference, requestItem: requestItem.trim() || undefined }),
      }),
    onErased,
  )
  const p = preview.data
  const ready = caseReference.trim() !== '' && confirmName.trim() === contact.name.trim() && !erase.isPending
  return (
    <dialog
      ref={dialog}
      aria-label="Erase personal data"
      onClose={onClose}
      className="m-auto w-[36rem] max-w-[calc(100vw-2rem)] rounded-xl border border-slate-200 p-0 shadow-xl backdrop:bg-slate-900/30"
    >
      <form
        onSubmit={(e) => {
          e.preventDefault()
          if (ready) erase.mutate(undefined)
        }}
      >
        <div className="flex items-center justify-between border-b border-slate-200 px-5 py-3">
          <h2 className="flex items-center gap-2 font-semibold">
            <ShieldX className="size-4 text-red-600" aria-hidden /> Erase personal data
          </h2>
          <button type="button" aria-label="Close" className="rounded p-1 hover:bg-slate-100" onClick={() => dialog.current?.close()}>
            <X className="size-4" />
          </button>
        </div>
        <div className="space-y-4 p-5 text-sm">
          <p className="text-slate-700">
            Use this for a data subject's request to be forgotten (GDPR Art. 17). It erases <strong>{contact.name}</strong> from this CRM space and{' '}
            <strong>cannot be undone</strong>.
          </p>
          {preview.error ? (
            <ErrorText error={preview.error} />
          ) : (
            <ul className="list-disc space-y-1 pl-5 text-slate-700">
              <li>The contact is deleted{p ? `, with ${plural(p.activitiesDeleted, 'activity', 'activities')} only about them` : ''}.</li>
              <li>
                {p ? plural(p.linksRemoved, 'deal or shared activity loses', 'deals and shared activities lose') : 'Deals and shared activities lose'} the link to them. Deal
                values, stages and outcomes stay.
              </li>
              <li>
                Their name, email and phone are replaced with [erased] in {p ? plural(p.textsScrubbed, 'other record', 'other records') : 'other records'}
                {p && p.assistantRunsScrubbed > 0 ? ` and ${plural(p.assistantRunsScrubbed, 'assistant conversation', 'assistant conversations')}` : ''}.
              </li>
              <li>{p ? plural(p.auditEntriesRedacted, 'audit entry is', 'audit entries are') : 'Audit entries are'} redacted. Who changed what, and when, stays.</li>
            </ul>
          )}
          <p className="rounded-lg bg-amber-50 p-3 text-amber-900">
            Mentions that do not use the full name, email or phone (such as "her" or a first name alone) are not found. Check the notes of linked deals and the
            organization afterwards.
          </p>
          <label className="block">
            <span className="font-medium text-slate-800">Case reference</span>
            <Input value={caseReference} onChange={(e) => setCaseReference(e.target.value)} required className="mt-1 w-full" placeholder="Such as DSR-2026-014" />
            <span className="mt-1 block text-xs text-slate-500">Kept in the erasure log. Do not write the person's name here.</span>
          </label>
          <label className="block">
            <span className="font-medium text-slate-800">Request item (optional)</span>
            <Input value={requestItem} onChange={(e) => setRequestItem(e.target.value)} className="mt-1 w-full" placeholder="Such as PIMS-12" />
            <span className="mt-1 block text-xs text-slate-500">The data subject request you track, for example in a PIMS space. It gets a comment about the erasure.</span>
          </label>
          <label className="block">
            <span className="font-medium text-slate-800">Type the contact's name to confirm</span>
            <Input value={confirmName} onChange={(e) => setConfirmName(e.target.value)} className="mt-1 w-full" aria-label="Contact name" autoComplete="off" />
          </label>
          <ErrorText error={erase.error} />
        </div>
        <div className="flex justify-end gap-2 border-t border-slate-200 px-5 py-3">
          <Button type="button" variant="secondary" onClick={() => dialog.current?.close()}>
            Cancel
          </Button>
          <Button type="submit" variant="danger" disabled={!ready}>
            Erase permanently
          </Button>
        </div>
      </form>
    </dialog>
  )
}

function plural(n: number, one: string, many: string) {
  return `${n} ${n === 1 ? one : many}`
}

/** The space's erasure log for CRM admins: who erased whom-not-named, when
 * and under which case. */
export function CrmErasures() {
  const { key, base } = useCrm()
  const list = useQuery({
    queryKey: [...crmKeys(key).all, 'erasures'],
    queryFn: () => api<{ erasures: CrmErasure[] }>(`${base}/erasures`).then((r) => r.erasures),
  })
  return (
    <CrmShell tab="erasures">
      <p className="max-w-2xl text-sm text-slate-600">
        Contacts erased on request under the GDPR right to erasure. The log keeps who erased, when, the case and how much was removed, but nothing about the person.
        Erase a contact from their page.
      </p>
      <ErrorText error={list.error} />
      {list.data && list.data.length === 0 && <p className="mt-6 text-sm text-slate-500">No erasures yet.</p>}
      {list.data && list.data.length > 0 && (
        <div className="mt-4 overflow-x-auto rounded-xl border border-slate-200 bg-white">
          <table className="w-full text-sm">
            <thead className="bg-slate-50 text-left text-xs text-slate-500">
              <tr>
                {['Erased', 'Case', 'Request', 'By', 'Activities deleted', 'Links removed', 'Texts blanked', 'Assistant runs', 'Audit entries redacted'].map((h) => (
                  <th key={h} className="px-3 py-2 font-medium">
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100">
              {list.data.map((e) => (
                <tr key={e.id}>
                  <td className="px-3 py-2 whitespace-nowrap">{new Date(e.erasedAt).toLocaleString('sv-SE')}</td>
                  <td className="px-3 py-2">{e.caseReference}</td>
                  <td className="px-3 py-2">
                    {e.requestItem ? (
                      <Link
                        to="/spaces/$key/items/$itemKey"
                        params={{ key: e.requestItem.key.slice(0, e.requestItem.key.lastIndexOf('-')), itemKey: e.requestItem.key }}
                        className="text-teal-800 hover:underline">
                        {e.requestItem.key}
                      </Link>
                    ) : (
                      '—'
                    )}
                  </td>
                  <td className="px-3 py-2">{e.erasedBy?.displayName ?? '—'}</td>
                  <td className="px-3 py-2 text-right">{e.activitiesDeleted}</td>
                  <td className="px-3 py-2 text-right">{e.linksRemoved}</td>
                  <td className="px-3 py-2 text-right">{e.textsScrubbed}</td>
                  <td className="px-3 py-2 text-right">{e.assistantRunsScrubbed}</td>
                  <td className="px-3 py-2 text-right">{e.auditEntriesRedacted}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </CrmShell>
  )
}
