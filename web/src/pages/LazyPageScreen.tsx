import { lazy, Suspense } from 'react'

// The editor is large; load it only when a page or item is opened.
const PageScreen = lazy(() => import('./PageScreen').then((m) => ({ default: m.PageScreen })))

export function LazyPageScreen(props: { spaceKey: string; pageId: string; edit: boolean }) {
  return (
    <Suspense fallback={null}>
      <PageScreen {...props} />
    </Suspense>
  )
}

const ItemScreen = lazy(() => import('./ItemScreen').then((m) => ({ default: m.ItemScreen })))

export function LazyItemScreen(props: { spaceKey: string; itemKey: string }) {
  return (
    <Suspense fallback={null}>
      <ItemScreen {...props} />
    </Suspense>
  )
}
