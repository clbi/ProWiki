import { Fragment, type ReactNode } from 'react'

/** Renders the small Markdown subset models write: paragraphs, headings,
 * bullet and numbered lists, code blocks, **bold**, *italic*, `code` and
 * [links](url). Built from React elements, so nothing is injected as HTML. */
export function Markdown({ text }: { text: string }) {
  const blocks: ReactNode[] = []
  const lines = text.replace(/\r/g, '').split('\n')
  let i = 0
  while (i < lines.length) {
    const line = lines[i]
    if (line.startsWith('```')) {
      const code: string[] = []
      i++
      while (i < lines.length && !lines[i].startsWith('```')) code.push(lines[i++])
      i++
      blocks.push(
        <pre key={blocks.length} className="overflow-x-auto rounded bg-slate-100 p-2 font-mono text-xs">
          {code.join('\n')}
        </pre>,
      )
      continue
    }
    const heading = /^(#{1,4})\s+(.*)$/.exec(line)
    if (heading) {
      blocks.push(
        <p key={blocks.length} className="font-semibold">
          {inline(heading[2])}
        </p>,
      )
      i++
      continue
    }
    if (/^\s*([-*]|\d+\.)\s+/.test(line)) {
      const ordered = /^\s*\d+\./.test(line)
      const items: string[] = []
      while (i < lines.length && /^\s*([-*]|\d+\.)\s+/.test(lines[i])) items.push(lines[i++].replace(/^\s*([-*]|\d+\.)\s+/, ''))
      const List = ordered ? 'ol' : 'ul'
      blocks.push(
        <List key={blocks.length} className={ordered ? 'list-decimal pl-5' : 'list-disc pl-5'}>
          {items.map((it, j) => (
            <li key={j}>{inline(it)}</li>
          ))}
        </List>,
      )
      continue
    }
    if (line.trim() === '') {
      i++
      continue
    }
    const para: string[] = []
    while (i < lines.length && lines[i].trim() !== '' && !/^(```|#{1,4}\s|\s*([-*]|\d+\.)\s)/.test(lines[i])) para.push(lines[i++])
    blocks.push(<p key={blocks.length}>{para.map((l, j) => <Fragment key={j}>{j > 0 && <br />}{inline(l)}</Fragment>)}</p>)
  }
  return <div className="space-y-2">{blocks}</div>
}

const token = /(\[([^\]]+)\]\(([^)\s]+)\)|\*\*([^*]+)\*\*|`([^`]+)`|\*([^*]+)\*)/g

function safeHref(href: string): string | null {
  if (href.startsWith('/') && !href.startsWith('//')) return href
  try {
    const u = new URL(href)
    return u.protocol === 'https:' || u.protocol === 'http:' || u.protocol === 'mailto:' ? u.href : null
  } catch {
    return null
  }
}

function inline(text: string): ReactNode[] {
  const out: ReactNode[] = []
  let last = 0
  for (const m of text.matchAll(token)) {
    if (m.index > last) out.push(text.slice(last, m.index))
    const key = out.length
    if (m[2] !== undefined) {
      const href = safeHref(m[3])
      out.push(
        href ? (
          <a key={key} href={href} className="text-brand-600 underline">
            {m[2]}
          </a>
        ) : (
          m[2]
        ),
      )
    } else if (m[4] !== undefined) out.push(<strong key={key}>{m[4]}</strong>)
    else if (m[5] !== undefined)
      out.push(
        <code key={key} className="rounded bg-slate-100 px-1 font-mono text-xs">
          {m[5]}
        </code>,
      )
    else if (m[6] !== undefined) out.push(<em key={key}>{m[6]}</em>)
    last = m.index + m[0].length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}
