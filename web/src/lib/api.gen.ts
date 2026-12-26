// Code generated from internal/server/openapi.yaml by internal/apitypes. DO NOT EDIT.
// Regenerate with: npm run gen:types

export type AISettings = {
  /** Turns the MCP server at /mcp on */
  mcpEnabled: boolean
  /** Lets MCP clients use tools that change data */
  mcpWrite: boolean
  /** Who may use the write tools: every user, or only members of mcpWriteGroups */
  mcpWriteAccess: 'everyone' | 'groups'
  /** Groups whose members may change data through MCP when mcpWriteAccess is groups */
  mcpWriteGroups: string[]
  /** MCP client apps that may ask users for access over OAuth. Entries are URI patterns: a port of * matches any port, a path segment of * any one segment. Leave out to keep the saved list. */
  mcpClients: MCPClient[]
  mcpEntra: MCPEntra
  assistantEnabled: boolean
  provider: 'bedrock' | 'anthropic' | 'openai' | 'azure-openai'
  bedrockRegion: string
  /** Model or inference profile id */
  bedrockModel: string
  /** Model for the Claude API or OpenAI, or the Azure OpenAI deployment name */
  model: string
  /** Azure OpenAI resource endpoint, OpenAI-compatible server, or Claude API gateway */
  baseUrl: string
  /** Write tools the assistant runs without asking */
  autoApply: string[]
  /** Which providers have an API key in the server environment (responses only) */
  keys?: {
    anthropic: boolean
    openai: boolean
    azureOpenai: boolean
  }
}

export type AccessGrant = AccessPrincipal & {
  role: SpaceRole
}

export type AccessItemRestriction = {
  id: string
  /** Item key */
  key: string
  title: string
  /** Items of a restricted type */
  items?: number
  allowed: AccessPrincipal[]
}

export type AccessPrincipal = {
  type: 'user' | 'group'
  id: string
  name: string
  email?: string
  /** Users in a group */
  members?: number
  /** The user or group no longer exists */
  missing?: boolean
}

export type AccessRestrictions = {
  pages: {
    pageId: string
    title: string
    view: AccessPrincipal[]
    edit: AccessPrincipal[]
  }[]
  items: AccessItemRestriction[]
  types: AccessItemRestriction[]
  fields: {
    type: string
    field: string
    groups: AccessPrincipal[]
  }[]
}

export type AccessSpace = {
  id: string
  key: string
  name: string
  type: SpaceType
  archived: boolean
  aiEnabled: boolean
  grants: AccessGrant[]
  denied: AccessPrincipal[]
  restrictedPages: number
  restrictedItems: number
  restrictedTypes: number
  restrictedFields: number
}

export type AccessUserItem = {
  id: string
  key: string
  title: string
  canView: boolean
}

export type ActivityEntry = {
  id: string
  at: string
  /** Audit action of the newest change, such as page.update, item.create or comment.create */
  action: string
  objectType: 'page' | 'item' | 'space'
  title: string
  link: string
  spaceKey: string
  spaceName: string
  pageId: string
  itemKey: string
  /** Who made the change; null for changes made by ProWiki itself */
  actor: null | {
    id: string
    displayName: string
  }
  detail: string
  /** How many changes this entry stands for */
  count: number
}

export type AdminUser = User & {
  hasPassword: boolean
  /** Identity providers the user has signed in with */
  providers: string[]
}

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

export type Attachment = {
  id: string
  spaceId: string
  pageId: string | null
  itemId: string | null
  controlId?: string
  filename: string
  /** Detected from the content */
  contentType: string
  size: number
  sha256: string
  uploadedBy: UserRef | null
  createdAt: string
  /** Download path */
  url: string
}

export type AutomationAction = {
  type: 'transition' | 'assign' | 'add_label' | 'comment' | 'update'
  /** transition: target status name */
  status?: string
  /** assign: user id, reporter or none */
  user?: string
  label?: string
  /** comment: text with {{url}}, {{ref}}, {{title}}, {{user}} placeholders from the event */
  text?: string
  /** update: an item patch */
  patch?: Record<string, unknown>
}

export type AutomationRule = {
  id: string
  spaceId: string
  name: string
  enabled: boolean
  trigger: 'item.created' | 'item.transitioned' | 'gitlab.branch.created' | 'gitlab.mr.opened' | 'gitlab.mr.merged' | 'gitlab.mr.closed' | 'gitlab.pipeline.failed' | 'gitlab.pipeline.succeeded' | 'webhook.received'
  /** Query the item must match */
  condition: string
  /** item.transitioned only: the target status */
  toStatus: string
  /** webhook.received only: limit to one inbound webhook */
  integrationId: string | null
  /** webhook.received only: limit to one event name */
  event: string
  actions: AutomationAction[]
  createdAt: string
  updatedAt: string
}

export type BackupRun = {
  id: string
  /** Folder of the backup in the storage, under backups/ */
  name: string
  trigger: 'scheduled' | 'manual'
  state: 'running' | 'succeeded' | 'failed'
  target: string
  startedBy: {
    id: string
    displayName: string
  } | null
  startedAt: string
  finishedAt: string | null
  parts: number
  /** Bytes stored */
  size: number
  tables: number
  rows: number
  /** Attachments from storage outside the database */
  files: number
  /** Attachments that could not be read and are not in the backup */
  missing: number
  error?: string
  /** When retention deleted the backup's files */
  deletedAt: string | null
}

export type BackupSchedule = 'daily' | 'monday' | 'tuesday' | 'wednesday' | 'thursday' | 'friday' | 'saturday' | 'sunday'

/** An empty target turns backups off */
export type BackupSettings = {
  target: BackupTarget
  schedule: BackupSchedule
  /** 0 to 23 (UTC) */
  hour: number
  /** 1 to 1000; defaults to 14 */
  keep: number
  /** At least 16 characters. Leave out to keep the saved one. Backups cannot be restored without it */
  passphrase: string | null
}

/** Storage backups go to, with that storage's settings; empty turns backups off */
export type BackupTarget = '' | 'local' | 's3' | 'sharepoint'

export type Branding = {
  /** App name shown in the top left corner and the browser tab */
  name: string
  /** Custom logo path; empty shows the default logo */
  logoUrl: string
  /** Accent colour as #rrggbb; empty shows the default petrol */
  accentColor: string
}

export type Classification = '' | 'public' | 'internal' | 'confidential' | 'restricted'

