import { describe, expect, it } from 'vitest'
import type { Attachment } from './api'
import { filesContent, formatSize, isImage } from './attachments'

const att = (filename: string, contentType: string): Attachment => ({
  id: filename,
  spaceId: 's',
  pageId: 'p',
  itemId: null,
  filename,
  contentType,
  size: 1,
  sha256: '',
  uploadedBy: null,
  createdAt: '',
  url: `/api/v1/attachments/${filename}`,
})

describe('attachments', () => {
  it('formats sizes', () => {
    expect(formatSize(512)).toBe('512 B')
    expect(formatSize(1536)).toBe('1.5 KB')
    expect(formatSize(25 * 1024 * 1024)).toBe('25 MB')
  })

  it('treats only passive raster formats as images', () => {
    expect(isImage('image/png')).toBe(true)
    expect(isImage('image/jpeg; charset=binary')).toBe(true)
    expect(isImage('image/svg+xml')).toBe(false)
  })

  it('inserts images as image nodes and other files as links', () => {
    expect(filesContent([att('a.png', 'image/png'), att('b.pdf', 'application/pdf')])).toEqual([
      { type: 'image', attrs: { src: '/api/v1/attachments/a.png', alt: 'a.png', title: 'a.png' } },
      { type: 'paragraph', content: [{ type: 'text', text: 'b.pdf', marks: [{ type: 'link', attrs: { href: '/api/v1/attachments/b.pdf' } }] }] },
    ])
  })
})
