import { type QueryClient, useQuery } from '@tanstack/react-query'
import { createRootRouteWithContext, createRoute, createRouter, Outlet, redirect } from '@tanstack/react-router'
import { Layout } from './components/Layout'
import { BrandingHead } from './components/AppLogo'
import { Home } from './pages/Home'
import { Board } from './pages/Board'
import { Items } from './pages/Items'
import { LazyItemScreen, LazyPageScreen } from './pages/LazyPageScreen'
import { LazyPollPresent, LazyPolls, LazyPollScreen, LazyVote, LazyVoteEntry } from './pages/LazyPolls'
import { Login } from './pages/Login'
import { SpaceLayout, SpaceOverview } from './pages/Space'
import { Ideas, IdeasRedirect, type IdeasView } from './pages/Ideas'
import { SearchPage } from './pages/Search'
import { NotificationSettings } from './pages/NotificationSettings'
import type { SearchKind } from './lib/api'
import { SpaceSettings } from './pages/SpaceSettings'
import { PageRegister } from './pages/PageRegister'
import { SupportFAQ } from './pages/SupportFAQ'
import { Risks, type RisksView } from './pages/Risks'
import { Contracts } from './pages/Contracts'
import { Tests, type TestsView } from './pages/Tests'
import { Controls, type ControlsView } from './pages/Controls'
import { SpaceControls } from './pages/SpaceControls'
import { SoA } from './pages/SoA'
import { Recurring } from './pages/Recurring'
import { Wheel, type WheelView } from './pages/Wheel'
import { Timeline } from './pages/Timeline'
import type { GroupBy, Zoom } from './lib/timeline'
import { Spaces } from './pages/Spaces'
import { OAuthAuthorize } from './pages/OAuthAuthorize'
import { Tokens } from './pages/Tokens'
import { AiSettings } from './pages/AiSettings'
import { SystemSettings } from './pages/SystemSettings'
import { AccountSettings, ForgotPassword, SetPassword } from './pages/Password'
import { Users } from './pages/Users'
import { Import } from './pages/Import'
import { Report } from './pages/Report'
import { CrmActivities, CrmContacts, CrmContactScreen, CrmDeals, CrmDealScreen, CrmOrganizations, CrmOrganizationScreen, CrmPipeline, CrmStages } from './pages/Crm'
import { CrmSpace } from './components/CrmBits'
import { CrmErasures } from './components/CrmErasure'
import { SecurityLog } from './pages/SecurityLog'
import { Access } from './pages/Access'
import { meQuery } from './lib/session'
import { spaceQuery } from './lib/spaces'

const rootRoute = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  component: function Root() {
    return (
      <>
        <BrandingHead />
        <Outlet />
      </>
    )
  },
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

const setPasswordRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/set-password',
  validateSearch: (s: Record<string, unknown>): { token: string } => ({ token: typeof s.token === 'string' ? s.token : '' }),
  component: function SetPasswordRoute() {
    const { token } = setPasswordRoute.useSearch()
    return <SetPassword token={token} />
  },
})

const forgotPasswordRoute = createRoute({ getParentRoute: () => rootRoute, path: '/forgot-password', component: ForgotPassword })

// OAuth consent for MCP clients: signed in, but without the app layout. The
// raw query string is kept, because router search parsing would retype values.
const oauthAuthorizeRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/oauth/authorize',
  beforeLoad: async ({ context }) => {
    const me = await context.queryClient.ensureQueryData(meQuery)
    if (!me) throw redirect({ to: '/login', search: { redirect: window.location.pathname + window.location.search } })
  },
  component: OAuthAuthorize,
})

