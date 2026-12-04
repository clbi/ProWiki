import { lazy, Suspense } from 'react'

// The editor is large; load it only when a page is opened.
const PageScreen = lazy(() => import('./PageScreen').then((m) => ({ default: m.PageScreen })))

export function LazyPageScreen(props: { spaceKey: string; pageId: string; edit: boolean }) {
  return (
    <Suspense fallback={null}>
      <PageScreen {...props} />
    </Suspense>
  )
}
