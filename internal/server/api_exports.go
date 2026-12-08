package server

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/export"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/risks"
	"github.com/clbi/prowiki/internal/tools"
)

// Exports (spec 10, backlog G-17): registers as CSV or XLSX, and a whole
// space as a ZIP of JSON files and attachments. Every export reads through
// the REST handlers in-process, so it contains exactly what the caller may
// see through the API.

func (a *api) exportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/exports/risks", a.handleExportRisks)
	mux.HandleFunc("GET /api/v1/exports/items", a.handleExportItems)
	mux.HandleFunc("GET /api/v1/spaces/{key}/exports/controls", a.handleExportControls)
	mux.HandleFunc("GET /api/v1/spaces/{key}/exports/pages", a.handleExportPages)
	mux.HandleFunc("GET /api/v1/spaces/{key}/exports/soa", a.handleExportSoA)
	mux.HandleFunc("GET /api/v1/spaces/{key}/export", a.handleExportSpace)
}

// apiGet calls a GET endpoint in-process as the caller and decodes the JSON.
func (a *api) apiGet(ctx context.Context, p string, out any) error {
	raw, err := apiCaller{handler: a.mux}.Call(ctx, http.MethodGet, p, nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// writeRegister fetches JSON from path, builds a table and writes it in the
// format the request asks for.
func (a *api) writeRegister(w http.ResponseWriter, r *http.Request, apiPath, filename string, build func(raw json.RawMessage) (export.Table, error)) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "xlsx" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "format must be csv or xlsx")
		return
	}
	var raw json.RawMessage
	if err := a.apiGet(r.Context(), apiPath, &raw); err != nil {
		a.failCall(w, r, err)
		return
	}
	t, err := build(raw)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	name := filename + "-" + time.Now().Format("2006-01-02") + "." + format
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		err = export.WriteCSV(w, t)
	} else {
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		err = export.WriteXLSX(w, t)
	}
	if err != nil {
		a.log.ErrorContext(r.Context(), "export", "error", err, "path", r.URL.Path)
	}
}

// failCall writes the error an in-process API call returned.
func (a *api) failCall(w http.ResponseWriter, r *http.Request, err error) {
	var te *tools.Error
	if errors.As(err, &te) {
		httpx.WriteError(w, te.Status, te.Code, te.Message)
		return
	}
	a.fail(w, r, err)
}

