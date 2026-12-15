import type { Mermaid } from 'mermaid'
import { importWithReload } from './staleChunks'

let loader: Promise<Mermaid> | null = null
let seq = 0

/** Loads Mermaid on first use; it is large, so it lives in its own chunk. */
function loadMermaid(): Promise<Mermaid> {
  loader ??= importWithReload(() => import('mermaid'))().then(({ default: m }) => {
    m.initialize({
      startOnLoad: false,
      securityLevel: 'strict',
      theme: 'neutral',
      fontFamily: 'Inter, ui-sans-serif, system-ui, sans-serif',
    })
    return m
  })
  return loader
}

/** Renders Mermaid source to SVG markup. Throws with Mermaid's message on a syntax error. */
export async function renderMermaid(code: string): Promise<string> {
  const m = await loadMermaid()
  await m.parse(code)
  const { svg } = await m.render(`mermaid-${++seq}`, code)
  return svg
}

export const mermaidExample = 'flowchart LR\n  Idea --> Review --> Delivery'