export type Comment = {
  id: string
  author: UserRef | null
  body: Document
  createdAt: string
  updatedAt: string
}

export type ContractRow = {
  key: string
  title: string
  spaceKey: string
  status: string
  statusCategory: 'todo' | 'in_progress' | 'done'
  /** The contract owner field */
  owner: UserRef | null
  /** Custom field values the caller may see */
  fields: Record<string, unknown>
  /** End date minus the notice period */
  noticeDeadline: string | null
  /** Days from today to the notice deadline; negative once passed */
  daysToNotice: number | null
  /** For active and expiring contracts */
  attention: '' | 'notice' | 'passed'
  /** Items the contract is linked to with "is contract for" */
  vendors: {
    key: string
    title: string
  }[]
}

export type Control = {
  id: string
  spaceId: string
  spaceKey: string
  ref: string
  title: string
  description: string
  owner: UserRef | null | null
  status: ControlStatus
  effectiveness: Effectiveness
  testFrequencyMonths: number | null
  lastTestedAt: string | null
  nextTestDue: string | null
  testOverdue: boolean
  /** Recurring test items are scheduled */
  testsScheduled: boolean
  evidence: string
  evidenceFrequencyMonths: number | null
  lastEvidenceAt: string | null
  nextEvidenceDue: string | null
  /** The due date has passed */
  evidenceOverdue: boolean
  requirements: RequirementRef[]
  links: ControlLink[]
  updatedAt: string
}

export type ControlInput = {
  ref: string
  title: string
  description?: string
  ownerId?: string | null
  status?: ControlStatus
  effectiveness?: Effectiveness
  testFrequencyMonths?: number | null
  lastTestedAt?: string | null
  evidence?: string
  /** Months between evidence collections; the owner is reminded when evidence is due */
  evidenceFrequencyMonths?: number | null
  /** When evidence was last collected. Attaching a file or linking an evidence item sets it to today */
  lastEvidenceAt?: string | null
  requirementIds?: string[]
  /** Create recurring test items every testFrequencyMonths */
  scheduleTests?: boolean
}

export type ControlLink = {
  id: string
  kind: ControlLinkKind
  itemKey?: string
  pageId?: string
  title: string
  spaceKey: string
  done: boolean
}

export type ControlLinkKind = 'mitigates' | 'evidence' | 'policy'

/** Any ControlInput properties to change, and requirement ids to add to or remove from the mapping. */
export type ControlPatch = ControlInput & {
  addRequirementIds: string[]
  removeRequirementIds: string[]
}

/** A control linked to an item */
export type ControlRef = {
  id: string
  ref: string
  title: string
  spaceKey: string
  status: ControlStatus
  kind: ControlLinkKind | ''
}

export type ControlStatus = 'planned' | 'in_progress' | 'implemented' | 'not_applicable'

export type Conversation = {
  messages: SupportMessage[]
  defaults: {
    to: string[]
    cc: string[]
    mailboxId: string
  }
  mailboxes: {
    id: string
    name: string
    address: string
  }[]
  canReply: boolean
  /** Whether AI can draft replies here */
  aiDrafts: boolean
}

export type CrmActivity = {
  id: string
  kind: CrmActivityKind
  subject: string
  notes: string
  dueAt: string | null
  done: boolean
  doneAt: string | null
  deal: CrmRef | null
  contact: CrmRef | null
  organization: CrmRef | null
  owner: UserRef | null
  createdBy: UserRef | null
  createdAt: string
}

export type CrmActivityInput = {
  kind?: CrmActivityKind
  subject?: string
  notes?: string
  dueAt?: string
  /** Removes the due date */
  clearDue?: boolean
  done?: boolean
  dealId?: string
  contactId?: string
  organizationId?: string
  ownerId?: string
}

export type CrmActivityKind = 'call' | 'meeting' | 'email' | 'task' | 'note'

export type CrmContact = {
  id: string
  name: string
  email: string
  phone: string
  jobTitle: string
  notes: string
  organization: CrmRef | null
  owner: UserRef | null
  openDeals: number
  createdAt: string
  updatedAt: string
}

export type CrmContactInput = {
  name?: string
  email?: string
  phone?: string
  jobTitle?: string
  notes?: string
  /** An organization id, or empty for none */
  organizationId?: string
  /** A user id, or empty for none */
  ownerId?: string
}

export type CrmDeal = {
  id: string
  title: string
  value: number
  /** Three-letter currency code */
  currency: string
  stage: CrmRef
  /** The stage's win probability in percent */
  probability: number
  status: CrmDealStatus
  lostReason: string
  organization: CrmRef | null
  contact: CrmRef | null
  owner: UserRef | null
  expectedClose: string | null
  /** Order within the stage column */
  position: number
  notes: string
  nextActivity: null | {
    subject: string
    kind: CrmActivityKind
    dueAt: string | null
  }
  closedAt: string | null
  createdAt: string
  updatedAt: string
}

export type CrmDealInput = {
  title?: string
  value?: number
  currency?: string
  stageId?: string
  status?: CrmDealStatus
  lostReason?: string
  /** An organization id, or empty for none */
  organizationId?: string
  /** A contact id, or empty for none */
  contactId?: string
  /** A user id, or empty for none */
  ownerId?: string
  /** A date, or empty for none */
  expectedClose?: string
  position?: number
  notes?: string
}

export type CrmDealStatus = 'open' | 'won' | 'lost'

export type CrmErasure = {
  id: string
  caseReference: string
  requestItem: {
    id: string
    key: string
  } | null
  erasedBy: UserRef | null
  erasedAt: string
  activitiesDeleted: number
  linksRemoved: number
  textsScrubbed: number
  assistantRunsScrubbed: number
  auditEntriesRedacted: number
}

export type CrmErasureCounts = {
  /** Activities only about the contact, deleted with them */
  activitiesDeleted: number
  /** Deals and shared activities unlinked from the contact */
  linksRemoved: number
  /** CRM records whose text had the name, email or phone replaced */
  textsScrubbed: number
  /** Assistant runs whose prompt or tool calls had the name, email or phone replaced */
  assistantRunsScrubbed: number
  /** Audit entries redacted */
  auditEntriesRedacted: number
}

export type CrmErasureInput = {
  /** Identifies the data subject request, such as a ticket number. Do not name the person. */
  caseReference: string
  /** Key of the item that tracks the request, such as PIMS-12 */
  requestItem?: string
}

