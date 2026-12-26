import { lazy, Suspense } from 'react'
import { importWithReload } from '../lib/staleChunks'

// Polls bring a QR code generator; load them only when a poll is opened.
const Screen = lazy(importWithReload(() => import('./Polls').then((m) => ({ default: m.PollScreen }))))
const Present = lazy(importWithReload(() => import('./PollPresent').then((m) => ({ default: m.PollPresent }))))
const VoteScreen = lazy(importWithReload(() => import('./Vote').then((m) => ({ default: m.Vote }))))
const Entry = lazy(importWithReload(() => import('./Vote').then((m) => ({ default: m.VoteEntry }))))
const List = lazy(importWithReload(() => import('./Polls').then((m) => ({ default: m.Polls }))))

export const LazyPolls = (props: { spaceKey: string }) => (
  <Suspense fallback={null}>
    <List {...props} />
  </Suspense>
)

export const LazyPollScreen = (props: { spaceKey: string; id: string }) => (
  <Suspense fallback={null}>
    <Screen {...props} />
  </Suspense>
)

export const LazyPollPresent = (props: { id: string }) => (
  <Suspense fallback={null}>
    <Present {...props} />
  </Suspense>
)

export const LazyVote = (props: { code: string }) => (
  <Suspense fallback={null}>
    <VoteScreen {...props} />
  </Suspense>
)

export const LazyVoteEntry = () => (
  <Suspense fallback={null}>
    <Entry />
  </Suspense>
)
