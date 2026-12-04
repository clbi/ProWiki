import type { QueryClient } from '@tanstack/react-query'
import { createRootRouteWithContext, createRoute, createRouter, Outlet, redirect } from '@tanstack/react-router'
import { Layout } from './components/Layout'
import { Home } from './pages/Home'
import { Login } from './pages/Login'
import { SpacePage } from './pages/Space'
import { Spaces } from './pages/Spaces'
import { Tokens } from './pages/Tokens'
import { meQuery } from './lib/session'

const rootRoute = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  component: Outlet,
  notFoundComponent: () => <p className="p-8 text-slate-600">Page not found.</p>,
})

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: (s: Record<string, unknown>): { error?: string; redirect?: string } => ({
    error: typeof s.error === 'string' ? s.error : undefined,
    redirect: typeof s.redirect === 'string' ? s.redirect : undefined,
  }),
  component: function LoginRoute() {
    const { error, redirect } = loginRoute.useSearch()
    return <Login error={error} redirect={redirect} />
  },
})

// Pathless layout route: everything inside requires a signed-in user.
const appRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'app',
  beforeLoad: async ({ context, location }) => {
    const me = await context.queryClient.ensureQueryData(meQuery)
    if (!me) throw redirect({ to: '/login', search: { redirect: location.href } })
  },
  component: Layout,
})

const homeRoute = createRoute({ getParentRoute: () => appRoute, path: '/', component: Home })
const spacesRoute = createRoute({ getParentRoute: () => appRoute, path: '/spaces', component: Spaces })
const spaceRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/spaces/$key',
  component: function SpaceRoute() {
    const { key } = spaceRoute.useParams()
    return <SpacePage key={key} spaceKey={key} />
  },
})
const tokensRoute = createRoute({ getParentRoute: () => appRoute, path: '/settings/tokens', component: Tokens })

export const routeTree = rootRoute.addChildren([loginRoute, appRoute.addChildren([homeRoute, spacesRoute, spaceRoute, tokensRoute])])

export function createAppRouter(queryClient: QueryClient) {
  return createRouter({ routeTree, context: { queryClient } })
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof createAppRouter>
  }
}
