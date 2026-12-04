import { mergeAttributes, Node } from '@tiptap/core'
import CodeBlock from '@tiptap/extension-code-block'
import Image from '@tiptap/extension-image'
import { ReactNodeViewRenderer } from '@tiptap/react'
import { CalloutView, CodeBlockView, ImageView } from './BlockViews'

// Controls inside a node view belong to the control, not the editor.
const stopEvent = ({ event }: { event: Event }) => !!(event.target as HTMLElement | null)?.closest('input, textarea, select, button')

/** Code blocks with a node view that renders "mermaid" blocks as diagrams. */
export const DiagramCodeBlock = CodeBlock.extend({
  addNodeView() {
    return ReactNodeViewRenderer(CodeBlockView, { stopEvent })
  },
})

/** Images with an optional width in percent. */
export const SizedImage = Image.extend({
  addAttributes() {
    return {
      ...this.parent?.(),
      width: {
        default: null,
        parseHTML: (el) => Number(el.getAttribute('data-width')) || null,
        renderHTML: (a) => (a.width ? { 'data-width': a.width, style: `width: ${a.width}%` } : {}),
      },
    }
  },
  addNodeView() {
    return ReactNodeViewRenderer(ImageView, { stopEvent })
  },
}).configure({ allowBase64: false })

declare module '@tiptap/core' {
  interface Commands<ReturnType> {
    callout: {
      /** Wraps the selection in a callout, or lifts it out of one. */
      toggleCallout: () => ReturnType
    }
  }
}

/** Callout panels holding other blocks. */
export const Callout = Node.create({
  name: 'callout',
  group: 'block',
  content: 'block+',
  defining: true,
  addAttributes() {
    return { tone: { default: 'info', parseHTML: (el) => el.getAttribute('data-callout') ?? 'info', renderHTML: (a) => ({ 'data-callout': a.tone }) } }
  },
  parseHTML() {
    return [{ tag: 'div[data-callout]' }]
  },
  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes), 0]
  },
  addCommands() {
    return {
      toggleCallout:
        () =>
        ({ editor, commands }) =>
          editor.isActive('callout') ? commands.lift('callout') : commands.wrapIn('callout'),
    }
  },
  addKeyboardShortcuts() {
    return {
      // Enter on an empty last paragraph leaves the callout.
      Enter: ({ editor }) => {
        const { $from, empty } = editor.state.selection
        if (!empty || $from.depth < 2) return false
        const parent = $from.node(-1)
        if (parent.type.name !== this.name || $from.parent.content.size > 0 || $from.index(-1) !== parent.childCount - 1) return false
        return editor.commands.lift(this.name)
      },
    }
  },
  addNodeView() {
    return ReactNodeViewRenderer(CalloutView, { stopEvent })
  },
})

export const blockExtensions = [DiagramCodeBlock, SizedImage, Callout]