export type CrmOrganization = {
  id: string
  name: string
  website: string
  phone: string
  address: string
  notes: string
  owner: UserRef | null
  contacts: number
  openDeals: number
  createdAt: string
  updatedAt: string
}

export type CrmOrganizationInput = {
  name?: string
  website?: string
  phone?: string
  address?: string
  notes?: string
  /** A user id, or empty for none */
  ownerId?: string
}

export type CrmRef = {
  id: string
  name: string
}

export type CrmStage = {
  id: string
  name: string
  position: number
  /** Percent chance that a deal in this stage is won */
  probability: number
  openDeals: number
  openValue: number
}

export type CrmStageInput = {
  name?: string
  position?: number
  probability?: number
}

export type DeniedGroup = {
  groupId: string
  name: string
  createdAt: string
}

/** Rich text document (TipTap/ProseMirror JSON) with type "doc". At most 1 MiB. */
export type Document = {
  type: 'doc'
  content?: (Record<string, unknown>)[]
}

export type Effectiveness = '' | 'effective' | 'partially_effective' | 'ineffective'

export type ExternalLink = {
  id: string
  kind: 'gitlab_branch' | 'gitlab_mr' | 'gitlab_commit' | 'gitlab_pipeline'
  externalId: string
  url: string
  title: string
  state: string
  updatedAt: string
}

export type FAQInput = {
  title: string
  question: string
  answer: string
}

export type FieldDef = {
  id: string
  key: string
  name: string
  type: 'text' | 'number' | 'select' | 'multi_select' | 'user' | 'date' | 'url' | 'rating' | 'yes_no'
  options: string[]
  required: boolean
  /** Screening fields are shown as a checklist */
  group: '' | 'screening'
  /** yes_no fields: answering yes creates a linked item of this type */
  createsType: string
  /** Groups that may see and change the value; empty means everyone */
  restrictedGroups: string[]
  /** Title template for that item; {{title}} and {{key}} expand */
  createsTitle: string
  /** Asked for in the report form of a reportable type */
  onReport: boolean
}

export type FrameworkImport = {
  format: 'yaml' | 'csv'
  /** YAML with key, name, version, description, requirements[{ref, title, section, description}]; or CSV with columns ref, title, section, description */
  content: string
  /** CSV only */
  key: string
  /** CSV only */
  name: string
  version: string
  description: string
}

export type GitLabIntegration = {
  id: string
  spaceId: string
  name: string
  url: string
  enabled: boolean
  createdAt: string
  /** URL to configure in GitLab */
  webhookUrl: string
  /** Secret token for GitLab; only returned on create */
  secret?: string
}

export type GraphSync = {
  enabled: boolean
  providers: string[]
  status: GraphSyncStatus | null
}

export type GraphSyncStatus = {
  ranAt: string
  ok: boolean
  error?: string
  groups: number
  added: number
  removed: number
  duration: string
}

export type Group = {
  id: string
  name: string
  description: string
  createdAt: string
}

export type GroupMapping = {
  provider: string
  externalGroup: string
  groupId: string
}

export type IdentityProvider = {
  id: string
  type: 'entra' | 'keycloak' | 'generic'
  /** Shown on the login page */
  name: string
  issuer: string
  /** Entra directory id */
  tenantId: string
  clientId: string
  /** Claim with the user's groups, such as groups or realm_access.roles */
  groupsClaim: string
  scopes: string[]
  /** Read group members from Microsoft Graph (Entra) */
  graphSync: boolean
  /** Treat emails in tokens without an email_verified claim as verified. Only verified emails link a first sign-in to an existing user */
  trustEmail: boolean
  /** Set with environment variables; read-only here */
  fromEnv: boolean
  /** Redirect URI to register at the provider */
  callbackUrl: string
}

export type IdentityProviderInput = {
  type: 'entra' | 'keycloak' | 'generic'
  name?: string
  /** Optional for Entra when tenantId is set */
  issuer?: string
  tenantId?: string
  clientId: string
  /** Leave out to keep the saved secret */
  clientSecret?: string | null
  groupsClaim?: string
  /** Defaults to openid, profile and email */
  scopes?: string[]
  graphSync?: boolean
  /** Leave out for the default: true for Entra, false otherwise */
  trustEmail?: boolean | null
}

export type Import = {
  id: string
  source: 'jira' | 'confluence'
  site: string
  externalKey: string
  spaceId: string
  spaceKey: string
  status: 'running' | 'done' | 'failed'
  created: number
  skipped: number
  warnings: string[]
  error: string
  createdBy: string | null
  startedAt: string
  finishedAt: string | null
}

export type ImportInput = {
  source: 'jira' | 'confluence'
  /** cloud (default) or datacenter, which also covers Server */
  edition?: 'cloud' | 'datacenter'
  /** Such as https://acme.atlassian.net, or https://jira.example.com/jira for Data Center */
  site: string
  /** Cloud: the account email. Data Center: a username, or empty to send the token as a personal access token */
  email?: string
  /** Cloud: an API token. Data Center: a personal access token, or the password when a username is given */
  token: string
  /** Jira project key or Confluence space key */
  key: string
  spaceId: string
}

export type InboundWebhook = {
  id: string
  spaceId: string
  name: string
  mapping: WebhookMapping
  enabled: boolean
  createdAt: string
  webhookUrl: string
  /** Only returned on create */
  secret?: string
}

export type InboundWebhookInput = {
  name: string
  enabled?: boolean
  mapping: WebhookMapping
}

export type IpBlock = {
  ip: string
  reason: string
  /** Set by a security alert */
  automatic: boolean
  createdAt: string
  blockedUntil: string
}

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
  statusCategory: 'todo' | 'in_progress' | 'done'
  parentId: string | null
  parentKey: string | null
  parentTitle: string | null
  title: string
  description?: Document
  assignee: UserRef | null
  reporter: UserRef | null
  priority: Priority
  labels: string[]
  startDate: string | null
  dueDate: string | null
  estimate: number | null
  fields: Record<string, unknown>
  /** Calculated from the type's scoring model */
  score: number | null
  /** Key of the item this idea was promoted to */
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
  statusCategory: 'todo' | 'in_progress' | 'done'
  typeColor: string
}

export type ItemRestrictions = {
  view: RestrictionPrincipal[]
  /** The item type's restriction, which also applies */
  type: {
    view: RestrictionPrincipal[]
  }
}