// Polls outside the app layout: the presenter's screen and the participants' phones.
const pollStageRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'poll-stage',
  beforeLoad: async ({ context, location }) => {
    const me = await context.queryClient.ensureQueryData(meQuery)
    if (!me) throw redirect({ to: '/login', search: { redirect: location.href } })
  },
})
const presentRoute = createRoute({
  getParentRoute: () => pollStageRoute,
  path: '/present/$pollId',
  component: function PresentRoute() {
    const { pollId } = presentRoute.useParams()
    return <LazyPollPresent key={pollId} id={pollId} />
  },
})
const voteEntryRoute = createRoute({ getParentRoute: () => pollStageRoute, path: '/vote', component: LazyVoteEntry })
const voteRoute = createRoute({
  getParentRoute: () => pollStageRoute,
  path: '/vote/$code',
  component: function VoteRoute() {
    const { code } = voteRoute.useParams()
    return <LazyVote key={code} code={code} />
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
    return <SpaceLayout key={key} spaceKey={key} />
  },
})
const spaceIndexRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: '/',
  component: function SpaceIndex() {
    const { key } = spaceRoute.useParams()
    return <SpaceOverview spaceKey={key} />
  },
})
const pageRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'pages/$pageId',
  validateSearch: (s: Record<string, unknown>): { edit?: boolean } => ({
    edit: s.edit === true || s.edit === 'true' ? true : undefined,
  }),
  component: function PageRoute() {
    const { key, pageId } = pageRoute.useParams()
    const { edit } = pageRoute.useSearch()
    return <LazyPageScreen key={pageId} spaceKey={key} pageId={pageId} edit={!!edit} />
  },
})
const itemsRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'items',
  validateSearch: (s: Record<string, unknown>): { q?: string } => ({ q: typeof s.q === 'string' ? s.q : undefined }),
  component: function ItemsRoute() {
    const { key } = spaceRoute.useParams()
    const { q } = itemsRoute.useSearch()
    const space = useQuery(spaceQuery(key))
    return <Items key={q ?? ''} spaceKey={key} q={q ?? ''} canCreate={space.data?.myRole === 'admin' || space.data?.myRole === 'editor'} isAdmin={space.data?.myRole === 'admin'} />
  },
})
const itemRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'items/$itemKey',
  component: function ItemRoute() {
    const { key, itemKey } = itemRoute.useParams()
    return <LazyItemScreen key={itemKey} spaceKey={key} itemKey={itemKey.toUpperCase()} />
  },
})
const boardRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'board',
  component: function BoardRoute() {
    const { key } = spaceRoute.useParams()
    const space = useQuery(spaceQuery(key))
    if (!space.data) return null
    return <Board spaceKey={key} canEdit={space.data.myRole === 'admin' || space.data.myRole === 'editor'} isAdmin={space.data.myRole === 'admin'} />
  },
})
const registerRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'register',
  component: function RegisterRoute() {
    const { key } = spaceRoute.useParams()
    return <PageRegister spaceKey={key} />
  },
})
const contractsRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'contracts',
  component: function ContractsRoute() {
    const { key } = spaceRoute.useParams()
    return <Contracts spaceKey={key} />
  },
})
const testsRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'tests',
  validateSearch: (s: Record<string, unknown>): { view?: TestsView } => ({
    view: s.view === 'cycles' || s.view === 'traceability' ? s.view : undefined,
  }),
  component: function TestsRoute() {
    const { key } = spaceRoute.useParams()
    const { view } = testsRoute.useSearch()
    return <Tests spaceKey={key} view={view ?? 'cases'} />
  },
})

const pollsRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'polls',
  component: function PollsRoute() {
    const { key } = spaceRoute.useParams()
    return <LazyPolls spaceKey={key} />
  },
})
const pollRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'polls/$pollId',
  component: function PollRoute() {
    const { key, pollId } = pollRoute.useParams()
    return <LazyPollScreen key={pollId} spaceKey={key} id={pollId} />
  },
})

const spaceIdeasRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'ideas',
  validateSearch: (s: Record<string, unknown>): { view?: IdeasView } => ({
    view: s.view === 'matrix' || s.view === 'funnel' ? s.view : undefined,
  }),
  component: function SpaceIdeasRoute() {
    const { key } = spaceRoute.useParams()
    const { view } = spaceIdeasRoute.useSearch()
    return <Ideas spaceKey={key} view={view ?? 'ranked'} />
  },
})

const faqRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'faq',
  component: function FAQRoute() {
    const { key } = spaceRoute.useParams()
    return <SupportFAQ spaceKey={key} />
  },
})
const spaceControlsRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'controls',
  validateSearch: (s: Record<string, unknown>): { control?: string } => ({ control: typeof s.control === 'string' && s.control ? s.control : undefined }),
  component: function SpaceControlsRoute() {
    const { key } = spaceRoute.useParams()
    const { control } = spaceControlsRoute.useSearch()
    return <SpaceControls key={key} spaceKey={key} initial={control} />
  },
})
const soaRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'soa',
  validateSearch: (s: Record<string, unknown>): { framework?: string } => ({ framework: typeof s.framework === 'string' && s.framework ? s.framework : undefined }),
  component: function SoARoute() {
    const { key } = spaceRoute.useParams()
    const { framework } = soaRoute.useSearch()
    return <SoA spaceKey={key} framework={framework ?? ''} />
  },
})
const recurringRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'recurring',
  component: function RecurringRoute() {
    const { key } = spaceRoute.useParams()
    return <Recurring key={key} spaceKey={key} />
  },
})
const settingsRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'settings',
  component: function SettingsRoute() {
    const { key } = spaceRoute.useParams()
    return <SpaceSettings spaceKey={key} />
  },
})
const searchRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/search',
  validateSearch: (s: Record<string, unknown>): { q?: string; kind?: SearchKind; space?: string; label?: string } => ({
    q: typeof s.q === 'string' ? s.q : undefined,
    label: typeof s.label === 'string' && s.label ? s.label : undefined,
    kind: s.kind === 'page' || s.kind === 'item' || s.kind === 'comment' ? s.kind : undefined,
    space: typeof s.space === 'string' && s.space ? s.space : undefined,
  }),
  component: function SearchRoute() {
    const { q, kind, space, label } = searchRoute.useSearch()
    return <SearchPage key={`${q}|${kind}|${space}|${label}`} q={q ?? ''} kind={kind} space={space} label={label} />
  },
})
// Ideas used to be a cross-space page; they now live in ideas spaces.
const ideasRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/ideas',
  validateSearch: (s: Record<string, unknown>): { space?: string } => ({
    space: typeof s.space === 'string' && s.space ? s.space : undefined,
  }),
  component: function IdeasRoute() {
    const { space } = ideasRoute.useSearch()
    return <IdeasRedirect space={space} />
  },
})
const risksRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/risks',
  validateSearch: (s: Record<string, unknown>): { space?: string; all?: boolean; view?: RisksView } => ({
    space: typeof s.space === 'string' && s.space ? s.space : undefined,
    all: s.all === true || s.all === 'true' ? true : undefined,
    view: s.view === 'matrix' ? s.view : undefined,
  }),
  component: function RisksRoute() {
    const { space, all, view } = risksRoute.useSearch()
    return <Risks space={space ?? ''} open={!all} view={view ?? 'register'} />
  },
})
const controlsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/controls',
  validateSearch: (s: Record<string, unknown>): { view?: ControlsView } => ({ view: s.view === 'frameworks' ? s.view : undefined }),
  component: function ControlsRoute() {
    const { view } = controlsRoute.useSearch()
    return <Controls view={view ?? 'overview'} />
  },
})
const wheelRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/wheel',
  validateSearch: (s: Record<string, unknown>): { year?: number; space?: string; view?: WheelView } => ({
    year: Number.isInteger(Number(s.year)) && Number(s.year) >= 2000 && Number(s.year) <= 2100 ? Number(s.year) : undefined,
    space: typeof s.space === 'string' && s.space ? s.space : undefined,
    view: s.view === 'calendar' || s.view === 'list' ? s.view : undefined,
  }),
  component: function WheelRoute() {
    const { year, space, view } = wheelRoute.useSearch()
    return <Wheel year={year ?? new Date().getFullYear()} space={space ?? ''} view={view ?? 'wheel'} />
  },
})
type TimelineParams = { q?: string; group?: GroupBy; zoom?: Zoom; all?: boolean }
const timelineSearch = (s: Record<string, unknown>): TimelineParams => ({
  q: typeof s.q === 'string' && s.q ? s.q : undefined,
  group: s.group === 'space' || s.group === 'assignee' || s.group === 'type' || s.group === 'none' ? s.group : undefined,
  zoom: s.zoom === 'weeks' || s.zoom === 'quarters' ? s.zoom : undefined,
  all: s.all === true || s.all === 'true' ? true : undefined,
})
const spaceTimelineRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'timeline',
  validateSearch: timelineSearch,
  component: function SpaceTimelineRoute() {
    const { key } = spaceRoute.useParams()
    const { q, group, zoom, all } = spaceTimelineRoute.useSearch()
    return <Timeline key={`${key}|${q}`} inSpace space={key} q={q ?? ''} group={group ?? 'parent'} zoom={zoom ?? 'months'} all={!!all} />
  },
})
const timelineRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/timeline',
  validateSearch: (s: Record<string, unknown>): TimelineParams & { space?: string } => ({
    space: typeof s.space === 'string' && s.space ? s.space : undefined,
    ...timelineSearch(s),
  }),
  component: function TimelineRoute() {
    const { space, q, group, zoom, all } = timelineRoute.useSearch()
    return <Timeline key={`${space}|${q}`} space={space ?? ''} q={q ?? ''} group={group ?? 'parent'} zoom={zoom ?? 'months'} all={!!all} />
  },
})
const aiSettingsRoute = createRoute({ getParentRoute: () => appRoute, path: '/settings/ai', component: AiSettings })
const systemSettingsRoute = createRoute({ getParentRoute: () => appRoute, path: '/settings/system', component: SystemSettings })
const usersRoute = createRoute({ getParentRoute: () => appRoute, path: '/settings/users', component: Users })
const importRoute = createRoute({ getParentRoute: () => appRoute, path: '/settings/import', component: Import })
const accountRoute = createRoute({ getParentRoute: () => appRoute, path: '/settings/account', component: AccountSettings })
const tokensRoute = createRoute({ getParentRoute: () => appRoute, path: '/settings/tokens', component: Tokens })
const reportRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/report',
  validateSearch: (s: Record<string, unknown>): { form?: string } => ({ form: typeof s.form === 'string' ? s.form : undefined }),
  component: function ReportRoute() {
    const { form } = reportRoute.useSearch()
    return <Report form={form} />
  },
})
const notificationSettingsRoute = createRoute({ getParentRoute: () => appRoute, path: '/settings/notifications', component: NotificationSettings })
// CRM screens live in CRM spaces; CrmSpace checks the space and role.
const crmRoute = createRoute({
  getParentRoute: () => spaceRoute,
  path: 'crm',
  component: function CrmRoute() {
    const { key } = spaceRoute.useParams()
    return <CrmSpace key={key} spaceKey={key}><Outlet /></CrmSpace>
  },
})
const crmPipelineRoute = createRoute({ getParentRoute: () => crmRoute, path: '/', component: CrmPipeline })
const crmDealsRoute = createRoute({ getParentRoute: () => crmRoute, path: 'deals', component: CrmDeals })
const crmDealRoute = createRoute({
  getParentRoute: () => crmRoute,
  path: 'deals/$id',
  component: function CrmDealRoute() {
    const { id } = crmDealRoute.useParams()
    return <CrmDealScreen key={id} id={id} />
  },
})
const crmOrgsRoute = createRoute({ getParentRoute: () => crmRoute, path: 'organizations', component: CrmOrganizations })
const crmOrgRoute = createRoute({
  getParentRoute: () => crmRoute,
  path: 'organizations/$id',
  component: function CrmOrgRoute() {
    const { id } = crmOrgRoute.useParams()
    return <CrmOrganizationScreen key={id} id={id} />
  },
})
const crmContactsRoute = createRoute({ getParentRoute: () => crmRoute, path: 'contacts', component: CrmContacts })
const crmContactRoute = createRoute({
  getParentRoute: () => crmRoute,
  path: 'contacts/$id',
  component: function CrmContactRoute() {
    const { id } = crmContactRoute.useParams()
    return <CrmContactScreen key={id} id={id} />
  },
})
const crmActivitiesRoute = createRoute({ getParentRoute: () => crmRoute, path: 'activities', component: CrmActivities })
const crmStagesRoute = createRoute({ getParentRoute: () => crmRoute, path: 'stages', component: CrmStages })
const crmErasuresRoute = createRoute({ getParentRoute: () => crmRoute, path: 'erasures', component: CrmErasures })
const securityLogRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/security',
  validateSearch: (s: Record<string, unknown>): { ip?: string } => ({ ip: typeof s.ip === 'string' ? s.ip : undefined }),
  component: function SecurityRoute() {
    const { ip } = securityLogRoute.useSearch()
    return <SecurityLog key={ip ?? ''} initialIp={ip ?? ''} />
  },
})

const accessRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/access',
  validateSearch: (s: Record<string, unknown>): { user?: string } => ({ user: typeof s.user === 'string' ? s.user : undefined }),
  component: function AccessRoute() {
    const { user } = accessRoute.useSearch()
    return <Access key={user ?? ''} initialUser={user} />
  },
})

export const routeTree = rootRoute.addChildren([loginRoute, setPasswordRoute, forgotPasswordRoute, oauthAuthorizeRoute, pollStageRoute.addChildren([presentRoute, voteEntryRoute, voteRoute]), appRoute.addChildren([homeRoute, spacesRoute, ideasRoute, risksRoute, controlsRoute, wheelRoute, timelineRoute, searchRoute, spaceRoute.addChildren([spaceIndexRoute, pageRoute, itemsRoute, itemRoute, boardRoute, registerRoute, faqRoute, contractsRoute, testsRoute, pollsRoute, pollRoute, spaceIdeasRoute, crmRoute.addChildren([crmPipelineRoute, crmDealsRoute, crmDealRoute, crmOrgsRoute, crmOrgRoute, crmContactsRoute, crmContactRoute, crmActivitiesRoute, crmStagesRoute, crmErasuresRoute]), spaceControlsRoute, soaRoute, recurringRoute, spaceTimelineRoute, settingsRoute]), tokensRoute, aiSettingsRoute, systemSettingsRoute, notificationSettingsRoute, usersRoute, importRoute, accountRoute, reportRoute, securityLogRoute, accessRoute])])

export function createAppRouter(queryClient: QueryClient) {
  return createRouter({ routeTree, context: { queryClient } })
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof createAppRouter>
  }
}
