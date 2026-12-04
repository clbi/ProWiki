/** A run of text in a document and the document position of its first character. */
export type TextRun = { text: string; pos: number }

/** A text block: its runs in order. */
export type Block = TextRun[]

/**
 * Finds where each quote appears in the document, as [from, to] position
 * ranges. Quotes are matched inside one text block; a quote that spans blocks
 * is matched by its first line. Whitespace runs compare equal.
 */
export function findQuoteRanges(blocks: Block[], quotes: string[]): [number, number][] {
  const out: [number, number][] = []
  for (const raw of quotes) {
    const q = normalize(raw.split('\n').find((l) => l.trim()) ?? '')
    if (!q) continue
    for (const block of blocks) {
      let text = ''
      const posAt: number[] = []
      for (const run of block) {
        for (let i = 0; i < run.text.length; i++) {
          const ch = /\s/.test(run.text[i]) ? ' ' : run.text[i]
          if (ch === ' ' && text.endsWith(' ')) continue
          text += ch
          posAt.push(run.pos + i)
        }
      }
      const at = text.indexOf(q)
      if (at >= 0) {
        out.push([posAt[at], posAt[at + q.length - 1] + 1])
        break
      }
    }
  }
  return out
}

function normalize(s: string): string {
  return s.replace(/\s+/g, ' ').trim()
}