export type ItemStatRow = {
  /** Group value; empty for items without one */
  key: string
  label: string
  /** Item type colour when grouped by type */
  color?: string
  splitKey?: string
  splitLabel?: string
  splitColor?: string
  /** Items in the group */
  count: number
  /** The count, or the summed estimate */
  value: number
}

export type ItemStats = {
  /** All matching items; value is the count or the summed estimate */
  total: {
    count: number
    value: number
  }
  /** One row per group (per pair of groups with split), in the dimension's natural order */
  rows: ItemStatRow[]
  /** More than 500 groups; the rest are left out */
  truncated: boolean
}

export type ItemType = {
  id: string
  key: string
  name: string
  description: string
  color: 'slate' | 'red' | 'orange' | 'amber' | 'green' | 'teal' | 'sky' | 'blue' | 'violet' | 'pink'
  workflowId: string
  /** Parents must have a higher level */
  level: number
  position: number
  fields: FieldDef[]
  scoring: Scoring | null
  /** Items get risk scoring and appear in the risk register */
  risk: boolean
  /** Items show as a point at their due date on the timeline */
  milestone: boolean
  /** New items without a due date get one this many days out (0 = none) */
  dueInDays: number
  /** Every member may report items of this type from the report form */
  reporting: boolean
  /** Members of this group are told about new items and watch them; without one, space admins are told about reports */
  notifyGroupId: string | null
}

export type ItemView = {
  item: Item
  type: ItemType
  statuses: Status[]
  /** Statuses the item can move to now */
  transitions: {
    id: string
    name: string
    category: 'todo' | 'in_progress' | 'done'
    label: string
  }[]
  children: Item[]
  links: ItemLink[]
  canEdit: boolean
  myRole: 'viewer' | 'editor' | 'admin'
  fieldUsers: Record<string, UserRef>
  externalLinks: ExternalLink[]
  watching: boolean
  watchers: number
  /** Only for risk item types */
  risk?: RiskView
  controls: ControlRef[]
  /** The item or its type has view restrictions */
  restricted: boolean
  /** A support ticket; the item shows its email conversation */
  support?: boolean
}

/** An empty folder removes the backend */
export type LocalStorageSettings = {
  /** Absolute path, such as /data/prowiki */
  dir: string
}

export type MCPClient = {
  name: string
  /** Client ID metadata document URLs (https) */
  clientIds: string[]
  /** Redirect URIs the app may receive codes at */
  redirectUris: string[]
}

/** Lets apps such as Microsoft 365 Copilot use Microsoft Entra access tokens on /mcp */
export type MCPEntra = {
  enabled: boolean
  /** Entra identity provider whose tenant and users count */
  providerId: string
  /** Application (client) id of the ProWiki API app in Entra */
  apiClientId: string
  /** Allowed client application ids; empty allows any app the API app has granted its scopes to */
  clientApps: string[]
}

export type Mailbox = {
  id: string
  spaceId: string
  kind: 'imap' | 'graph'
  name: string
  address: string
  config: MailboxConfig
  itemType: string
  signature: string
  enabled: boolean
  lastPolledAt: string | null
  lastError: string
  createdAt: string
  /** Tickets with mail through this mailbox */
  tickets: number
}

export type MailboxConfig = {
  imapHost: string
  /** 0 for the default: 993 with tls, 143 with starttls */
  imapPort: number
  /** none only when private addresses are allowed (test servers) */
  imapTls: '' | 'tls' | 'starttls' | 'none'
  /** IMAP and SMTP user; empty means the address */
  username: string
  /** Folder to read; empty means INBOX */
  folder: string
  smtpHost: string
  /** 0 for the default: 587 with starttls, 465 with tls */
  smtpPort: number
  smtpTls: '' | 'tls' | 'starttls' | 'none'
  /** Empty means the IMAP user */
  smtpUsername: string
  /** Entra directory (tenant) id */
  tenantId: string
  /** Entra application (client) id with Mail.ReadWrite and Mail.Send application permissions */
  clientId: string
}

export type MailboxInput = {
  /** Ignored on update */
  kind: 'imap' | 'graph'
  /** Sender name on replies; empty means the address */
  name: string
  address: string
  config: MailboxConfig
  /** IMAP password (and SMTP unless smtpPassword is set); empty on update keeps it */
  password?: string
  smtpPassword?: string
  /** Entra client secret; empty on update keeps it */
  clientSecret?: string
  /** Item type of new tickets; default ticket */
  itemType?: string
  /** Added below every reply */
  signature?: string
  enabled?: boolean
}

export type Member = {
  principalType: PrincipalType
  principalId: string
  name: string
  email?: string
  role: SpaceRole
}

export type Meta = {
  name: string
  version: string
  /** Git commit the server was built from */
  commit: string
  /** When the server binary was built */
  builtAt: string
  /** When the running server process started */
  startedAt: string
}

export type NewItem = {
  /** Item type key */
  type: string
  title: string
  description?: Document
  /** Start status (id or name); defaults to the workflow's first */
  status?: string
  assigneeId?: string | null
  priority?: Priority
  labels?: string[]
  startDate?: string | null
  dueDate?: string | null
  estimate?: number | null
  /** Parent item key */
  parent?: string | null
  fields?: Record<string, unknown>
}

export type NewReport = {
  spaceKey: string
  /** Item type key */
  type: string
  title: string
  /** Plain text */
  description?: string
  /** Values of the form's fields by key */
  fields?: Record<string, unknown>
}

export type NewSpace = {
  key: string
  name: string
  description?: string
  type?: SpaceType
  /** Management system template key (management-system spaces only), see /space-templates */
  template?: string
}

export type NotificationSettings = {
  /** Inbox only, one email each, or a daily digest */
  email: 'off' | 'instant' | 'daily'
  /** False when the server has no SMTP settings */
  emailEnabled: boolean
}

export type OAuthGrant = {
  id: string
  /** Client id */
  clientId: string
  clientName: string
  clientKind: 'dynamic' | 'metadata'
  /** mcp:read, optionally with mcp:write */
  scope: string
  createdAt: string
  lastUsedAt: string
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
  /** Envelope: id, event, occurredAt, space, actor and data */
  payload?: Record<string, unknown>
}

