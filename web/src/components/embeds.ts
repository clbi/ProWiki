import { mergeAttributes, Node } from '@tiptap/core'
import { type ReactNodeViewProps, ReactNodeViewRenderer } from '@tiptap/react'
import type { ComponentType } from 'react'
import type { EmbedKind } from '../lib/embeds'
import { BoardEmbedView, ItemEmbedView, ItemListView } from './EmbedViews'

/** TipTap nodes for embeds of items, item lists and boards in pages (P-21). */
function makeNode(name: EmbedKind, attrs: Record<string, unknown>, View: ComponentType<ReactNodeViewProps>) {
  return Node.create({
    name,
    group: 'block',
    atom: true,
    draggable: true,
    selectable: true,
    addAttributes() {
      return Object.fromEntries(Object.entries(attrs).map(([k, v]) => [k, { default: v }]))
    },
    parseHTML() {
      return [{ tag: `div[data-embed="${name}"]` }]
    },
    renderHTML({ HTMLAttributes }) {
      return ['div', mergeAttributes(HTMLAttributes, { 'data-embed': name })]
    },
    addNodeView() {
      return ReactNodeViewRenderer(View, {
        // Typing in the embed's settings form belongs to the form, not the editor.
        stopEvent: ({ event }) => {
          const t = event.target as HTMLElement | null
          return !!t?.closest('input, textarea, select, button, form')
        },
      })
    },
  })
}

export const ItemEmbed = makeNode('itemEmbed', { key: '' }, ItemEmbedView)
export const ItemListEmbed = makeNode('itemList', { space: '', query: '', limit: 20 }, ItemListView)
export const BoardEmbed = makeNode('boardEmbed', { space: '', query: '' }, BoardEmbedView)

export const embedExtensions = [ItemEmbed, ItemListEmbed, BoardEmbed]

