import type {
  ControlRef,
  Item,
  ItemType,
  PageProperties,
  Priority,
  Risk,
  RiskMatrix,
  User,
  UserRef,
} from './api.gen'
export type {
  ActivityEntry,
  AdminUser,
  ApiToken,
  Attachment,
  AutomationAction,
  AutomationRule,
  Classification,
  Comment,
  Control,
  ControlInput,
  ControlLink,
  ControlLinkKind,
  ControlRef,
  ControlStatus,
  Effectiveness,
  ExternalLink,
  FieldDef,
  GitLabIntegration,
  Group,
  InboundWebhook,
  Item,
  ItemLink,
  ItemRestrictions,
  ItemStatRow,
  ItemStats,
  ItemType,
  ItemView,
  Member,
  DeniedGroup,
  Meta,
  NotificationSettings,
  OutboundSend,
  OutboundWebhook,
  PageApproval,
  PageComment,
  PageDraft,
  PageNode,
  PageProperties,
  PageStatus,
  PageTemplate,
  PageVersion,
  PageView,
  PasswordLink,
  Priority,
  RecurrenceInput,
  Report,
  ReportForm,
  RequirementRef,
  RestrictionPrincipal,
  Restrictions,
  Risk,
  RiskInput,
  RiskLevel,
  RiskMatrix,
  RiskView,
  Scoring,
  Space,
  SpaceContents,
  SpaceRole,
  SpaceType,
  SpaceTypeInfo,
  Status,
  TemplateProperties,
  Transition,
  Treatment,
  User,
  UserRef,
  WebhookDelivery,
  WebhookMapping,
  Workflow,
} from './api.gen'

export type ApiError = { code: string; message: string }

export class ApiRequestError extends Error {
  status: number
  code: string

  constructor(status: number, body: ApiError) {
    super(body.message)
    this.status = status
    this.code = body.code
  }
}

const safeMethods = new Set(['GET', 'HEAD', 'OPTIONS'])

/** Calls ProWiki. Session cookies are sent automatically; state-changing
 * requests carry the CSRF header the server requires for cookie auth. */