export type OutboundWebhook = {
  id: string
  spaceId: string
  name: string
  url: string
  events: string[]
  /** Signing secret for X-ProWiki-Signature */
  secret: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export type OutboundWebhookInput = {
  name: string
  /** http or https URL */
  url: string
  events: ('item.created' | 'item.updated' | 'item.transitioned' | 'item.commented' | 'item.deleted' | 'page.created' | 'page.updated')[]
  enabled?: boolean
}

export type Page = {
  id: string
  spaceId: string
  parentId: string | null
  position: number
  title: string
  body: Document
  version: number
  labels: string[]
  createdBy?: string
  updatedBy?: string
  createdAt: string
  updatedAt: string
}

export type PageApproval = {
  /** Changes go through approval */
  required: boolean
  approvers: RestrictionPrincipal[]
  draft: PageDraft | null
  canApprove: boolean
  canManage: boolean
}

export type PageComment = {
  id: string
  parentId: string | null
  author: UserRef | null
  body: Document
  /** Page text the thread is anchored to; empty for replies and general comments */
  quote: string
  resolvedAt: string | null
  resolvedBy: UserRef | null
  createdAt: string
  updatedAt: string
}

export type PageDraft = {
  title: string
  body?: Document
  authorId: string | null
  authorName: string
  baseVersion: number
  state: 'pending' | 'rejected'
  decidedByName: string
  decisionComment: string
  submittedAt: string
  decidedAt: string | null
}

export type PageNode = {
  id: string
  parentId: string | null
  position: number
  title: string
  canEdit: boolean
  restricted: boolean
}

export type PageProperties = {
  owner: UserRef | null
  status: PageStatus
  classification: Classification
  reviewDate: string | null
  reviewIntervalMonths: number | null
  /** The review date is today or earlier */
  reviewDue: boolean
  lastReviewedAt: string | null
  lastReviewedBy: UserRef | null
  custom: Record<string, string>
}

export type PageStatus = '' | 'draft' | 'in_review' | 'approved' | 'retired'

export type PageTemplate = {
  /** Built-in templates have ids starting with builtin- */
  id: string
  spaceId: string | null
  scope: 'builtin' | 'global' | 'space'
  name: string
  description: string
  title: string
  body: Document
  properties: TemplateProperties
  updatedAt: string | null
}

export type PageTemplateInput = {
  name: string
  description?: string
  /** Title for new pages; {{date}}, {{user}} and {{space}} are filled in */
  title?: string
  body?: Document
  properties?: {
    status?: string
    classification?: string
    reviewIntervalMonths?: number | null
    custom?: Record<string, string>
  }
}

export type PageVersion = {
  version: number
  title: string
  body?: Document
  text?: string
  authorId?: string
  authorName: string
  createdAt: string
  approvedByName?: string
  approvedAt?: string
}

export type PageView = Page & {
  spaceKey: string
  watching: boolean
  watchers: number
  properties: PageProperties
  ancestors: {
    id: string
    title: string
  }[]
  canEdit: boolean
  restricted: boolean
  approval: PageApproval
}

export type PasswordLink = {
  /** One-time link to the set-password page */
  link: string
  purpose: 'invite' | 'reset'
  emailSent: boolean
}

export type Poll = {
  id: string
  /** Empty for participants who cannot see the space */
  spaceKey: string
  title: string
  description: string
  /** Eight digits that participants join with */
  code: string
  state: 'draft' | 'open' | 'closed'
  /** live: everyone answers the current question; self: all questions at their own pace */
  pace: 'live' | 'self'
  /** space: those who can see the space; signed_in: any signed-in user with the code */
  access: 'space' | 'signed_in'
  anonymous: boolean
  createdBy: UserRef | null
  createdAt: string
  openedAt: string | null
  closedAt: string | null
  questionCount: number
  /** How many have answered at least one question */
  participants: number
}

/** choice: options; rating: ratings; risk: likelihood and impact; text: text */
export type PollAnswerInput = {
  /** Ids of the picked options */
  options?: string[]
  /** Rating per option id */
  ratings?: Record<string, number>
  likelihood?: number
  impact?: number
  text?: string
}

export type PollInput = {
  /** Required when creating */
  title?: string
  description?: string
  pace?: 'live' | 'self'
  access?: 'space' | 'signed_in'
  anonymous?: boolean
}

export type PollOption = {
  /** Leave empty for a new option */
  id: string
  text: string
}

export type PollOptionResult = {
  id: string
  votes: number
  /** Average rating */
  average: number | null
  /** Answers per rating */
  counts: number[]
}

export type PollQuestion = {
  id: string
  type: PollQuestionType
  prompt: string
  description: string
  options: PollOption[]
  /** choice: how many options one participant may pick */
  maxChoices: number
  /** rating: options are rated from 1 to this */
  scaleMax: number
  /** risk: scores the residual instead of the inherent risk */
  residual: boolean
  /** Set for risk questions */
  risk: PollRisk | null
  /** The question a live poll is on */
  current: boolean
  /** Results are shown to participants and voting has stopped */
  revealed: boolean
  /** Participants may answer now */
  voting: boolean
  votes: number
  myAnswer: PollAnswerInput | null
  /** Null when not shown to the caller */
  results: PollResults | null
}

export type PollQuestionInput = {
  type: PollQuestionType
  /** The title of the risk when empty on a risk question */
  prompt: string
  description?: string
  options?: PollOption[]
  maxChoices?: number
  scaleMax?: number
  /** Item key of the risk to score */
  risk?: string
  residual?: boolean
}

export type PollQuestionType = 'choice' | 'rating' | 'risk' | 'text'

export type PollResults = {
  options: PollOptionResult[]
  risk: PollRiskResult | null
  texts: string[]
  /** Who answered what; only for editors, and empty in anonymous polls */
  voters: PollVoter[]
}

export type PollRisk = {
  /** The risk's item key; empty when the caller cannot see the risk */
  key: string
  /** Score last saved to the risk from this question */
  appliedLikelihood: number | null
  appliedImpact: number | null
  appliedAt: string | null
}

export type PollRiskResult = {
  /** Answers per [likelihood - 1][impact - 1] */
  cells: number[][]
  averageLikelihood: number
  averageImpact: number
  /** Median */
  likelihood: number
  /** Median */
  impact: number
}

export type PollView = Poll & {
  canEdit: boolean
  questions: PollQuestion[]
}

export type PollVoter = {
  user: UserRef
  answer: PollAnswerInput
}

export type PrincipalType = 'user' | 'group'

export type Priority = 'lowest' | 'low' | 'medium' | 'high' | 'highest'

export type RecurrenceInput = {
  /** May use {{date}}, {{year}}, {{month}} and {{quarter}} */
  title: string
  description?: string
  /** Item type key */
  type: string
  /** Ring on the annual wheel */
  category?: string
  /** RFC 5545 RRULE subset: FREQ, INTERVAL, BYMONTH, BYMONTHDAY, BYDAY, COUNT, UNTIL */
  rrule: string
  startDate: string
  /** Create the item this many days before it is due */
  leadDays?: number
  ownerId?: string | null
  priority?: string
  active?: boolean
}

export type ReplyInput = {
  to: string[]
  cc?: string[]
  /** Plain text; the mailbox signature is added */
  body: string
  /** Empty means the mailbox the ticket's mail came to */
  mailboxId?: string
  /** Move the ticket after replying, such as to Waiting on customer */
  status?: string
}

export type Report = {
  key: string
  title: string
  spaceName: string
  typeName: string
  typeColor: string
  statusName: string
  statusCategory: 'todo' | 'in_progress' | 'done'
  createdAt: string
  updatedAt: string
}

export type ReportForm = {
  spaceKey: string
  spaceName: string
  typeKey: string
  typeName: string
  description: string
  color: string
  fields: FieldDef[]
}

export type RequirementRef = {
  id: string
  frameworkKey: string
  frameworkName: string
  ref: string
  title: string
}

export type RestrictionPrincipal = {
  type: PrincipalType
  id: string
  name?: string
}

export type Restrictions = {
  view: RestrictionPrincipal[]
  edit: RestrictionPrincipal[]
}

export type Risk = {
  itemId: string
  category: string
  owner: UserRef | null
  threat: string
  vulnerability: string
  assets: string
  likelihood: number | null
  impact: number | null
  inherentScore: number | null
  inherentLevel: RiskLevel | null
  treatment: Treatment
  treatmentPlan: string
  residualLikelihood: number | null
  residualImpact: number | null
  residualScore: number | null
  residualLevel: RiskLevel | null
  aboveAppetite: boolean
  reviewDate: string | null
  reviewDue: boolean
  acceptance: {
    status: '' | 'pending' | 'approved' | 'rejected'
    requestedBy: UserRef | null
    decidedBy: UserRef | null
    decidedAt: string | null
    note: string
  }
  updatedAt: string | null
}

export type RiskInput = {
  category?: string
  ownerId?: string | null
  threat?: string
  vulnerability?: string
  assets?: string
  likelihood?: number | null
  impact?: number | null
  treatment?: Treatment
  treatmentPlan?: string
  residualLikelihood?: number | null
  residualImpact?: number | null
  reviewDate?: string | null
}

export type RiskLevel = {
  name: string
  color: string
  min: number
}

export type RiskMatrix = {
  /** Labels from lowest to highest */
  likelihood: string[]
  impact: string[]
  levels: {
    name: string
    color: string
    /** Lowest score in this level */
    min: number
  }[]
  /** Highest score accepted without a global admin */
  appetite: number
  approver: 'space_admin' | 'admin'
}

export type RiskView = Risk & {
  /** The user can approve or reject an acceptance */
  canDecide: boolean
  /** Acceptance above appetite needs a space admin */
  needsAdmin: boolean
}

/** An empty bucket removes the backend */
export type S3Settings = {
  bucket: string
  /** Defaults to https://s3.<region>.amazonaws.com */
  endpoint: string
  region: string
  accessKeyId: string
  /** Leave out to keep the saved key */
  secretAccessKey: string | null
  /** Needed by MinIO and most self-hosted stores */
  pathStyle: boolean
  prefix: string
}

export type SCIMToken = {
  id: string
  name: string
  prefix: string
  createdAt: string
  lastUsedAt?: string
  revokedAt?: string
}

export type SavedView = SavedViewInput & {
  id: string
  ownerId: string
  ownerName: string
  updatedAt: string
}

export type SavedViewInput = {
  kind?: 'list' | 'board'
  name?: string
  /** Item query for list views */
  query?: string
  /** Board settings such as type filter and swimlanes */
  config?: Record<string, unknown>
  shared?: boolean
}

export type ScheduledTask = {
  name: string
  /** Interval as a Go duration */
  every: string
  /** Runs on every server instead of once across servers */
  local: boolean
  startedAt: string
  finishedAt: string
  running: boolean
  /** Error of the latest run; empty when it succeeded */
  lastError: string
  runs: number
  failures: number
}

export type Scoring = {
  model: 'rice' | 'ice' | 'value_effort' | 'weighted'
  /**
   * Model inputs mapped to number or rating field keys. rice: reach, impact, confidence (%), effort;
   * ice: impact, confidence, ease; value_effort: value, effort.
   */
  inputs?: Record<string, string>
  /** Weighted model, score = sum(weight * value) */
  criteria?: {
    field: string
    weight: number
  }[]
  /** Field key on the portfolio matrix's horizontal axis */
  matrixX?: string
  /** Field key on the vertical axis */
  matrixY?: string
}

export type SecurityCategory = 'attack' | 'auth' | 'upload' | 'access' | 'admin'

export type SecurityEvent = {
  id: number
  occurredAt: string
  category: SecurityCategory
  /** e.g. input.xss, upload.executable, auth.login_failed, user.role_change */
  event: string
  severity: SecuritySeverity
  message: string
  actor: UserRef | null
  actorType: string
  ip: string
  userAgent: string
  method: string
  path: string
  requestId: string
  details: Record<string, unknown>
}

export type SecurityOverview = {
  range: '24h' | '7d' | '30d'
  bucketMinutes: number
  buckets: {
    start: string
    /** Events by category */
    counts: Record<string, number>
  }[]
  /** Addresses with most suspicious events in the range */
  topAddresses: {
    ip: string
    count: number
    lastSeen: string
    events: string[]
    blocked: boolean
  }[]
  blocks: IpBlock[]
  /** Alert settings; change them with PUT /admin/system-settings */
  alerts: {
    /** Suspicious events from one address that raise an alert; 0 is off */
    threshold: number
    windowMinutes: number
    autoBlock: boolean
    blockMinutes: number
    /** Settings fixed by an environment variable */
    locked: Record<string, string>
  }
}

export type SecuritySeverity = 'info' | 'low' | 'medium' | 'high'

/** A SharePoint or OneDrive library reached with an Entra app registration (Sites.Selected or Sites.ReadWrite.All). Empty siteUrl and driveId remove the backend */
export type SharePointSettings = {
  /** Such as https://contoso.sharepoint.com/sites/ProWiki */
  siteUrl: string
  /** Document library name; empty is the default library */
  library: string
  /** Drive id instead of site and library */
  driveId: string
  /** Folder in the library for ProWiki's files */
  folder: string
  /** Use the app credentials of this Entra identity provider */
  providerId: string
  tenantId: string
  clientId: string
  /** Leave out to keep the saved secret */
  clientSecret: string | null
}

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
  /** False hides the space from the assistant and MCP clients */
  aiEnabled: boolean
  /** At most viewer while the space is archived */
  myRole?: SpaceRole
  /** The caller may archive or restore the space */
  canArchive?: boolean
  /** The caller may delete the space (superadmins) */
  canDelete?: boolean
}

