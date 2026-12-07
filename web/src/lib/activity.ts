import type { ActivityEntry } from './api'

export type ActivityPage = { entries: ActivityEntry[]; next?: string }

const verbs: Record<string, string> = {
  'page.create': 'created',
  'page.update': 'edited',
  'page.move': 'moved',
  'page.restore': 'restored an old version of',
  'page.approved': 'approved changes to',
  'page.labels': 'changed labels on',
  'page.properties': 'updated properties of',
  'item.create': 'created',
  'item.update': 'updated',
  'item.transition': 'moved',
  'item.promote': 'promoted',
  'risk.update': 'assessed',
  'risk.acceptance.approve': 'approved accepting',
  'risk.acceptance.reject': 'rejected accepting',
  'comment.create': 'commented on',
  'space.create': 'created the space',
  'space.update': 'updated the space',
}

/** What the actor did, such as "edited" or "commented on". */
export function activityVerb(action: string): string {
  return verbs[action] ?? 'changed'
}

/** How long ago a time was, in words: "just now", "5 min ago", "3 h ago",
 * "yesterday", "4 days ago", then the date. */
export function timeAgo(iso: string, now: Date = new Date()): string {
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return iso
  const min = Math.floor((now.getTime() - t.getTime()) / 60000)
  if (min < 1) return 'just now'
  if (min < 60) return `${min} min ago`
  const h = Math.floor(min / 60)
  if (h < 24) return `${h} h ago`
  const days = Math.floor(h / 24)
  if (days === 1) return 'yesterday'
  if (days < 7) return `${days} days ago`
  return t.toLocaleDateString()
}