export async function request<T>(url: string, init: RequestInit = {}): Promise<T> {
  const method = (init.method ?? 'GET').toUpperCase()
  const headers = new Headers(init.headers)
  headers.set('Accept', 'application/json')
  if (!safeMethods.has(method)) headers.set('X-ProWiki-CSRF', '1')
  // FormData sets its own multipart content type with the boundary.
  if (init.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')

  const res = await fetch(url, { ...init, method, headers, credentials: 'same-origin' })
  if (!res.ok) {
    const body = await res.json().catch(() => ({ error: { code: 'unknown', message: res.statusText } }))
    throw new ApiRequestError(res.status, body.error)
  }
  // 204 and 202 (queued) answers may have no body.
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

/** Calls the REST API under /api/v1. */
export function api<T>(path: string, init?: RequestInit): Promise<T> {
  return request<T>(`/api/v1${path}`, init)
}

export type Me = { user: User; groupIds: string[]; hasPassword?: boolean; localAccounts?: boolean }

/** Response of /auth/providers (outside the REST API). */
export type Providers = {
  providers: { id: string; name: string; type: string }[]
  devLogin: boolean
  localLogin?: boolean
  passwordReset?: boolean
}

export type Doc = { type: 'doc'; content?: Record<string, unknown>[] }

export type PendingApproval = { pageId: string; title: string; spaceKey: string; authorName: string; submittedAt: string }

export type RegisterRow = PageProperties & { id: string; parentId: string | null; title: string; version: number; updatedAt: string; labels: string[] }

export type StatusCategory = 'todo' | 'in_progress' | 'done'

export type FieldType = 'text' | 'number' | 'select' | 'multi_select' | 'user' | 'date' | 'url' | 'rating' | 'yes_no'

export type ScoringModel = 'rice' | 'ice' | 'value_effort' | 'weighted'

export type HistoryEntry = {
  id: number
  actor: UserRef | null
  createdAt: string
  changes: { field: string; from: unknown; to: unknown }[]
}

export type AutomationRun = {
  id: number
  ruleId: string
  ruleName: string
  itemKey: string | null
  trigger: string
  outcome: 'done' | 'skipped' | 'failed'
  message: string
  createdAt: string
}

export type PortfolioType = Pick<ItemType, 'id' | 'key' | 'name' | 'color' | 'fields' | 'scoring'> & { spaceKey: string }

export type Portfolio = {
  items: Item[]
  types: PortfolioType[]
  funnel: { status: string; category: StatusCategory; count: number }[]
  truncated: boolean
}

export type SearchKind = 'page' | 'item' | 'comment'

export type SearchResult = {
  kind: SearchKind
  id: string
  title: string
  /** Matching text; highlighted parts are wrapped in \u0002 and \u0003. */
  snippet: string
  spaceKey: string
  spaceName: string
  updatedAt: string
  rank: number
  pageId?: string
  itemKey?: string
  typeName?: string
  typeColor?: string
  statusName?: string
  statusCategory?: StatusCategory
  /** Pages and items. */
  labels?: string[]
  author?: string
}

export type NotificationKind = 'assigned' | 'comment' | 'status' | 'mention' | 'created' | 'updated' | 'reminder' | 'security' | 'backup'

export type AppNotification = {
  id: string
  kind: NotificationKind
  title: string
  /** What happened, e.g. "Anna moved it from Backlog to Done". */
  body: string
  link: string
  actor: UserRef | null
  createdAt: string
  readAt: string | null
}

export type RiskRow = Risk & { key: string; title: string; spaceKey: string; spaceName: string; status: string; statusCategory: StatusCategory }

export type RiskRegister = { matrix: RiskMatrix; risks: RiskRow[]; heat: { inherent: number[][]; residual: number[][] } }

export type Framework = {
  id: string
  key: string
  name: string
  version: string
  description: string
  source: 'library' | 'import'
  requirementCount: number
  updatedAt: string
}

export type Requirement = { id: string; ref: string; title: string; description: string; section: string }

export type LibraryFramework = { key: string; name: string; version: string; description: string; requirementCount: number; installed: boolean }

export type Coverage = 'covered' | 'partial' | 'gap' | 'not_applicable'

export type SoARow = Requirement & { applicable: boolean; justification: string; coverage: Coverage; controls: ControlRef[] }

export type SoASummary = { total: number; applicable: number; covered: number; partial: number; gap: number; notApplicable: number }

export type Posture = {
  spaceKey: string
  spaceName: string
  frameworkKey: string
  frameworkName: string
  summary: SoASummary
  controls: number
  testsOverdue: number
  evidenceOverdue: number
}

export type Occurrence = { dueDate: string; itemKey: string | null; status: string; done: boolean }

export type Recurrence = {
  id: string
  spaceId: string
  spaceKey: string
  title: string
  description: string
  type: string
  typeName: string
  typeColor: string
  category: string
  rrule: string
  startDate: string
  leadDays: number
  owner: UserRef | null
  priority: Priority
  active: boolean
  controlId: string | null
  controlRef: string | null
  upcoming: string[]
  recent: Occurrence[]
  updatedAt: string
}

export type WheelEvent = {
  date: string
  title: string
  category: string
  kind: 'recurrence' | 'page_review' | 'risk_review' | 'contract_notice' | 'contract_end' | 'control_evidence'
  spaceKey: string
  itemKey?: string
  pageId?: string
  recurrenceId?: string
  controlId?: string
  status?: string
  done: boolean
  planned: boolean
}

export type TimelineLink = { id: string; from: string; to: string }

export type Timeline = { items: Item[]; truncated: boolean; links: TimelineLink[]; milestoneTypes: string[]; editableSpaces: string[] }

export type SpaceTemplate = { key: string; name: string; standard: string; description: string; includes: string[] }