export type SpaceContents = {
  pages: number
  items: number
  attachments: number
  attachmentBytes: number
}

export type SpaceRole = 'viewer' | 'editor' | 'admin'

export type SpaceType = 'product' | 'management-system' | 'team' | 'general' | 'support' | 'contracts' | 'vendors' | 'crm' | 'ideas' | 'test' | 'polls'

export type SpaceTypeInfo = {
  key: SpaceType
  name: string
  description: string
  /** The type can start from a management system template (/space-templates) */
  templates: boolean
  /** Extra sections in the space's navigation */
  sections: ('controls' | 'soa' | 'faq' | 'contracts' | 'vendor-risks' | 'crm' | 'ideas' | 'tests' | 'polls')[]
  /** A superadmin turned off new spaces of this type (system setting disabledSpaceTypes); existing spaces keep working */
  disabled: boolean
  /** The current user may create a space of this type (superadmins may create disabled types) */
  creatable: boolean
}

export type Status = {
  /** Omit for a new status */
  id: string
  name: string
  category: 'todo' | 'in_progress' | 'done'
  position: number
  wipLimit: number | null
}

/** Where attachment content lives: Postgres, a folder on the server, an S3-compatible bucket or a SharePoint/OneDrive library */
export type StorageBackend = 'db' | 'local' | 's3' | 'sharepoint'