func passQuery(r *http.Request, keys ...string) string {
	v := url.Values{}
	for _, k := range keys {
		if s := r.URL.Query().Get(k); s != "" {
			v.Set(k, s)
		}
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

func (a *api) handleExportRisks(w http.ResponseWriter, r *http.Request) {
	a.writeRegister(w, r, "/risks"+passQuery(r, "space", "open"), "risks", func(raw json.RawMessage) (export.Table, error) {
		var v struct{ Risks []risks.Row }
		if err := json.Unmarshal(raw, &v); err != nil {
			return export.Table{}, err
		}
		t := export.Table{Name: "Risks", Columns: []string{"Key", "Title", "Space", "Status", "Category", "Owner", "Threat", "Vulnerability", "Assets",
			"Likelihood", "Impact", "Inherent score", "Inherent level", "Treatment", "Treatment plan", "Residual likelihood", "Residual impact",
			"Residual score", "Residual level", "Above appetite", "Acceptance", "Review date", "Review due"}}
		for _, x := range v.Risks {
			owner := ""
			if x.Owner != nil {
				owner = x.Owner.DisplayName
			}
			t.Add(x.Key, x.Title, x.SpaceKey, x.Status, x.Category, owner, x.Threat, x.Vulnerability, x.Assets,
				intCell(x.Likelihood), intCell(x.Impact), intCell(x.InherentScore), levelName(x.InherentLevel), x.Treatment, x.TreatmentPlan,
				intCell(x.ResidualLikelihood), intCell(x.ResidualImpact), intCell(x.ResidualScore), levelName(x.ResidualLevel), x.AboveAppetite,
				x.Acceptance.Status, dateCell(x.ReviewDate), x.ReviewDue)
		}
		return t, nil
	})
}

func (a *api) handleExportItems(w http.ResponseWriter, r *http.Request) {
	q := passQuery(r, "space", "q")
	sep := "?"
	if q != "" {
		sep = "&"
	}
	a.writeRegister(w, r, "/items"+q+sep+"limit=1000", "items", func(raw json.RawMessage) (export.Table, error) {
		var v struct{ Items []items.Item }
		if err := json.Unmarshal(raw, &v); err != nil {
			return export.Table{}, err
		}
		fieldKeys := map[string]bool{}
		for _, it := range v.Items {
			for k := range it.Fields {
				fieldKeys[k] = true
			}
		}
		custom := make([]string, 0, len(fieldKeys))
		for k := range fieldKeys {
			custom = append(custom, k)
		}
		sort.Strings(custom)
		t := export.Table{Name: "Items", Columns: append([]string{"Key", "Space", "Type", "Title", "Status", "Status category", "Assignee", "Reporter",
			"Priority", "Labels", "Start", "Due", "Estimate", "Score", "Parent", "Created", "Updated", "Resolved"}, custom...)}
		for _, it := range v.Items {
			row := []any{it.Key, it.SpaceKey, it.TypeName, it.Title, it.StatusName, it.StatusCategory, userName(it.Assignee), userName(it.Reporter),
				it.Priority, strings.Join(it.Labels, ", "), dateCell(it.StartDate), dateCell(it.DueDate), floatCell(it.Estimate), floatCell(it.Score),
				deref(it.ParentKey), it.CreatedAt, it.UpdatedAt, timeCell(it.ResolvedAt)}
			for _, k := range custom {
				row = append(row, fieldCell(it.Fields[k]))
			}
			t.Rows = append(t.Rows, row)
		}
		return t, nil
	})
}

func (a *api) handleExportControls(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	a.writeRegister(w, r, "/spaces/"+url.PathEscape(key)+"/controls", key+"-controls", func(raw json.RawMessage) (export.Table, error) {
		var v struct{ Controls []controls.Control }
		if err := json.Unmarshal(raw, &v); err != nil {
			return export.Table{}, err
		}
		t := export.Table{Name: "Controls", Columns: []string{"Ref", "Title", "Description", "Owner", "Status", "Effectiveness", "Test every (months)",
			"Last tested", "Next test due", "Test overdue", "Evidence", "Evidence every (months)", "Last evidence", "Next evidence due", "Evidence overdue",
			"Requirements", "Updated"}}
		for _, c := range v.Controls {
			owner := ""
			if c.Owner != nil {
				owner = c.Owner.DisplayName
			}
			var reqs []string
			for _, q := range c.Requirements {
				reqs = append(reqs, q.FrameworkKey+" "+q.Ref)
			}
			t.Add(c.Ref, c.Title, c.Description, owner, c.Status, c.Effectiveness, intCell(c.TestFrequencyMonths), dateCell(c.LastTestedAt),
				dateCell(c.NextTestDue), c.TestOverdue, c.Evidence, intCell(c.EvidenceFrequencyMonths), dateCell(c.LastEvidenceAt), dateCell(c.NextEvidenceDue),
				c.EvidenceOverdue, strings.Join(reqs, "; "), c.UpdatedAt)
		}
		return t, nil
	})
}

func (a *api) handleExportPages(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	a.writeRegister(w, r, "/spaces/"+url.PathEscape(key)+"/page-register", key+"-pages", func(raw json.RawMessage) (export.Table, error) {
		var v struct{ Pages []pages.RegisterRow }
		if err := json.Unmarshal(raw, &v); err != nil {
			return export.Table{}, err
		}
		customKeys := map[string]bool{}
		for _, p := range v.Pages {
			for k := range p.Custom {
				customKeys[k] = true
			}
		}
		custom := make([]string, 0, len(customKeys))
		for k := range customKeys {
			custom = append(custom, k)
		}
		sort.Strings(custom)
		t := export.Table{Name: "Pages", Columns: append([]string{"Title", "Version", "Owner", "Status", "Classification", "Review date",
			"Review every (months)", "Review due", "Last reviewed", "Last reviewed by", "Updated", "Link"}, custom...)}
		for _, p := range v.Pages {
			owner, reviewer := "", ""
			if p.Owner != nil {
				owner = p.Owner.DisplayName
			}
			if p.LastReviewedBy != nil {
				reviewer = p.LastReviewedBy.DisplayName
			}
			row := []any{p.Title, p.Version, owner, p.Status, p.Classification, dateCell(p.ReviewDate), intCell(p.ReviewIntervalMonths), p.ReviewDue,
				timeCell(p.LastReviewedAt), reviewer, p.Updated, a.baseURL + "/spaces/" + key + "/pages/" + p.ID}
			for _, k := range custom {
				row = append(row, p.Custom[k])
			}
			t.Rows = append(t.Rows, row)
		}
		return t, nil
	})
}

func (a *api) handleExportSoA(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	fw := r.URL.Query().Get("framework")
	a.writeRegister(w, r, "/spaces/"+url.PathEscape(key)+"/soa"+passQuery(r, "framework"), key+"-soa-"+fw, func(raw json.RawMessage) (export.Table, error) {
		var v struct {
			Framework controls.Framework
			Rows      []controls.SoARow
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return export.Table{}, err
		}
		t := export.Table{Name: "SoA " + v.Framework.Key, Columns: []string{"Ref", "Title", "Section", "Applicable", "Justification", "Coverage", "Controls"}}
		for _, x := range v.Rows {
			var cs []string
			for _, c := range x.Controls {
				cs = append(cs, c.Ref+" "+c.Title+" ("+strings.ReplaceAll(c.Status, "_", " ")+")")
			}
			t.Add(x.Ref, x.Title, x.Section, x.Applicable, x.Justification, strings.ReplaceAll(x.Coverage, "_", " "), strings.Join(cs, "\n"))
		}
		return t, nil
	})
}

func intCell(n *int) any {
	if n == nil {
		return nil
	}
	return *n
}

func floatCell(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

func timeCell(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

// dateCell turns YYYY-MM-DD into a date; other text stays text.
func dateCell(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	if t, err := time.Parse("2006-01-02", *s); err == nil {
		return t
	}
	return *s
}

func levelName(l *risks.Level) string {
	if l == nil {
		return ""
	}
	return l.Name
}

func userName(u *items.UserRef) string {
	if u == nil {
		return ""
	}
	return u.DisplayName
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// fieldCell formats a custom field value: numbers stay numbers, lists are
// joined, users show their name.
func fieldCell(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case string, float64, bool:
		return x
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, export.Text(fieldCell(e)))
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if n, ok := x["displayName"].(string); ok {
			return n
		}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// ---- space export ----

func (a *api) handleExportSpace(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	ctx := r.Context()
	if err := audit.Record(ctx, a.pool, audit.Entry{Action: "space.export", ObjectType: "space", ObjectID: s.ID, SpaceID: &s.ID}); err != nil {
		a.fail(w, r, err)
		return
	}
	var numbers []int64
	rows, err := a.pool.Query(ctx, `SELECT number FROM items WHERE space_id = $1 AND deleted_at IS NULL ORDER BY number`, s.ID)
	if err == nil {
		for rows.Next() {
			var n int64
			if err = rows.Scan(&n); err != nil {
				break
			}
			numbers = append(numbers, n)
		}
		rows.Close()
		if err == nil {
			err = rows.Err()
		}
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+s.Key+"-export-"+time.Now().Format("2006-01-02")+`.zip"`)
	z := zip.NewWriter(w)
	x := &spaceExport{a: a, ctx: ctx, z: z, files: map[string]int{}}
	base := "/spaces/" + url.PathEscape(s.Key)

	// Space configuration.
	x.copy("space.json", base)
	x.copy("members.json", base+"/members")
	x.copy("item-types.json", base+"/item-types")
	x.copy("workflows.json", base+"/workflows")
	x.copy("controls.json", base+"/controls")
	x.copy("recurrences.json", base+"/recurrences")
	x.copy("page-templates.json", base+"/templates")
	x.copy("page-register.json", base+"/page-register")
	x.copy("risk-matrix.json", "/risk-matrix")

	// Pages with comments, version list and attachments.
	var tree struct {
		Pages []struct{ ID string }
	}
	if err := a.apiGet(ctx, base+"/pages", &tree); err != nil {
		x.problem("pages", err)
	}
	for _, pg := range tree.Pages {
		id := url.PathEscape(pg.ID)
		x.bundle("pages/"+pg.ID+".json", map[string]string{
			"page": "/pages/" + id, "comments": "/pages/" + id + "/comments", "versions": "/pages/" + id + "/versions", "attachments": "/pages/" + id + "/attachments",
		})
		x.attachments(attachments.Owner{PageID: pg.ID})
	}

	// Items with comments, history and attachments.
	for _, n := range numbers {
		key := fmt.Sprintf("%s-%d", s.Key, n)
		x.bundle("items/"+key+".json", map[string]string{
			"item": "/items/" + key, "comments": "/items/" + key + "/comments", "history": "/items/" + key + "/history", "attachments": "/items/" + key + "/attachments",
		})
		var it struct{ Item struct{ ID string } }
		if err := a.apiGet(ctx, "/items/"+key, &it); err == nil {
			x.attachments(attachments.Owner{ItemID: it.Item.ID})
		}
	}

	x.write("manifest.json", map[string]any{
		"format":      "prowiki-space-export",
		"version":     1,
		"space":       s.Key,
		"exportedAt":  time.Now().UTC(),
		"exportedBy":  p.User.Email,
		"pages":       len(tree.Pages),
		"items":       len(numbers),
		"attachments": x.files["attachment"],
		"problems":    nonNil(x.problems),
	})
	if err := z.Close(); err != nil {
		a.log.ErrorContext(ctx, "space export", "error", err, "space", s.Key)
	}
}

type spaceExport struct {
	a        *api
	ctx      context.Context
	z        *zip.Writer
	files    map[string]int
	problems []string
}

func (x *spaceExport) problem(what string, err error) {
	x.problems = append(x.problems, what+": "+err.Error())
}

func (x *spaceExport) write(name string, v any) {
	f, err := x.z.Create(name)
	if err != nil {
		x.problem(name, err)
		return
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		x.problem(name, err)
	}
}

// copy writes the JSON an API path returns.
func (x *spaceExport) copy(name, apiPath string) {
	var v json.RawMessage
	if err := x.a.apiGet(x.ctx, apiPath, &v); err != nil {
		x.problem(name, err)
		return
	}
	x.write(name, v)
}

// bundle writes several API responses as one JSON object.
func (x *spaceExport) bundle(name string, parts map[string]string) {
	out := map[string]json.RawMessage{}
	for k, p := range parts {
		var v json.RawMessage
		if err := x.a.apiGet(x.ctx, p, &v); err != nil {
			x.problem(name+" "+k, err)
			continue
		}
		out[k] = v
	}
	x.write(name, out)
}

// attachments copies the files of a page or item into attachments/<id>/.
func (x *spaceExport) attachments(o attachments.Owner) {
	list, err := attachments.List(x.ctx, x.a.pool, o)
	if err != nil {
		x.problem("attachments", err)
		return
	}
	for _, att := range list {
		rc, err := x.a.storage.Open(x.ctx, x.a.pool, att)
		if err != nil {
			x.problem("attachment "+att.ID, err)
			continue
		}
		name := path.Join("attachments", att.ID, safeFilename(att.Filename))
		f, err := x.z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: att.CreatedAt})
		if err == nil {
			_, err = io.Copy(f, rc)
		}
		_ = rc.Close()
		if err != nil {
			x.problem("attachment "+att.ID, err)
			continue
		}
		x.files["attachment"]++
	}
}

func safeFilename(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(s, ". ")
	if s == "" {
		return "file"
	}
	return s
}
