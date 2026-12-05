// Package scim is a SCIM 2.0 service provider (RFC 7643 and 7644) for user
// and group provisioning, for example from Microsoft Entra ID or Okta.
//
// Users map to ProWiki users: userName and the primary email are the email
// address, active is the status. Deleting a user disables it, so its history
// stays. Groups map to ProWiki groups; a group with the same name as an
// existing local group takes it over, so space roles given to it keep
// working. Group members set over SCIM are kept apart from local and
// sign-in memberships. Deleting a group removes those members and hands the
// group back to ProWiki instead of deleting it and its space roles.
package scim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
)

// Schema URNs.
const (
	SchemaUser         = "urn:ietf:params:scim:schemas:core:2.0:User"
	SchemaGroup        = "urn:ietf:params:scim:schemas:core:2.0:Group"
	SchemaEnterprise   = "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"
	schemaList         = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	schemaError        = "urn:ietf:params:scim:api:messages:2.0:Error"
	schemaPatch        = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
	schemaSPConfig     = "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"
	schemaResourceType = "urn:ietf:params:scim:schemas:core:2.0:ResourceType"
	schemaSchema       = "urn:ietf:params:scim:schemas:core:2.0:Schema"
	maxCount           = 200
	// Prefix is where the service is mounted.
	Prefix = "/scim/v2"
)

// Handler serves SCIM under Prefix.
type Handler struct {
	Pool *pgxpool.Pool
	Log  *slog.Logger
	// BaseURL is ProWiki's public URL, for meta.location.
	BaseURL string
	// DefaultRole is the global role of new users.
	DefaultRole string
	// Role, when set, returns the default role in effect instead.
	Role func() string
}

type scimError struct {
	status   int
	scimType string
	detail   string
}

func (e *scimError) Error() string { return e.detail }

func errf(status int, scimType, format string, args ...any) error {
	return &scimError{status: status, scimType: scimType, detail: fmt.Sprintf(format, args...)}
}

var errNotFound = errf(http.StatusNotFound, "", "resource not found")

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/scim+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var se *scimError
	if !errors.As(err, &se) {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			se = &scimError{status: http.StatusConflict, scimType: "uniqueness", detail: "a resource with this name or externalId exists"}
		} else if errors.As(err, &pe) && pe.Code == "22P02" {
			se = errNotFound.(*scimError)
		} else {
			h.Log.ErrorContext(r.Context(), "scim", "error", err)
			se = &scimError{status: http.StatusInternalServerError, detail: "internal server error"}
		}
	}
	body := map[string]any{"schemas": []string{schemaError}, "status": strconv.Itoa(se.status), "detail": se.detail}
	if se.scimType != "" {
		body["scimType"] = se.scimType
	}
	writeJSON(w, se.status, body)
}

// ServeHTTP authenticates the provisioning token and routes the request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="ProWiki SCIM"`)
		h.fail(w, r, errf(http.StatusUnauthorized, "", "a SCIM bearer token is required"))
		return
	}
	tok, err := auth.LookupSCIMToken(r.Context(), h.Pool, strings.TrimSpace(secret))
	if err != nil {
		if errors.Is(err, auth.ErrUnauthenticated) {
			h.fail(w, r, errf(http.StatusUnauthorized, "", "invalid or revoked SCIM token"))
		} else {
			h.fail(w, r, err)
		}
		return
	}
	ctx := audit.WithActor(r.Context(), audit.Actor{Type: audit.ActorSCIM, Source: audit.SourceSCIM})
	r = r.WithContext(context.WithValue(ctx, tokenKey{}, tok.Name))

	path := strings.Trim(strings.TrimPrefix(r.URL.Path, Prefix), "/")
	resource, id, _ := strings.Cut(path, "/")
	switch {
	case resource == "ServiceProviderConfig" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, h.spConfig())
	case resource == "ResourceTypes" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, h.resourceTypes(id))
	case resource == "Schemas" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, h.schemas(id))
	case resource == "Users":
		h.users(w, r, id)
	case resource == "Groups":
		h.groups(w, r, id)
	default:
		h.fail(w, r, errNotFound)
	}
}

type tokenKey struct{}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil {
		return errf(http.StatusBadRequest, "invalidSyntax", "the body is not valid JSON: %v", err)
	}
	return nil
}

func (h *Handler) location(kind, id string) string {
	return strings.TrimSuffix(h.BaseURL, "/") + Prefix + "/" + kind + "/" + id
}

// paging reads startIndex and count (RFC 7644 3.4.2.4).
func paging(r *http.Request) (start, count int) {
	start, count = 1, 100
	if v, err := strconv.Atoi(r.URL.Query().Get("startIndex")); err == nil && v > 1 {
		start = v
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("count")); err == nil && v >= 0 {
		count = min(v, maxCount)
	}
	return start, count
}

func listResponse(resources []any, total, start int) map[string]any {
	if resources == nil {
		resources = []any{}
	}
	return map[string]any{"schemas": []string{schemaList}, "totalResults": total, "startIndex": start,
		"itemsPerPage": len(resources), "Resources": resources}
}

var filterPattern = regexp.MustCompile(`(?i)^\s*([a-z][a-z0-9.\[\]" =]*?)\s+eq\s+"((?:[^"\\]|\\.)*)"\s*$`)

// parseFilter supports the equality filters identity providers use to find
// existing resources, such as userName eq "ada@example.com".
func parseFilter(f string) (attr, value string, err error) {
	if strings.TrimSpace(f) == "" {
		return "", "", nil
	}
	m := filterPattern.FindStringSubmatch(f)
	if m == nil {
		return "", "", errf(http.StatusBadRequest, "invalidFilter", "only attribute eq \"value\" filters are supported")
	}
	value, uerr := strconv.Unquote(`"` + m[2] + `"`)
	if uerr != nil {
		value = m[2]
	}
	return strings.ToLower(strings.ReplaceAll(m[1], " ", "")), value, nil
}

// boolValue reads booleans that some providers send as strings.
func boolValue(v any) (bool, bool) {
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		p, err := strconv.ParseBool(strings.ToLower(b))
		return p, err == nil
	}
	return false, false
}

func stringValue(v any) (string, bool) {
	s, ok := v.(string)
	return strings.TrimSpace(s), ok
}

func meta(kind string, created, modified time.Time, loc string) map[string]any {
	return map[string]any{"resourceType": kind, "created": created.UTC().Format(time.RFC3339), "lastModified": modified.UTC().Format(time.RFC3339),
		"location": loc}
}

type patchRequest struct {
	Schemas    []string `json:"schemas"`
	Operations []struct {
		Op    string          `json:"op"`
		Path  string          `json:"path"`
		Value json.RawMessage `json:"value"`
	} `json:"Operations"`
}

func (h *Handler) tx(ctx context.Context, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, h.Pool, fn)
}

func itoa(n int) string { return strconv.Itoa(n) }
