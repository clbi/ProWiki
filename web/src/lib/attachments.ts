import { queryOptions, useQueryClient } from '@tanstack/react-query'
import { useCallback } from 'react'
import { api, type Attachment } from './api'

/** owner is the API path of a page or item, e.g. /pages/<id> or /items/SHOP-1. */
export const attachmentsQuery = (owner: string) =>
  queryOptions({
    queryKey: ['attachments', owner],
    queryFn: () => api<{ attachments: Attachment[] }>(`${owner}/attachments`),
  })

export async function uploadFiles(owner: string, files: File[]): Promise<Attachment[]> {
  const body = new FormData()
  for (const f of files) body.append('file', f, f.name)
  const res = await api<{ attachments: Attachment[] }>(`${owner}/attachments`, { method: 'POST', body })
  return res.attachments
}

/** Returns an upload function that refreshes the owner's file list. */
export function useUploader(owner: string) {
  const qc = useQueryClient()
  return useCallback(
    async (files: File[]) => {
      const list = await uploadFiles(owner, files)
      qc.invalidateQueries({ queryKey: attachmentsQuery(owner).queryKey })
      return list
    },
    [owner, qc],
  )
}

const imageTypes = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp'])

/** Whether the file can be shown with an img tag (matches the server). */
export function isImage(contentType: string): boolean {
  return imageTypes.has(contentType.split(';')[0].trim())
}

/** Human-readable file size, e.g. 1.4 MB. */
export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB']
  let v = bytes / 1024
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v < 10 ? v.toFixed(1) : Math.round(v)} ${units[i]}`
}

/** TipTap content that shows uploaded files: images inline, other files as links. */
export function filesContent(list: Attachment[]): Record<string, unknown>[] {
  return list.map((a) =>
    isImage(a.contentType)
      ? { type: 'image', attrs: { src: a.url, alt: a.filename, title: a.filename } }
      : { type: 'paragraph', content: [{ type: 'text', text: a.filename, marks: [{ type: 'link', attrs: { href: a.url } }] }] },
  )
}
