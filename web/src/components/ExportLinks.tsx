import { Download } from 'lucide-react'

/** CSV and Excel download links for a register export endpoint. */
export function ExportLinks({ path, params = {} }: { path: string; params?: Record<string, string> }) {
  const href = (format: string) => {
    const q = new URLSearchParams(Object.entries(params).filter(([, v]) => v !== ''))
    q.set('format', format)
    return `/api/v1${path}?${q}`
  }
  const cls = 'inline-flex items-center gap-1.5 px-2.5 py-1.5 hover:bg-slate-50'
  return (
    <span className="inline-flex divide-x divide-slate-300 overflow-hidden rounded-md border border-slate-300 bg-white text-sm" role="group" aria-label="Export">
      <a href={href('xlsx')} className={cls} download>
        <Download className="size-4" aria-hidden /> Excel
      </a>
      <a href={href('csv')} className={cls} download>
        CSV
      </a>
    </span>
  )
}
