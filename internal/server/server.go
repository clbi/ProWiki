// Package server wires HTTP routes and middleware.
package server

import (
	"context"
	_ "embed"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/ai"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/backup"
	"github.com/clbi/prowiki/internal/collab"
	"github.com/clbi/prowiki/internal/graphsync"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/importer"
	"github.com/clbi/prowiki/internal/schedule"
	"github.com/clbi/prowiki/internal/scim"
	"github.com/clbi/prowiki/internal/security"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/storage"
	"github.com/clbi/prowiki/internal/support"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/trackers"
)

//go:embed openapi.yaml
var openAPISpec []byte

// Pinger reports whether a dependency is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Auth authenticates requests and serves the sign-in endpoints.
type Auth interface {
	Routes(mux *http.ServeMux)
	Middleware(next http.Handler) http.Handler
}

// Build describes the running binary: the commit it was built from, when it
// was built and when this process started.
type Build struct {
	Commit    string    // full git SHA; empty when unknown
	BuiltAt   string    // RFC 3339; empty when unknown
	StartedAt time.Time // zero when unknown
}

// Deps are the dependencies the HTTP layer needs.
type Deps struct {
	Log      *slog.Logger
	DB       Pinger
	Pool     *pgxpool.Pool // nil disables database-backed API routes (tests)
	Auth     Auth          // nil disables authentication (tests)
	Frontend http.Handler
	// Blocklist refuses blocked client addresses; security alerts share it
	// to apply new blocks at once. Created when nil.
	Blocklist *security.Blocklist
	Version   string
	Build     Build
	// MembersCanCreateSpaces lets users with the member role create spaces.
	MembersCanCreateSpaces bool
	// BaseURL is the public URL, used to show webhook addresses.
	BaseURL string
	// EmailEnabled tells users whether notification email can be sent.
	EmailEnabled bool
	// AIProvider builds the assistant's model provider; nil uses the
	// provider in the AI settings.
	AIProvider ProviderFactory
	// AIKeys are the model providers' API keys from the environment.
	AIKeys ai.Keys
	// OAuthMetadataClient fetches OAuth client ID metadata documents; nil
	// uses one that refuses private addresses unless WebhookAllowPrivate.
	OAuthMetadataClient *http.Client
	// WebhookAllowPrivate lets outbound requests reach private addresses.
	WebhookAllowPrivate bool
	// DefaultRole is the global role of users created by SCIM provisioning.
	DefaultRole string
	// LocalAccounts enables password accounts managed on the users page.
	LocalAccounts bool
	// Mailer sends invite emails when EmailEnabled is set.
	Mailer auth.Mailer
	// Trackers syncs items to GitLab, GitHub and Azure DevOps issues; nil
	// builds one without a secret key.
	Trackers *trackers.Service
	// GraphSync syncs group members from Microsoft Graph; nil when off.
	GraphSync *graphsync.Syncer
	// Support reads and sends support mail; nil builds one without a
	// secret key. New sets its Files to the attachment storage in effect.
	Support *support.Service
	// System holds the system settings superadmins change in the app. When
	// nil, MembersCanCreateSpaces, EmailEnabled, the attachment size,
	// AIKeys and DefaultRole are fixed (tests).
	System *sysconfig.Store
	// Storage stores attachments with the backend chosen in System; nil
	// builds one.
	Storage *storage.Files
	// Backups makes encrypted backups; nil builds one that runs backups
	// started in the app until they finish.
	Backups *backup.Service
	// Scheduler runs periodic background work; its tasks are listed for
	// superadmins. Nil lists none (tests).
	Scheduler *schedule.Scheduler
}

type api struct {
	log                *slog.Logger
	pool               *pgxpool.Pool
	sys                *sysconfig.Store
	baseURL            string
	emailEnabledStatic bool // used when sys is static
	storage            *storage.Files
	backupSvc          *backup.Service
	scheduler          *schedule.Scheduler
	version            string
	newProvider        ProviderFactory
	metadataClient     *http.Client
	mailer             auth.Mailer
	graphSync          *graphsync.Syncer
	importer           *importer.Service
	trackers           *trackers.Service
	support            *support.Service
	collab             *collab.Hub
	mux                http.Handler // for tools, which call the API in-process
	blocks             *security.Blocklist
}

// emailEnabled reports whether notification and invite email can be sent.
func (a *api) emailEnabled() bool {
	return a.emailEnabledStatic || a.sys.Current().EmailEnabled()
}

// aiKeys are the model providers' API keys in effect.
func (a *api) aiKeys() ai.Keys {
	v := a.sys.Current()
	return ai.Keys{Anthropic: v.AnthropicAPIKey, OpenAI: v.OpenAIAPIKey, AzureOpenAI: v.AzureOpenAIAPIKey}
}