export type StorageMigration = {
  id: string
  from: StorageBackend
  to: StorageBackend
  state: 'running' | 'done' | 'failed'
  moved: number
  failed: number
  lastError?: string
  startedBy?: string
  startedAt: string
  updatedAt: string
  finishedAt?: string
}

export type SupportMessage = {
  id: string
  direction: 'in' | 'out'
  from: string
  fromName: string
  to: string[]
  cc: string[]
  subject: string
  /** The new text of the email */
  body: string
  /** The earlier conversation the email quotes */
  quoted: string
  /** An automatic message */
  auto: boolean
  author: {
    id: string
    displayName: string
  } | null
  status: 'received' | 'queued' | 'sent' | 'failed'
  error: string
  /** Address of the mailbox */
  mailbox: string
  createdAt: string
  sentAt: string | null
}

export type SupportSuggestions = {
  articles: {
    pageId: string
    title: string
    snippet: string
    /** The article as Markdown */
    text: string
  }[]
  tickets: {
    key: string
    title: string
    statusName: string
    /** The last reply sent on that ticket */
    answer: string
  }[]
}

export type SystemSettings = {
  /** Name shown in the app; empty means the default */
  appName: string
  /** Where the custom logo is served; empty when the default logo shows */
  logoUrl: string
  /** Accent colour as #rrggbb; empty means the default petrol */
  accentColor: string
  /** Global role of new users */
  defaultRole: 'member' | 'guest'
  membersCanCreateSpaces: boolean
  /** Space types only superadmins may create */
  disabledSpaceTypes: SpaceType[]
  sessionTtlMinutes: number
  attachmentMaxMb: number
  /** Hour of day (server time zone) for daily digests */
  digestHour: number
  /** Email and password sign-in */
  localAccounts: boolean
  /** Where new attachments go and how many files each backend holds */
  storage: {
    target: StorageBackend
    /** Attachments per backend */
    files: {
      db: number
      local: number
      s3: number
      sharepoint: number
    }
    /** The latest move of files between backends */
    migration: StorageMigration | null
  }
  localStorage: {
    /** Folder on the server; empty when not set up */
    dir: string
  }
  /** Encrypted backups of the database and attachments */
  backup: {
    target: BackupTarget
    schedule: BackupSchedule
    /** Hour of day (UTC) a scheduled backup starts */
    hour: number
    /** How many successful backups are kept */
    keep: number
    /** Whether a passphrase is saved; it is never returned */
    passphraseSet: boolean
    /** Why backups cannot run; empty when they can */
    problem: string
  }
  sharepoint: {
    siteUrl: string
    library: string
    driveId: string
    folder: string
    /** Entra identity provider whose app credentials are used */
    providerId: string
    tenantId: string
    clientId: string
    secretSet: boolean
  }
  /** S3-compatible bucket; an empty bucket means not set up */
  s3: {
    bucket: string
    endpoint: string
    region: string
    accessKeyId: string
    pathStyle: boolean
    prefix: string
    secretSet: boolean
    /** Attachments kept in S3 */
    storedFiles: number
  }
  providers: IdentityProvider[]
  smtp: {
    /** Empty when email is off */
    host: string
    port: number
    username: string
    from: string
    tls: 'starttls' | 'tls' | 'none'
    passwordSet: boolean
  }
  /** Which model provider API keys are set */
  apiKeys: {
    anthropicApiKey: boolean
    openaiApiKey: boolean
    azureOpenaiApiKey: boolean
  }
  /** Settings fixed by an environment variable, mapped to the variable's name */
  locked: Record<string, string>
  /** False when PROWIKI_SECRET_KEY is not set */
  secretsEnabled: boolean
}

