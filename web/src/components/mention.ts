import Mention from '@tiptap/extension-mention'
import type { SuggestionKeyDownProps, SuggestionProps } from '@tiptap/suggestion'
import { api, type User } from '../lib/api'

type Item = { id: string; label: string; email: string }

/**
 * @mentions in comments: type "@" and a name to pick a user. The mention is
 * stored as a node with the user's id, which the server uses to notify them.
 * The suggestion list is a small DOM popup so the editor needs no extra UI
 * library.
 */
export const MentionExtension = Mention.configure({
  HTMLAttributes: { class: 'mention' },
  renderText: ({ node }) => `@${node.attrs.label ?? node.attrs.id}`,
  renderHTML: ({ options, node }) => ['span', { ...options.HTMLAttributes, 'data-user-id': node.attrs.id }, `@${node.attrs.label ?? ''}`],
  suggestion: {
    items: async ({ query }): Promise<Item[]> => {
      if (!query) return []
      try {
        const res = await api<{ users: User[] }>(`/users?q=${encodeURIComponent(query)}`)
        return res.users.slice(0, 6).map((u) => ({ id: u.id, label: u.displayName, email: u.email }))
      } catch {
        return []
      }
    },
    render: () => {
      let el: HTMLDivElement | null = null
      let items: Item[] = []
      let index = 0
      let pick: ((i: Item) => void) | null = null

      const draw = (props: SuggestionProps<Item>) => {
        items = props.items
        pick = (i) => props.command({ id: i.id, label: i.label })
        if (!el) return
        el.replaceChildren()
        if (items.length === 0) {
          el.style.display = 'none'
          return
        }
        el.style.display = 'block'
        items.forEach((it, i) => {
          const b = document.createElement('button')
          b.type = 'button'
          b.setAttribute('role', 'option')
          b.setAttribute('aria-selected', String(i === index))
          b.className = 'mention-option' + (i === index ? ' is-active' : '')
          const name = document.createElement('span')
          name.textContent = it.label
          const email = document.createElement('span')
          email.className = 'mention-email'
          email.textContent = it.email
          b.append(name, email)
          b.addEventListener('mousedown', (e) => {
            e.preventDefault()
            pick?.(it)
          })
          el!.appendChild(b)
        })
        const rect = props.clientRect?.()
        if (rect) {
          el.style.left = `${rect.left + window.scrollX}px`
          el.style.top = `${rect.bottom + window.scrollY + 4}px`
        }
      }

      return {
        onStart: (props) => {
          el = document.createElement('div')
          el.className = 'mention-list'
          el.setAttribute('role', 'listbox')
          el.setAttribute('aria-label', 'Mention a user')
          document.body.appendChild(el)
          index = 0
          draw(props)
        },
        onUpdate: (props) => {
          index = 0
          draw(props)
        },
        onKeyDown: ({ event }: SuggestionKeyDownProps) => {
          if (items.length === 0) return false
          if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            index = (index + (event.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length
            el?.querySelectorAll('button').forEach((b, i) => {
              b.classList.toggle('is-active', i === index)
              b.setAttribute('aria-selected', String(i === index))
            })
            return true
          }
          if (event.key === 'Enter' || event.key === 'Tab') {
            pick?.(items[index])
            return true
          }
          if (event.key === 'Escape') {
            if (el) el.style.display = 'none'
            return true
          }
          return false
        },
        onExit: () => {
          el?.remove()
          el = null
        },
      }
    },
  },
})
