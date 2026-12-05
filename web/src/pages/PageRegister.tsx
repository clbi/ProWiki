import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { useState } from 'react'
import { ReviewBadge, StatusPill } from '../components/PageProperties'
import { Select } from '../components/ui'
import type { PageStatus } from '../lib/api'
import { classificationLabels, pageRegisterQuery, statusLabels } from '../lib/pages'
import { ExportLinks } from '../components/ExportLinks'
import { LabelList } from '../components/Labels'

/** Page register: every page the reader can see with owner, status, classification and review date. */
export function PageRegister({ spaceKey }: { spaceKey: string }) {
  const reg = useQuery(pageRegisterQuery(spaceKey))
  const [status, setStatus] = useState<PageStatus | 'any'>('any')
  const [dueOnly, setDueOnly] = useState(false)
  const rows = (reg.data?.pages ?? [])
    .filter((r) => status === 'any' || r.status === status)
    .filter((r) => !dueOnly || r.reviewDue)
    .sort((a, b) => (a.reviewDate ?? '9999').localeCompare(b.reviewDate ?? '9999') || a.title.localeCompare(b.title))
  const due = (reg.data?.pages ?? []).filter((r) => r.reviewDue).length

  return (
    <div>
      <div className="flex flex-wrap items-end gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Page register</h1>
          <p className="text-sm text-slate-600">
            Owners, statuses and review dates of the pages in this space.{' '}
            {due > 0 && <span className="font-medium text-red-700">{due} due for review.</span>}
          </p>
        </div>
        <div className="ml-auto flex items-center gap-3 text-sm">
          <ExportLinks path={`/spaces/${spaceKey}/exports/pages`} />
          <Select aria-label="Filter by status" value={status} onChange={(e) => setStatus(e.target.value as PageStatus | 'any')}>
            <option value="any">Any status</option>
            {Object.entries(statusLabels).map(([v, l]) => (
              <option key={v} value={v}>
                {l}
              </option>
            ))}
            <option value="">No status</option>
          </Select>
          <label className="flex items-center gap-1.5">
            <input type="checkbox" checked={dueOnly} onChange={(e) => setDueOnly(e.target.checked)} /> Due for review
          </label>
        </div>
      </div>
      <div className="mt-4 overflow-x-auto"><table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-sm">
        <thead className="bg-slate-50 text-left text-xs text-slate-500 uppercase">
          <tr>
            <th className="px-4 py-2 font-semibold">Page</th>
            <th className="px-4 py-2 font-semibold">Status</th>
            <th className="px-4 py-2 font-semibold">Classification</th>
            <th className="px-4 py-2 font-semibold">Owner</th>
            <th className="px-4 py-2 font-semibold">Review</th>
            <th className="px-4 py-2 font-semibold">Version</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-slate-100">
          {rows.map((r) => (
            <tr key={r.id} className={clsx(r.reviewDue && 'bg-red-50/40')}>
              <td className="px-4 py-2">
                <Link to="/spaces/$key/pages/$pageId" params={{ key: spaceKey, pageId: r.id }} className="font-medium text-slate-800 hover:text-brand-600 hover:underline">
                  {r.title}
                </Link>
                <LabelList labels={r.labels ?? []} className="ml-2" />
              </td>
              <td className="px-4 py-2">
                <StatusPill status={r.status} />
              </td>
              <td className="px-4 py-2">{r.classification ? classificationLabels[r.classification] : ''}</td>
              <td className="px-4 py-2">{r.owner?.displayName ?? <span className="text-slate-400">None</span>}</td>
              <td className="px-4 py-2">
                {r.reviewDate ? <ReviewBadge date={r.reviewDate} /> : <span className="text-xs text-slate-400">Not scheduled</span>}
                {r.reviewIntervalMonths && <div className="text-xs text-slate-400">every {r.reviewIntervalMonths} months</div>}
              </td>
              <td className="px-4 py-2 text-slate-500">v{r.version}</td>
            </tr>
          ))}
          {reg.data && rows.length === 0 && (
            <tr>
              <td colSpan={6} className="px-4 py-6 text-center text-slate-400">
                No pages match.
              </td>
            </tr>
          )}
        </tbody>
      </table></div>
    </div>
  )
}
