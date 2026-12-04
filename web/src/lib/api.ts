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

export type Meta = { name: string; version: string }

export type User = {
  id: string
  email: string
  displayName: string
  globalRole: 'admin' | 'member' | 'guest'
  status: 'active' | 'disabled'
  createdAt: string
  lastLoginAt?: string
}

export type Me = { user: User; groupIds: string[]; hasPassword?: boolean; localAccounts?: boolean }

export type AdminUser = User & { hasPassword: boolean; providers: string[] }

export type PasswordLink = { link: string; purpose: 'invite' | 'reset'; emailSent: boolean }

export type ApiToken = {
  id: string
  name: string
  prefix: string
  readOnly: boolean
  createdAt: string
  expiresAt?: string
  lastUsedAt?: string
  revokedAt?: string
}

export type SpaceRole = 'viewer' | 'editor' | 'admin'
export type SpaceType = 'product' | 'management-system' | 'team' | 'general'

export type Space = {
  id: string
  key: string
  name: string
  description: string
  type: SpaceType
  createdBy?: string
  createdAt: string
  updatedAt: string
  archivedAt?: string
  aiEnabled: boolean
  myRole?: SpaceRole
}

export type Member = {
  principalType: 'user' | 'group'
  principalId: string
  name: string
  email?: string
  role: SpaceRole
}

export type Group = { id: string; name: string; description: string; createdAt: string }

/** Response of /auth/providers (outside the REST API). */
export type Providers = {
  providers: { id: string; name: string; type: string }[]
  devLogin: boolean
  localLogin?: boolean
  passwordReset?: boolean
}

export type Doc = { type: 'doc'; content?: Record<string, unknown>[] }

export type PageNode = {
  id: string
  parentId: string | null
  position: number
  title: string
  canEdit: boolean
  restricted: boolean
}

export type PageView = {
  id: string
  spaceId: string
  spaceKey: string
  parentId: string | null
  title: string
  body: Doc
  version: number
  updatedAt: string
  ancestors: { id: string; title: string }[]
  canEdit: boolean
  restricted: boolean
  watching: boolean
  watchers: number
  properties: PageProperties
  approval: PageApproval
}

export type PageDraft = {
  title: string
  body?: Doc
  authorId: string | null
  authorName: string
  baseVersion: number
  state: 'pending' | 'rejected'
  decidedByName: string
  decisionComment: string
  submittedAt: string
  decidedAt: string | null
}

export type PageApproval = {
  required: boolean
  approvers: RestrictionPrincipal[]
  draft: PageDraft | null
  canApprove: boolean
  canManage: boolean
}

export type PendingApproval = { pageId: string; title: string; spaceKey: string; authorName: string; submittedAt: string }

export type PageStatus = '' | 'draft' | 'in_review' | 'approved' | 'retired'
export type Classification = '' | 'public' | 'internal' | 'confidential' | 'restricted'

export type PageProperties = {
  owner: UserRef | null
  status: PageStatus
  classification: Classification
  reviewDate: string | null
  reviewIntervalMonths: number | null
  reviewDue: boolean
  lastReviewedAt: string | null
  lastReviewedBy: UserRef | null
  custom: Record<string, string>
}

export type TemplateProperties = {
  status: PageStatus
  classification: Classification
  reviewIntervalMonths: number | null
  custom: Record<string, string>
}

export type PageTemplate = {
  id: string
  spaceId: string | null
  scope: 'builtin' | 'global' | 'space'
  name: string
  description: string
  title: string
  body: Doc
  properties: TemplateProperties
  updatedAt: string | null
}

export type RegisterRow = PageProperties & { id: string; parentId: string | null; title: string; version: number; updatedAt: string }

export type PageComment = {
  id: string
  parentId: string | null
  author: UserRef | null
  body: Doc
  quote: string
  resolvedAt: string | null
  resolvedBy: UserRef | null
  createdAt: string
  updatedAt: string
}

export type Attachment = {
  id: string
  spaceId: string
  pageId: string | null
  itemId: string | null
  filename: string
  contentType: string
  size: number
  sha256: string
  uploadedBy: UserRef | null
  createdAt: string
  url: string
}

export type PageVersion = {
  version: number
  title: string
  body?: Doc
  text?: string
  authorName: string
  createdAt: string
  approvedByName?: string
  approvedAt?: string
}

export type RestrictionPrincipal = { type: 'user' | 'group'; id: string; name?: string }
export type Restrictions = { view: RestrictionPrincipal[]; edit: RestrictionPrincipal[] }

export type StatusCategory = 'todo' | 'in_progress' | 'done'

