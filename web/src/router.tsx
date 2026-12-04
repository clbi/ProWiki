import { createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { Layout } from './components/Layout'
import { Home } from './pages/Home'

const rootRoute = createRootRoute({
  component: Layout,
  notFoundComponent: () => <p className="text-slate-600">Page not found.</p>,
})

const homeRoute = createRoute({ getParentRoute: () => rootRoute, path: '/', component: Home })

export const routeTree = rootRoute.addChildren([homeRoute])

export const router = createRouter({ routeTree })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
