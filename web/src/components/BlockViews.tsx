import { NodeViewContent, NodeViewWrapper, type ReactNodeViewProps } from '@tiptap/react'
import clsx from 'clsx'
import { CircleAlert, CircleCheck, Info, TriangleAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { calloutTones, type CalloutTone } from '../lib/blocks'
import { renderMermaid } from '../lib/mermaid'

/** Code blocks; a block with language "mermaid" shows the diagram (P-02). */
export function CodeBlockView({ node, editor, updateAttributes }: ReactNodeViewProps) {
  const mermaid = node.attrs.language === 'mermaid'
  const editable = editor.isEditable
  return (
    <NodeViewWrapper className={clsx('code-block relative', mermaid && 'is-mermaid')} data-language={node.attrs.language ?? undefined}>
      {editable && (
        <div contentEditable={false} className="not-prose absolute top-2 right-2 z-10">
          <select
            aria-label="Block type"
            className="rounded border border-slate-600 bg-slate-800 px-1.5 py-0.5 text-xs text-slate-200"
            value={mermaid ? 'mermaid' : ''}
            onChange={(e) => updateAttributes({ language: e.target.value || null })}
          >
            <option value="">Code</option>
            <option value="mermaid">Mermaid diagram</option>
          </select>
        </div>
      )}
      <pre className={clsx(mermaid && !editable && 'hidden', mermaid && editable && 'mb-2')}>
        <NodeViewContent<'code'> as="code" />
      </pre>
      {mermaid && <MermaidDiagram code={node.textContent} debounce={editable ? 400 : 0} />}
    </NodeViewWrapper>
  )
}

function MermaidDiagram({ code, debounce }: { code: string; debounce: number }) {
  const [svg, setSvg] = useState('')
  const [error, setError] = useState('')
  useEffect(() => {
    let live = true
    const t = setTimeout(() => {
      if (!code.trim()) {
        setSvg('')
        setError('')
        return
      }
      renderMermaid(code)
        .then((s) => live && (setSvg(s), setError('')))
        .catch((e: unknown) => live && setError(e instanceof Error ? e.message : String(e)))
    }, debounce)
    return () => {
      live = false
      clearTimeout(t)
    }
  }, [code, debounce])
  return (
    <div contentEditable={false} className="not-prose my-4">
      {error ? (
        <p role="alert" className="rounded-md border border-red-200 bg-red-50 px-3 py-2 font-mono text-xs whitespace-pre-wrap text-red-700">
          Diagram error: {error}
        </p>
      ) : (
        // Mermaid output with securityLevel strict is sanitized by Mermaid.
        <div role="img" aria-label="Diagram" className="mermaid-diagram flex justify-center overflow-x-auto" dangerouslySetInnerHTML={{ __html: svg }} />
      )}
    </div>
  )
}

const toneStyle: Record<CalloutTone, { icon: typeof Info; box: string; icon_: string }> = {
  info: { icon: Info, box: 'border-sky-200 bg-sky-50', icon_: 'text-sky-600' },
  success: { icon: CircleCheck, box: 'border-emerald-200 bg-emerald-50', icon_: 'text-emerald-600' },
  warning: { icon: TriangleAlert, box: 'border-amber-200 bg-amber-50', icon_: 'text-amber-600' },
  danger: { icon: CircleAlert, box: 'border-red-200 bg-red-50', icon_: 'text-red-600' },
}

/** Callout panels: info, success, warning or danger (P-02). */
export function CalloutView({ node, editor, updateAttributes }: ReactNodeViewProps) {
  const tone = (calloutTones as readonly string[]).includes(node.attrs.tone) ? (node.attrs.tone as CalloutTone) : 'info'
  const s = toneStyle[tone]
  const Icon = s.icon
  return (
    <NodeViewWrapper className={clsx('callout my-4 flex gap-3 rounded-lg border px-4 py-1', s.box)} data-callout={tone}>
      <span contentEditable={false} className={clsx('mt-4 shrink-0', s.icon_)}>
        <Icon className="size-5" aria-label={tone} />
      </span>
      <NodeViewContent className="min-w-0 flex-1" />
      {editor.isEditable && (
        <span contentEditable={false} className="mt-3 shrink-0">
          <select
            aria-label="Callout style"
            className="rounded border border-slate-200 bg-white px-1.5 py-0.5 text-xs text-slate-600"
            value={tone}
            onChange={(e) => updateAttributes({ tone: e.target.value })}
          >
            {calloutTones.map((t) => (
              <option key={t} value={t}>
                {t[0].toUpperCase() + t.slice(1)}
              </option>
            ))}
          </select>
        </span>
      )}
    </NodeViewWrapper>
  )
}

const widths = [25, 50, 75, 100]

/** Images with a width and alt text that editors can change when the image is selected. */
export function ImageView({ node, editor, selected, updateAttributes }: ReactNodeViewProps) {
  const { src, alt, title, width } = node.attrs as { src: string; alt?: string; title?: string; width?: number | null }
  return (
    <NodeViewWrapper className="image-block relative my-4" data-drag-handle>
      <img src={src} alt={alt ?? ''} title={title ?? undefined} style={width ? { width: `${width}%` } : undefined} className="my-0!" />
      {editor.isEditable && selected && (
        <div contentEditable={false} className="not-prose mt-1 flex flex-wrap items-center gap-1 text-xs">
          {widths.map((w) => (
            <button
              key={w}
              type="button"
              aria-pressed={(width ?? 100) === w}
              className={clsx(
                'rounded border px-1.5 py-0.5',
                (width ?? 100) === w ? 'border-brand-500 bg-brand-50 text-brand-700' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50',
              )}
              onClick={() => updateAttributes({ width: w === 100 ? null : w })}
            >
              {w}%
            </button>
          ))}
          <input
            aria-label="Alt text"
            placeholder="Alt text"
            className="ml-1 w-56 rounded border border-slate-200 px-1.5 py-0.5"
            value={alt ?? ''}
            onChange={(e) => updateAttributes({ alt: e.target.value })}
          />
        </div>
      )}
    </NodeViewWrapper>
  )
}
