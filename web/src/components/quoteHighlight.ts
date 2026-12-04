import { Extension } from '@tiptap/core'
import type { Node as PMNode } from '@tiptap/pm/model'
import { Plugin } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { type Block, findQuoteRanges } from '../lib/quotes'

/** A comment thread's anchor in the page text. */
export type Anchor = { id: string; quote: string }

function blocks(doc: PMNode): Block[] {
  const out: Block[] = []
  doc.descendants((node, pos) => {
    if (!node.isTextblock) return true
    const runs: Block = []
    node.forEach((child, offset) => {
      if (child.isText && child.text) runs.push({ text: child.text, pos: pos + 1 + offset })
    })
    out.push(runs)
    return false
  })
  return out
}

/** Highlights the text that open comment threads quote. */
export const QuoteHighlight = Extension.create<{ anchors: Anchor[] }>({
  name: 'quoteHighlight',
  addOptions: () => ({ anchors: [] }),
  addProseMirrorPlugins() {
    const anchors = this.options.anchors
    return [
      new Plugin({
        props: {
          decorations(state) {
            if (!anchors.length) return null
            const bs = blocks(state.doc)
            const decos: Decoration[] = []
            for (const a of anchors) {
              const [range] = findQuoteRanges(bs, [a.quote])
              if (range)
                decos.push(
                  Decoration.inline(range[0], range[1], {
                    class: 'comment-highlight',
                    'data-comment-id': a.id,
                  }),
                )
            }
            return DecorationSet.create(state.doc, decos)
          },
        },
      }),
    ]
  },
})
