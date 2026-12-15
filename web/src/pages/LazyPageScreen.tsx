import { lazy, Suspense } from 'react'
import { importWithReload } from '../lib/staleChunks'

// The editor is large; load it only when a page or item is opened.
const PageScreen = lazy(importWithReload(() => import('./PageScreen').then((m) => ({ default: m.PageScreen }))))

export function LazyPageScreen(props: { spaceKey: string; pageId: string; edit: boolean }) {
  return (
    <Suspense fallback={null}>
      <PageScreen {...props} />
    </Suspense>
  )
}

const ItemScreen = lazy(importWithReload(() => import('./ItemScreen').then((m) => ({ default: m.ItemScreen }))))

export function LazyItemScreen(props: { spaceKey: string; itemKey: string }) {
  return (
    <Suspense fallback={null}>
      <ItemScreen {...props} />
    </Suspense>
  )
}
