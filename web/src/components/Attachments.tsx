import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { Download, File, FileText, Paperclip, Trash2, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { api, type Attachment } from '../lib/api'
import { attachmentsQuery, formatSize, isImage, useUploader } from '../lib/attachments'
import { ErrorText } from './ui'

/**
 * Files attached to a page, item or control. owner is the API path, e.g.
 * /pages/<id>, /items/SHOP-1 or /controls/<id>. Editors can upload (button
 * or drop) and delete. onUploaded runs after files were uploaded.
 */
export function Attachments({
  owner,
  canEdit,
  className,
  title = 'Attachments',
  onUploaded,
}: {
  owner: string
  canEdit: boolean
  className?: string
  title?: string
  onUploaded?: () => void
}) {
  const qc = useQueryClient()
  const list = useQuery(attachmentsQuery(owner))
  const uploader = useUploader(owner)
  const input = useRef<HTMLInputElement>(null)
  const [over, setOver] = useState(false)
  const upload = useMutation({ mutationFn: uploader, onSuccess: () => onUploaded?.() })
  const remove = useMutation({
    mutationFn: (a: Attachment) => api(`/attachments/${a.id}`, { method: 'DELETE' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: attachmentsQuery(owner).queryKey }),
  })
  const files = list.data?.attachments ?? []
  if (!canEdit && files.length === 0) return null

  return (
    <section
      aria-label={title}
      className={clsx('rounded-lg border border-slate-200 bg-white p-4', over && 'border-brand-400 bg-brand-50', className)}
      onDragOver={(e) => {
        if (!canEdit || !e.dataTransfer.types.includes('Files')) return
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        if (!canEdit) return
        e.preventDefault()
        setOver(false)
        const dropped = Array.from(e.dataTransfer.files)
        if (dropped.length) upload.mutate(dropped)
      }}
    >
      <div className="flex items-center gap-2">
        <h2 className="flex items-center gap-1.5 text-sm font-semibold">
          <Paperclip className="size-4 text-slate-500" aria-hidden /> {title}
          <span className="font-normal text-slate-500">{files.length}</span>
        </h2>
        {canEdit && (
          <>
            <button
              type="button"
              className="ml-auto flex items-center gap-1 rounded-md px-2 py-1 text-sm text-brand-600 hover:bg-brand-50 disabled:opacity-50"
              onClick={() => input.current?.click()}
              disabled={upload.isPending}
            >
              <Upload className="size-3.5" aria-hidden /> {upload.isPending ? 'Uploading…' : 'Upload'}
            </button>
            <input
              ref={input}
              type="file"
              multiple
              hidden
              aria-label="Upload attachments"
              onChange={(e) => {
                const picked = Array.from(e.target.files ?? [])
                e.target.value = ''
                if (picked.length) upload.mutate(picked)
              }}
            />
          </>
        )}
      </div>
      {files.length > 0 ? (
        <ul className="mt-3 divide-y divide-slate-100">
          {files.map((a) => (
            <li key={a.id} className="flex items-center gap-3 py-2 text-sm">
              <FileThumb a={a} />
              <div className="min-w-0 flex-1">
                <a href={a.url} target="_blank" rel="noreferrer" className="block truncate font-medium text-slate-800 hover:text-brand-600 hover:underline">
                  {a.filename}
                </a>
                <p className="truncate text-xs text-slate-500">
                  {formatSize(a.size)} · {a.uploadedBy?.displayName ?? 'Unknown'} · {new Date(a.createdAt).toLocaleDateString()}
                </p>
              </div>
              <a href={`${a.url}?download=1`} aria-label={`Download ${a.filename}`} className="text-slate-400 hover:text-slate-700">
                <Download className="size-4" />
              </a>
              {canEdit && (
                <button
                  type="button"
                  aria-label={`Delete ${a.filename}`}
                  className="text-slate-400 hover:text-red-600"
                  onClick={() => window.confirm(`Delete ${a.filename}?`) && remove.mutate(a)}
                >
                  <Trash2 className="size-4" />
                </button>
              )}
            </li>
          ))}
        </ul>
      ) : (
        <p className="mt-2 text-sm text-slate-400">Drop files here or use Upload.</p>
      )}
      <ErrorText error={upload.error ?? remove.error} />
    </section>
  )
}

function FileThumb({ a }: { a: Attachment }) {
  if (isImage(a.contentType)) return <img src={a.url} alt="" className="size-10 shrink-0 rounded border border-slate-200 object-cover" loading="lazy" />
  const Icon = a.contentType.startsWith('text/') || a.contentType === 'application/pdf' ? FileText : File
  return (
    <span className="flex size-10 shrink-0 items-center justify-center rounded border border-slate-200 bg-slate-50 text-slate-500">
      <Icon className="size-5" aria-hidden />
    </span>
  )
}