/** Only the given settings change. */
export type SystemSettingsPatch = {
  /** Name shown in the app, at most 40 characters; reset returns to the default */
  appName: string
  /** Accent colour as #rrggbb; reset returns to the default */
  accentColor: string
  /** Logo as a base64 data URL (PNG, JPEG, GIF, WebP or SVG, at most 512 KB); empty removes it */
  logo: string
  defaultRole: 'member' | 'guest'
  membersCanCreateSpaces: boolean
  /** Space types only superadmins may create; empty allows all */
  disabledSpaceTypes: SpaceType[]
  /** 5 minutes to 90 days */
  sessionTtlMinutes: number
  /** 1 to 5120 */
  attachmentMaxMb: number
  /** 0 to 23 */
  digestHour: number
  /** Turning it off needs an identity provider */
  localAccounts: boolean
  /** Suspicious events from one address that alert superadmins, 0 (off) to 10000 */
  securityAlertThreshold: number
  /** 1 to 1440 */
  securityAlertWindowMinutes: number
  /** Block an address automatically when it raises an alert */
  securityAutoBlock: boolean
  /** How long automatic blocks last */
  securityBlockMinutes: number
  attachmentStorage: StorageBackend
  s3: S3Settings
  localStorage: LocalStorageSettings
  sharepoint: SharePointSettings
  backup: BackupSettings
  /** An empty host turns email off */
  smtp: {
    host: string
    /** Defaults to 587 */
    port: number
    username: string
    /** Leave out to keep the saved password; empty removes it */
    password: string | null
    from: string
    tls: 'starttls' | 'tls' | 'none'
  }
  /** Empty removes the saved key */
  anthropicApiKey: string
  openaiApiKey: string
  azureOpenaiApiKey: string
  /** Settings to return to their environment value, such as smtp */
  reset: string[]
}

export type TemplateProperties = {
  status: PageStatus
  classification: Classification
  reviewIntervalMonths: number | null
  custom: Record<string, string>
}

export type TestCase = TestRef & ({
  priority: string
  labels: string[]
  /** Folder path such as Login/SSO */
  folder: string
  component: string
  /** Number of steps in the script */
  steps: number
  /** Items the test case tests */
  covers: TestRef[]
  lastRun: TestLastRun | null
})

export type TestCycle = TestRef & ({
  /** The test plan the cycle is under (key and title) */
  plan: TestRef | null
  environment: string
  version: string
  startDate: string | null
  dueDate: string | null
  assignee: UserRef | null
  total: number
  /** Runs per result */
  counts: Record<string, number>
})

export type TestLastRun = {
  status: TestStatus
  cycleKey: string
  executedAt: string | null
}

export type TestRef = {
  key: string
  title: string
  statusName: string
  statusCategory: 'todo' | 'in_progress' | 'done'
  typeKey: string
  typeName: string
  typeColor: string
}

export type TestRun = {
  id: string
  cycle: TestRef
  case: TestRef
  casePriority: string
  folder: string
  status: TestStatus
  assignee: UserRef | null
  executedBy: UserRef | null
  executedAt: string | null
  environment: string
  comment: string
  /** The steps as executed, or the current script until the first result */
  steps: (TestStep & {
    status: TestStatus
    /** Actual result */
    actual: string
  })[]
  defects: TestRef[]
  updatedAt: string
}

export type TestStatus = 'not_executed' | 'in_progress' | 'pass' | 'fail' | 'blocked'

export type TestStep = {
  action: string
  /** Test data */
  data: string
  /** Expected result */
  expected: string
}

export type TrackerConnection = {
  id: string
  spaceId: string
  provider: 'gitlab' | 'github' | 'azure-devops'
  name: string
  baseUrl: string
  project: string
  workItemType: string
  autoTypes: string[]
  enabled: boolean
  lastPolledAt: string | null
  lastError: string
  createdAt: string
  /** Number of synced items */
  linked: number
}

export type TrackerInput = {
  /** Ignored on update */
  provider: 'gitlab' | 'github' | 'azure-devops'
  name: string
  /** GitLab server, GitHub API (https://api.github.com) or Azure DevOps organization URL; empty for the default */
  baseUrl: string
  /** GitLab group/project, GitHub owner/repo or Azure DevOps project */
  project: string
  /** Azure DevOps work item type */
  workItemType?: string
  /** Access token; empty on update keeps the current one */
  token: string
  /** Item type keys whose new items are sent automatically */
  autoTypes: string[]
  enabled?: boolean
}

export type TrackerLink = {
  connectionId: string
  connectionName: string
  provider: 'gitlab' | 'github' | 'azure-devops'
  externalKey: string
  url: string
  state: 'open' | 'closed'
  syncedAt: string
}

export type Transition = {
  /** Status name; empty means from any status */
  from: string
  /** Status name */
  to: string
  name: string
  requiredRole: 'editor' | 'admin' | null
  requiredFields: string[]
}

export type Treatment = '' | 'mitigate' | 'accept' | 'transfer' | 'avoid'

export type User = {
  id: string
  email: string
  displayName: string
  globalRole: 'superadmin' | 'admin' | 'member' | 'guest'
  status: 'active' | 'disabled'
  createdAt: string
  lastLoginAt?: string
}

export type UserAccess = {
  user: User
  groups: AccessPrincipal[]
  globalAdmin: boolean
  spaces: {
    id: string
    key: string
    name: string
    type: SpaceType
    archived: boolean
    role: 'none' | 'viewer' | 'editor' | 'admin'
    grants: AccessGrant[]
    deniedBy: AccessPrincipal[]
    bypassesRestrictions: boolean
    pages: {
      pageId: string
      title: string
      canView: boolean
      canEdit: boolean
    }[]
    items: AccessUserItem[]
    types: AccessUserItem[]
    hiddenFields: string[]
  }[]
}

export type UserRef = {
  id: string
  displayName: string
  email: string
}

export type WebhookDelivery = {
  id: string
  event: string
  status: 'pending' | 'processed' | 'ignored' | 'failed'
  result: string
  receivedAt: string
  processedAt: string | null
  payload?: Record<string, unknown>
}

/** Dotted paths into the JSON payload, e.g. issue.labels.0.name. */
export type WebhookMapping = {
  /** Path of the event name */
  event?: string
  /** Path of a value containing an item key such as PROD-12 */
  itemKey?: string
  /** Custom field to match against the value at matchPath */
  matchField?: string
  matchPath?: string
  /** Rule variables; {{name}} in rule actions takes the value at the path */
  fields?: Record<string, string>
  /** Create an item when nothing matches */
  create?: {
    /** Item type key */
    type: string
    /** Title template, e.g. Incident: {{title}} */
    title: string
    /** Only for these events; empty means any */
    events?: string[]
    /** Custom field that stores the matchPath value */
    field?: string
  } | null
}

export type Workflow = {
  id: string
  spaceId: string
  name: string
  statuses: Status[]
  transitions: Transition[]
}