export type Status = { id: string; name: string; category: StatusCategory; position: number; wipLimit: number | null }

export type Transition = { from: string; to: string; name: string; requiredRole: 'editor' | 'admin' | null; requiredFields: string[] }

export type Workflow = { id: string; spaceId: string; name: string; statuses: Status[]; transitions: Transition[] }

export type FieldType = 'text' | 'number' | 'select' | 'multi_select' | 'user' | 'date' | 'url' | 'rating' | 'yes_no'

export type FieldDef = {
  id: string
  key: string
  name: string
  type: FieldType
  options: string[]
  required: boolean
  /** '' or 'screening' (shown as a checklist on the item). */
  group: '' | 'screening'
  /** yes_no fields: answering yes creates a linked item of this type. */
  createsType: string
  createsTitle: string
  /** Groups that may see and change the value; empty means everyone. */
  restrictedGroups?: string[]
}

export type ScoringModel = 'rice' | 'ice' | 'value_effort' | 'weighted'

export type Scoring = {
  model: ScoringModel
  inputs?: Record<string, string>
  criteria?: { field: string; weight: number }[]
  matrixX?: string
  matrixY?: string
}

export type ItemType = {
  id: string
  key: string
  name: string
  description: string
  color: string
  workflowId: string
  level: number
  position: number
  fields: FieldDef[]
  scoring: Scoring | null
  risk: boolean
  milestone: boolean
  dueInDays: number
}

export type Priority = 'lowest' | 'low' | 'medium' | 'high' | 'highest'

export type UserRef = { id: string; displayName: string; email: string }

export type Item = {
  id: string
  key: string
  spaceId: string
  spaceKey: string
  number: number
  typeId: string
  typeKey: string
  typeName: string
  typeColor: string
  typeLevel: number
  statusId: string
  statusName: string
  statusCategory: StatusCategory
  parentId: string | null
  parentKey: string | null
  parentTitle: string | null
  title: string
  description?: Doc | null
  assignee: UserRef | null
  reporter: UserRef | null
  priority: Priority
  labels: string[]
  startDate: string | null
  dueDate: string | null
  estimate: number | null
  fields: Record<string, unknown>
  score: number | null
  promotedToKey: string | null
  rank: number
  version: number
  createdAt: string
  updatedAt: string
  resolvedAt: string | null
}

export type ItemLink = {
  id: string
  type: string
  label: string
  outward: boolean
  itemId: string
  itemKey: string
  itemTitle: string
  statusName: string
  statusCategory: StatusCategory
  typeColor: string
}

export type ItemView = {
  item: Item
  type: ItemType
  statuses: Status[]
  transitions: { id: string; name: string; category: StatusCategory; label: string }[]
  children: Item[]
  links: ItemLink[]
  canEdit: boolean
  myRole: SpaceRole
  fieldUsers: Record<string, UserRef>
  externalLinks: ExternalLink[]
  watching: boolean
  watchers: number
  risk?: RiskView
  controls: ControlRef[]
  restricted?: boolean
}

export type ItemRestrictions = { view: RestrictionPrincipal[]; type: { view: RestrictionPrincipal[] } }

export type Comment = { id: string; author: UserRef | null; body: Doc; createdAt: string; updatedAt: string }

export type HistoryEntry = {
  id: number
  actor: UserRef | null
  createdAt: string
  changes: { field: string; from: unknown; to: unknown }[]
}

export type ExternalLink = {
  id: string
  kind: 'gitlab_branch' | 'gitlab_mr' | 'gitlab_commit' | 'gitlab_pipeline'
  externalId: string
  url: string
  title: string
  state: string
  updatedAt: string
}

export type AutomationAction = {
  type: 'transition' | 'assign' | 'add_label' | 'comment' | 'update'
  status?: string
  user?: string
  label?: string
  text?: string
  patch?: Record<string, unknown>
}