// New returns the root HTTP handler.
func New(d Deps) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := d.DB.Ping(ctx); err != nil {
			d.Log.WarnContext(ctx, "readiness check failed", "error", err)
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /api/v1/meta", func(w http.ResponseWriter, r *http.Request) {
		m := map[string]string{"name": "ProWiki", "version": d.Version}
		if d.Build.Commit != "" {
			m["commit"] = d.Build.Commit
		}
		if d.Build.BuiltAt != "" {
			m["builtAt"] = d.Build.BuiltAt
		}
		if !d.Build.StartedAt.IsZero() {
			m["startedAt"] = d.Build.StartedAt.Format(time.RFC3339)
		}
		httpx.WriteJSON(w, http.StatusOK, m)
	})
	mux.HandleFunc("GET /api/v1/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(openAPISpec)
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})
	var oauth, scimHandler http.Handler
	blocks := d.Blocklist
	if blocks == nil && d.Pool != nil {
		blocks = &security.Blocklist{DB: d.Pool}
	}
	if d.Pool != nil {
		sys := d.System
		if sys == nil {
			sys = sysconfig.Static(sysconfig.Values{DefaultRole: d.DefaultRole, MembersCanCreateSpaces: d.MembersCanCreateSpaces,
				LocalAccounts: d.LocalAccounts, AnthropicAPIKey: d.AIKeys.Anthropic, OpenAIAPIKey: d.AIKeys.OpenAI,
				AzureOpenAIAPIKey: d.AIKeys.AzureOpenAI})
		}
		if d.Storage == nil {
			d.Storage = &storage.Files{Sys: sys, Log: d.Log}
		}
		// Rules other packages own hold for every settings change.
		sys.Check(spacetypes.CheckPatch)
		sys.Check(d.Storage.CheckPatch)
		a := &api{log: d.Log, pool: d.Pool, sys: sys, baseURL: strings.TrimSuffix(d.BaseURL, "/"),
			emailEnabledStatic: d.EmailEnabled && d.System == nil, storage: d.Storage, backupSvc: d.Backups, scheduler: d.Scheduler, version: d.Version,
			newProvider: d.AIProvider, mux: mux, mailer: d.Mailer, blocks: blocks,
			graphSync: d.GraphSync, importer: &importer.Service{Pool: d.Pool, Log: d.Log, AllowPrivate: d.WebhookAllowPrivate}}
		if a.backupSvc == nil {
			a.backupSvc = &backup.Service{Pool: d.Pool, Files: a.storage, Sys: sys, Log: d.Log, Version: d.Version}
		}
		a.identityRoutes(mux)
		a.trackers = d.Trackers
		if a.trackers == nil {
			a.trackers = &trackers.Service{Pool: d.Pool, Log: d.Log, BaseURL: d.BaseURL, AllowPrivate: d.WebhookAllowPrivate}
		}
		a.trackerRoutes(mux)
		a.support = d.Support
		if a.support == nil {
			a.support = &support.Service{Pool: d.Pool, Log: d.Log, AllowPrivate: d.WebhookAllowPrivate}
		}
		if a.support.Files == nil {
			a.support.Files = a.storage
		}
		a.supportRoutes(mux)
		a.crmRoutes(mux)
		a.graphSyncRoutes(mux)
		a.importRoutes(mux)
		a.viewRoutes(mux)
		a.itemRestrictionRoutes(mux)
		a.userRoutes(mux)
		a.securityRoutes(mux)
		a.accessRoutes(mux)
		a.spaceRoutes(mux)
		a.pageRoutes(mux)
		a.collab = &collab.Hub{Log: d.Log}
		a.collabRoutes(mux)
		a.itemRoutes(mux)
		a.reportRoutes(mux)
		a.automationRoutes(mux)
		a.discoveryRoutes(mux)
		a.searchRoutes(mux)
		a.activityRoutes(mux)
		a.notificationRoutes(mux)
		a.webhookRoutes(mux)
		a.pageCommentRoutes(mux)
		a.attachmentRoutes(mux)
		a.pageTemplateRoutes(mux)
		a.riskRoutes(mux)
		a.contractRoutes(mux)
		a.testRoutes(mux)
		a.pollRoutes(mux)
		a.controlRoutes(mux)
		a.recurrenceRoutes(mux)
		a.timelineRoutes(mux)
		a.approvalRoutes(mux)
		a.exportRoutes(mux)
		a.aiRoutes(mux)
		a.systemRoutes(mux)
		a.assistantRoutes(mux)
		a.oauthRoutes(mux)
		mux.Handle("/mcp", a.mcpHandler(mux))
		a.metadataClient = d.OAuthMetadataClient
		if a.metadataClient == nil {
			a.metadataClient = defaultMetadataClient(d.WebhookAllowPrivate)
		}
		oauth = a.oauthPublic()
		a.scimRoutes(mux)
		scimHandler = &scim.Handler{Pool: d.Pool, Log: d.Log, BaseURL: a.baseURL, Role: func() string { return sys.Current().DefaultRole }}
	}

	mux.Handle("/", d.Frontend)

	var root, inner http.Handler = mux, mux
	var guard middleware = func(h http.Handler) http.Handler { return h }
	if d.Pool != nil {
		// Inside authentication, so suspicious requests are logged with who
		// sent them and superadmins pass address blocks.
		guard = func(h http.Handler) http.Handler { return blockAddresses(blocks)(inspectRequests(d.Pool, d.Log)(h)) }
		inner = guard(mux)
		root = inner
	}
	if d.Auth != nil {
		d.Auth.Routes(mux)
		root = d.Auth.Middleware(inner)
		if d.Pool != nil {
			root = blockBeforeAuth(blocks)(root)
		}
	}
	if oauth != nil {
		oauth, scimHandler = guard(oauth), guard(scimHandler)
		// OAuth endpoints for MCP clients take no session or bearer token.
		authed := root
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isOAuthPublicPath(r.URL.Path) {
				oauth.ServeHTTP(w, r)
				return
			}
			// SCIM clients authenticate with provisioning tokens instead.
			if r.URL.Path == scim.Prefix || strings.HasPrefix(r.URL.Path, scim.Prefix+"/") {
				scimHandler.ServeHTTP(w, r)
				return
			}
			authed.ServeHTTP(w, r)
		})
	}

	return chain(root,
		requestID,
		securityRequest,
		logRequests(d.Log),
		recoverPanics(d.Log),
		securityHeaders,
	)
}
