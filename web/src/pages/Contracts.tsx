import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { CreateItem, StatusPill } from '../components/ItemBits'
import { Button, Select } from '../components/ui'
import { api } from '../lib/api'
import type { ContractRow } from '../lib/api.gen'
import { contractTerm, noticeText, sumByCurrency } from '../lib/contracts'

type Show = 'open' | 'attention' | 'all'

/** Contract register: every contract with counterparty, owner, value, term, notice deadline and linked suppliers. */
export function Contracts({ spaceKey }: { spaceKey: string }) {
  const reg = useQuery({
    queryKey: ['spaces', spaceKey, 'contracts'],
    queryFn: () => api<{ contracts: ContractRow[] }>(`/spaces/${spaceKey}/contracts`),
  })
  const [show, setShow] = useState<Show>('open')
  const [adding, setAdding] = useState(false)
  const all = reg.data?.contracts ?? []
  const rows = all
    .filter((r) => show === 'all' || (show === 'open' ? r.statusCategory !== 'done' : r.attention !== ''))
    .sort((a, b) => (a.noticeDeadline ?? '9999').localeCompare(b.noticeDeadline ?? '9999') || a.title.localeCompare(b.title))
  const attention = all.filter((r) => r.attention !== '').length
  const active = all.filter((r) => r.status === 'Active' || r.status === 'Expiring')
  const totals = sumByCurrency(active)

  return (
    <div>
      <div className="flex flex-wrap items-end gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Contracts</h1>
          <p className="text-sm text-slate-600">
            {active.length} active{totals && <> · value {totals}</>}.{' '}
            {attention > 0 && <span className="font-medium text-amber-700">{attention} near or past the notice deadline.</span>}
          </p>
        </div>
        <div className="ml-auto flex items-center gap-3 text-sm">
          <Select aria-label="Show" value={show} onChange={(e) => setShow(e.target.value as Show)}>
            <option value="open">Open contracts</option>
            <option value="attention">Needs a decision</option>
            <option value="all">All contracts</option>
          </Select>
          <Button onClick={() => setAdding(true)}>
            <Plus className="size-4" aria-hidden /> New contract
          </Button>
        </div>
      </div>
      {adding && (
        <div className="mt-4">
          <CreateItem spaceKey={spaceKey} defaultType="contract" onDone={() => setAdding(false)} />
        </div>
      )}
      <div className="mt-4 overflow-x-auto">
        <table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-sm">
          <thead className="bg-slate-50 text-left text-xs text-slate-500 uppercase">
            <tr>
              <th className="min-w-56 px-3 py-2 font-semibold">Contract</th>
              <th className="px-3 py-2 font-semibold">Supplier</th>
              <th className="px-3 py-2 font-semibold">Owner</th>
              <th className="px-3 py-2 font-semibold">Value</th>
              <th className="px-3 py-2 font-semibold">Term</th>
              <th className="px-3 py-2 font-semibold">Notice by</th>
              <th className="px-3 py-2 font-semibold">Status</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {rows.map((r) => {
              const f = r.fields as Record<string, string | number | boolean | undefined>
              const term = contractTerm(f)
              return (
                <tr key={r.key} className={clsx(r.attention === 'passed' && 'bg-red-50/40', r.attention === 'notice' && 'bg-amber-50/50')}>
                  <td className="px-3 py-2">
                    <Link
                      to="/spaces/$key/items/$itemKey"
                      params={{ key: spaceKey, itemKey: r.key }}
                      className="font-medium text-slate-800 hover:text-brand-600 hover:underline"
                    >
                      {r.title}
                    </Link>
                    <div className="text-xs text-slate-500">
                      <span className="font-mono">{r.key}</span>
                      {f.counterparty ? ` · ${f.counterparty}` : ''}
                      {f.contract_kind ? ` · ${f.contract_kind}` : ''}
                    </div>
                  </td>
                  <td className="px-3 py-2">
                    {r.vendors.length === 0 && <span className="text-xs text-slate-400">Not linked</span>}
                    {r.vendors.map((v) => (
                      <Link key={v.key} to="/spaces/$key/items/$itemKey" params={{ key: v.key.slice(0, v.key.lastIndexOf('-')), itemKey: v.key }} className="block text-slate-700 hover:text-brand-600 hover:underline">
                        {v.title}
                      </Link>
                    ))}
                  </td>
                  <td className="px-3 py-2">{r.owner?.displayName ?? <span className="text-slate-400">None</span>}</td>
                  <td className="px-3 py-2 whitespace-nowrap">
                    {typeof f.value === 'number' ? `${f.value.toLocaleString('sv-SE')} ${f.currency ?? ''}` : ''}
                    {f.billing && <div className="text-xs text-slate-400">{String(f.billing)}</div>}
                  </td>
                  <td className="px-3 py-2 whitespace-nowrap">
                    {term && (
                      <>
                        <div>{term[0]} –</div>
                        <div>{term[1]}</div>
                      </>
                    )}
                    {f.auto_renew === true && (
                      <div className="text-xs text-slate-400">renews {typeof f.renewal_months === 'number' ? `for ${f.renewal_months} months` : 'automatically'}</div>
                    )}
                  </td>
                  <td className="px-3 py-2 whitespace-nowrap">
                    {r.noticeDeadline ?? <span className="text-xs text-slate-400">No end date</span>}
                    {r.noticeDeadline && r.daysToNotice !== null && (r.status === 'Active' || r.status === 'Expiring') && (
                      <div className={clsx('text-xs', r.attention === 'passed' ? 'text-red-700' : r.attention === 'notice' ? 'font-medium text-amber-700' : 'text-slate-400')}>
                        {noticeText(r.daysToNotice)}
                      </div>
                    )}
                  </td>
                  <td className="px-3 py-2">
                    <StatusPill name={r.status} category={r.statusCategory} />
                  </td>
                </tr>
              )
            })}
            {reg.data && rows.length === 0 && (
              <tr>
                <td colSpan={7} className="px-4 py-6 text-center text-slate-400">
                  No contracts match.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  )
}
