import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { Tag, X } from 'lucide-react'
import { useId, useState } from 'react'
import { addLabels, labelItemQuery, labelsQuery, suggestions } from '../lib/labels'

const chip = 'inline-flex items-center gap-0.5 rounded bg-slate-100 px-1.5 text-xs text-slate-600'

/**
 * A label as a link. Inside a space with items=true it opens the space's
 * item list filtered on the label; otherwise search across pages and items.
 */
export function LabelChip({ label, spaceKey, items, bare }: { label: string; spaceKey?: string; items?: boolean; bare?: boolean }) {
  const cls = bare ? 'hover:text-brand-700 hover:underline' : clsx(chip, 'hover:bg-brand-50 hover:text-brand-700')
  if (items && spaceKey) {
    return (
      <Link to="/spaces/$key/items" params={{ key: spaceKey }} search={{ q: labelItemQuery(label) }} className={cls} title={`Items labelled ${label}`}>
        {label}
      </Link>
    )
  }
  return (
    <Link to="/search" search={{ label }} className={cls} title={`Pages and items labelled ${label}`}>
      {label}
    </Link>
  )
}

/** A row of label links; nothing when there are no labels. */
export function LabelList({ labels, spaceKey, items, className }: { labels: string[]; spaceKey?: string; items?: boolean; className?: string }) {
  if (labels.length === 0) return null
  return (
    <span className={clsx('inline-flex flex-wrap gap-1', className)}>
      {labels.map((l) => (
        <LabelChip key={l} label={l} spaceKey={spaceKey} items={items} />
      ))}
    </span>
  )
}

/**
 * Edits a list of labels: chips with remove buttons and an input that
 * suggests labels already in use. Enter, comma or space adds; Backspace in
 * an empty input removes the last label. onChange gets the whole new list.
 */
export function LabelEditor({
  labels,
  onChange,
  spaceKey,
  items,
  disabled,
}: {
  labels: string[]
  onChange: (labels: string[]) => void
  spaceKey?: string
  items?: boolean
  disabled?: boolean
}) {
  const [text, setText] = useState('')
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  const listId = useId()
  const all = useQuery({ ...labelsQuery(text), enabled: open })
  const options = suggestions(all.data?.labels ?? [], labels, text)

  const commit = (value: string) => {
    const next = addLabels(labels, value)
    setText('')
    setActive(-1)
    if (next.join() !== labels.join()) onChange(next)
  }
  const remove = (l: string) => onChange(labels.filter((x) => x !== l))

  return (
    <div className="relative">
      <div className="flex flex-wrap items-center gap-1 rounded-md border border-slate-300 bg-white px-1.5 py-1 focus-within:border-brand-500 focus-within:ring-2 focus-within:ring-brand-100">
        {labels.map((l) => (
          <span key={l} className={chip}>
            <LabelChip label={l} spaceKey={spaceKey} items={items} bare />
            <button type="button" aria-label={`Remove label ${l}`} className="text-slate-400 hover:text-red-600" onClick={() => remove(l)} disabled={disabled}>
              <X className="size-3" aria-hidden />
            </button>
          </span>
        ))}
        <input
          aria-label="Add label"
          role="combobox"
          aria-expanded={open && options.length > 0}
          aria-controls={listId}
          aria-autocomplete="list"
          className="min-w-20 flex-1 border-0 bg-transparent px-1 py-0.5 text-sm outline-none"
          placeholder={labels.length ? '' : 'Add labels'}
          value={text}
          disabled={disabled}
          onFocus={() => setOpen(true)}
          onBlur={() => {
            setOpen(false)
            if (text.trim()) commit(text)
          }}
          onChange={(e) => {
            const v = e.target.value
            if (/[\s,]$/.test(v)) commit(v)
            else {
              setText(v)
              setActive(-1)
              setOpen(true)
            }
          }}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown' && options.length) {
              e.preventDefault()
              setActive((active + 1) % options.length)
            } else if (e.key === 'ArrowUp' && options.length) {
              e.preventDefault()
              setActive(active <= 0 ? options.length - 1 : active - 1)
            } else if (e.key === 'Enter') {
              e.preventDefault()
              // The typed text, unless a suggestion was chosen with the arrow keys.
              const pick = open && options[active] ? options[active].label : text
              if (pick.trim()) commit(pick)
            } else if (e.key === 'Tab' && open && text && options.length) {
              e.preventDefault()
              commit(options[Math.max(active, 0)].label)
            } else if (e.key === 'Escape') {
              setOpen(false)
            } else if (e.key === 'Backspace' && !text && labels.length) {
              remove(labels[labels.length - 1])
            }
          }}
        />
      </div>
      {open && options.length > 0 && (
        <ul id={listId} role="listbox" className="absolute z-20 mt-1 max-h-60 w-full overflow-auto rounded-md border border-slate-200 bg-white py-1 text-sm shadow-lg">
          {options.map((o, i) => (
            <li
              key={o.label}
              role="option"
              aria-selected={i === active}
              className={clsx('flex cursor-pointer items-center gap-2 px-3 py-1', i === active && 'bg-brand-50 text-brand-700')}
              onMouseDown={(e) => {
                e.preventDefault()
                commit(o.label)
              }}
              onMouseEnter={() => setActive(i)}
            >
              <Tag className="size-3.5 text-slate-400" aria-hidden />
              <span className="flex-1">{o.label}</span>
              <span className="text-xs text-slate-400">{o.count}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