export type AutomationRule = {
  id: string
  spaceId: string
  name: string
  enabled: boolean
  trigger: string
  condition: string
  toStatus: string
  integrationId?: string | null
  event?: string
  actions: AutomationAction[]
  createdAt: string
  updatedAt: string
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

export type GitLabIntegration = {
  id: string
  spaceId: string
  name: string
  url: string
  enabled: boolean
  createdAt: string
  webhookUrl: string
  secret?: string
}

export type WebhookDelivery = {
  id: string
  event: string
  status: 'pending' | 'processed' | 'ignored' | 'failed'
  result: string
  receivedAt: string
  processedAt: string | null
}

export type WebhookMapping = {
  event?: string
  itemKey?: string
  matchField?: string
  matchPath?: string
  fields?: Record<string, string>
  create?: { type: string; title: string; events?: string[]; field?: string } | null
}

export type InboundWebhook = {
  id: string
  spaceId: string
  name: string
  mapping: WebhookMapping
  enabled: boolean
  createdAt: string
  webhookUrl: string
  secret?: string
}

export type OutboundWebhook = {
  id: string
  spaceId: string
  name: string
  url: string
  events: string[]
  secret: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export type OutboundSend = {
  id: string
  event: string
  status: 'pending' | 'retrying' | 'sent' | 'failed'
  attempts: number
  responseCode: number | null
  lastError: string
  createdAt: string
  sentAt: string | null
  payload?: unknown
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
  author?: string
}

export type NotificationKind = 'assigned' | 'comment' | 'status' | 'mention' | 'created'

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

export type NotificationSettings = { email: 'off' | 'instant' | 'daily'; emailEnabled: boolean }

export type RiskLevel = { name: string; color: string; min: number }

export type RiskMatrix = {
  likelihood: string[]
  impact: string[]
  levels: RiskLevel[]
  appetite: number
  approver: 'space_admin' | 'admin'
}

export type Treatment = '' | 'mitigate' | 'accept' | 'transfer' | 'avoid'

export type RiskInput = {
  category: string
  ownerId: string | null
  threat: string
  vulnerability: string
  assets: string
  likelihood: number | null
  impact: number | null
  treatment: Treatment
  treatmentPlan: string
  residualLikelihood: number | null
  residualImpact: number | null
  reviewDate: string | null
}

export type Risk = Omit<RiskInput, 'ownerId'> & {
  itemId: string
  owner: UserRef | null
  inherentScore: number | null
  inherentLevel: RiskLevel | null
  residualScore: number | null
  residualLevel: RiskLevel | null
  aboveAppetite: boolean
  reviewDue: boolean
  acceptance: { status: '' | 'pending' | 'approved' | 'rejected'; requestedBy: UserRef | null; decidedBy: UserRef | null; decidedAt: string | null; note: string }
  updatedAt: string | null
}

export type RiskView = Risk & { canDecide: boolean; needsAdmin: boolean }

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

export type RequirementRef = { id: string; frameworkKey: string; frameworkName: string; ref: string; title: string }

export type LibraryFramework = { key: string; name: string; version: string; description: string; requirementCount: number; installed: boolean }

export type ControlStatus = 'planned' | 'in_progress' | 'implemented' | 'not_applicable'

export type Effectiveness = '' | 'effective' | 'partially_effective' | 'ineffective'

export type ControlLinkKind = 'mitigates' | 'evidence' | 'policy'

export type ControlLink = { id: string; kind: ControlLinkKind; itemKey?: string; pageId?: string; title: string; spaceKey: string; done: boolean }

export type Control = {
  id: string
  spaceId: string
  spaceKey: string
  ref: string
  title: string
  description: string
  owner: UserRef | null
  status: ControlStatus
  effectiveness: Effectiveness
  testFrequencyMonths: number | null
  lastTestedAt: string | null
  nextTestDue: string | null
  testOverdue: boolean
  testsScheduled: boolean
  evidence: string
  requirements: RequirementRef[]
  links: ControlLink[]
  updatedAt: string
}

export type ControlInput = {
  ref: string
  title: string
  description: string
  ownerId: string | null
  status: ControlStatus
  effectiveness: Effectiveness
  testFrequencyMonths: number | null
  lastTestedAt: string | null
  evidence: string
  requirementIds: string[]
  scheduleTests: boolean
}

export type ControlRef = { id: string; ref: string; title: string; spaceKey: string; status: ControlStatus; kind?: ControlLinkKind }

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

export type RecurrenceInput = {
  title: string
  description: string
  type: string
  category: string
  rrule: string
  startDate: string
  leadDays: number
  ownerId: string | null
  priority: Priority
  active: boolean
}

export type WheelEvent = {
  date: string
  title: string
  category: string
  kind: 'recurrence' | 'page_review' | 'risk_review'
  spaceKey: string
  itemKey?: string
  pageId?: string
  recurrenceId?: string
  status?: string
  done: boolean
  planned: boolean
}

export type TimelineLink = { id: string; from: string; to: string }

export type Timeline = { items: Item[]; truncated: boolean; links: TimelineLink[]; milestoneTypes: string[]; editableSpaces: string[] }

export type SpaceTemplate = { key: string; name: string; standard: string; description: string; includes: string[] }
