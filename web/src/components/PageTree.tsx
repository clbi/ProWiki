import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ChevronRight, FileText, Lock, Plus } from 'lucide-react'
import { type DragEvent, useState } from 'react'
import { api, type PageView } from '../lib/api'
import { buildTree, isSelfOrDescendant, pageTreeQuery, type TreeItem } from '../lib/pages'
import { TemplatePicker } from './TemplatePicker'

type Drop = { id: string; where: 'before' | 'after' | 'inside' }

/** Navigation tree of a space's pages with drag-and-drop moving. */
export function PageTree({ spaceKey, canCreate, activeId }: { spaceKey: string; canCreate: boolean; activeId?: string }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const tree = useQuery(pageTreeQuery(spaceKey))
  const [dragging, setDragging] = useState<string | null>(null)
  const [drop, setDrop] = useState<Drop | null>(null)
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())
  const nodes = tree.data?.pages ?? []

  // The parent a new page goes under while the template picker is open (null: root).
  const [picking, setPicking] = useState<{ parentId: string | null } | null>(null)
  const create = useMutation({
    mutationFn: (v: { parentId: string | null; templateId: string | null }) =>
      api<PageView>(`/spaces/${spaceKey}/pages`, {
        method: 'POST',
        body: JSON.stringify(v.templateId ? { parentId: v.parentId, templateId: v.templateId } : { title: 'Untitled', parentId: v.parentId }),
      }),
    onSuccess: (p) => {
      setPicking(null)
      qc.invalidateQueries({ queryKey: pageTreeQuery(spaceKey).queryKey })
      navigate({ to: '/spaces/$key/pages/$pageId', params: { key: spaceKey, pageId: p.id }, search: { edit: true } })
    },
  })
  const move = useMutation({
    mutationFn: (m: { id: string; parentId: string | null; index: number }) =>
      api(`/pages/${m.id}/move`, { method: 'POST', body: JSON.stringify({ parentId: m.parentId, index: m.index }) }),
    onSettled: () => qc.invalidateQueries({ queryKey: pageTreeQuery(spaceKey).queryKey }),
  })

  function onDragOver(e: DragEvent, item: TreeItem) {
    if (!dragging || isSelfOrDescendant(nodes, dragging, item.id)) return
    e.preventDefault()
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
    const y = (e.clientY - rect.top) / rect.height
    setDrop({ id: item.id, where: y < 0.25 ? 'before' : y > 0.75 ? 'after' : 'inside' })
  }

  function onDrop(e: DragEvent) {
    e.preventDefault()
    if (!dragging || !drop) return
    const target = nodes.find((n) => n.id === drop.id)!
    if (drop.where === 'inside') {
      const count = nodes.filter((n) => n.parentId === target.id && n.id !== dragging).length
      move.mutate({ id: dragging, parentId: target.id, index: count })
    } else {
      const siblings = nodes
        .filter((n) => n.parentId === target.parentId && n.id !== dragging)
        .sort((a, b) => a.position - b.position)
      const idx = siblings.findIndex((n) => n.id === target.id)
      move.mutate({ id: dragging, parentId: target.parentId, index: drop.where === 'before' ? idx : idx + 1 })
    }
    setDragging(null)
    setDrop(null)
  }

  function renderItems(items: TreeItem[], depth: number) {
    return (
      <ul role={depth === 0 ? 'tree' : 'group'} aria-label={depth === 0 ? 'Pages' : undefined}>
        {items.map((item) => {
          const open = !collapsed.has(item.id)
          const d = drop?.id === item.id ? drop.where : null
          return (
            <li key={item.id} role="treeitem" aria-expanded={item.children.length ? open : undefined}>
              <div
                draggable={item.canEdit}
                onDragStart={(e) => {
                  e.dataTransfer.effectAllowed = 'move'
                  setDragging(item.id)
                }}
                onDragEnd={() => {
                  setDragging(null)
                  setDrop(null)
                }}
                onDragOver={(e) => onDragOver(e, item)}
                onDragLeave={() => setDrop((cur) => (cur?.id === item.id ? null : cur))}
                onDrop={onDrop}
                style={{ paddingLeft: depth * 14 + 4 }}
                className={clsx(
                  'group flex items-center gap-1 rounded-md py-1 pr-1 text-sm',
                  item.id === activeId ? 'bg-brand-50 font-medium text-brand-700' : 'text-slate-700 hover:bg-slate-100',
                  d === 'inside' && 'ring-2 ring-brand-500',
                  d === 'before' && 'shadow-[inset_0_2px_0_0] shadow-brand-500',
                  d === 'after' && 'shadow-[inset_0_-2px_0_0] shadow-brand-500',
                  dragging === item.id && 'opacity-40',
                )}
              >
                <button
                  type="button"
                  aria-label={open ? 'Collapse' : 'Expand'}
                  onClick={() =>
                    setCollapsed((s) => {
                      const n = new Set(s)
                      if (n.has(item.id)) n.delete(item.id)
                      else n.add(item.id)
                      return n
                    })
                  }
                  className={clsx('rounded p-0.5 text-slate-400 hover:bg-slate-200', !item.children.length && 'invisible')}
                >
                  <ChevronRight className={clsx('size-3.5 transition-transform', open && 'rotate-90')} aria-hidden />
                </button>
                <Link
                  to="/spaces/$key/pages/$pageId"
                  params={{ key: spaceKey, pageId: item.id }}
                  className="flex min-w-0 flex-1 items-center gap-1.5"
                >
                  <FileText className="size-3.5 shrink-0 text-slate-400" aria-hidden />
                  <span className="truncate">{item.title}</span>
                  {item.restricted && <Lock className="size-3 shrink-0 text-amber-600" aria-label="Restricted" />}
                </Link>
                {item.canEdit && (
                  <button
                    type="button"
                    title="Add child page"
                    aria-label={`Add page under ${item.title}`}
                    onClick={() => setPicking({ parentId: item.id })}
                    className="rounded p-0.5 text-slate-500 opacity-0 group-hover:opacity-100 hover:bg-slate-200 focus:opacity-100"
                  >
                    <Plus className="size-3.5" aria-hidden />
                  </button>
                )}
              </div>
              {open && item.children.length > 0 && renderItems(item.children, depth + 1)}
            </li>
          )
        })}
      </ul>
    )
  }

  return (
    <nav className="text-sm" aria-label="Page tree">
      <div className="mb-1 flex items-center justify-between px-1">
        <span className="text-xs font-semibold tracking-wide text-slate-500 uppercase">Pages</span>
        {canCreate && (
          <button
            type="button"
            onClick={() => setPicking({ parentId: null })}
            className="flex items-center gap-1 rounded px-1.5 py-0.5 text-xs text-slate-600 hover:bg-slate-100"
          >
            <Plus className="size-3.5" aria-hidden /> New page
          </button>
        )}
      </div>
      {renderItems(buildTree(nodes), 0)}
      {tree.data && nodes.length === 0 && <p className="px-2 py-1 text-slate-500">No pages yet.</p>}
      {picking && (
        <TemplatePicker
          spaceKey={spaceKey}
          busy={create.isPending}
          onClose={() => setPicking(null)}
          onPick={(templateId) => create.mutate({ parentId: picking.parentId, templateId })}
        />
      )}
    </nav>
  )
}
