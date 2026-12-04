// Package controls holds frameworks and their requirements, the control
// catalog and the Statement of Applicability (spec 5.3).
package controls

import (
	"bytes"
	"context"
	"embed"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"gopkg.in/yaml.v3"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Framework is a set of requirements such as ISO/IEC 27001 Annex A.
type Framework struct {
	ID               string    `json:"id"`
	Key              string    `json:"key"`
	Name             string    `json:"name"`
	Version          string    `json:"version"`
	Description      string    `json:"description"`
	Source           string    `json:"source"`
	RequirementCount int       `json:"requirementCount"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// Requirement is one clause, control or article of a framework.
type Requirement struct {
	ID          string `json:"id"`
	Ref         string `json:"ref"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Section     string `json:"section"`
}

// File is a framework as imported from YAML or CSV.
type File struct {
	Key          string            `yaml:"key" json:"key"`
	Name         string            `yaml:"name" json:"name"`
	Version      string            `yaml:"version" json:"version"`
	Description  string            `yaml:"description" json:"description"`
	Requirements []FileRequirement `yaml:"requirements" json:"requirements"`
}

// FileRequirement is a requirement in an import file.
type FileRequirement struct {
	Ref         string `yaml:"ref" json:"ref"`
	Title       string `yaml:"title" json:"title"`
	Description string `yaml:"description" json:"description"`
	Section     string `yaml:"section" json:"section"`
}

// MaxRequirements caps one framework.
const MaxRequirements = 2000

var keyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", identity.ErrInvalid, fmt.Sprintf(format, args...))
}

// ParseYAML reads a framework file:
//
//	key: iso27001-2022
//	name: ISO/IEC 27001:2022 Annex A
//	requirements:
//	  - {ref: A.5.1, title: Policies for information security, section: 5 Organizational controls}
func ParseYAML(data []byte) (File, error) {
	var f File
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return f, invalid("cannot read YAML: %v", err)
	}
	return f, f.validate()
}

// ParseCSV reads requirements from CSV with a header row naming the columns
// ref and title, and optionally section and description. The framework
// itself is described by meta.
func ParseCSV(data []byte, meta File) (File, error) {
	f := meta
	f.Requirements = nil
	rd := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	rd.FieldsPerRecord = -1
	rd.TrimLeadingSpace = true
	header, err := rd.Read()
	if err != nil {
		return f, invalid("cannot read CSV header: %v", err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, need := range []string{"ref", "title"} {
		if _, ok := col[need]; !ok {
			return f, invalid("the CSV needs a %q column", need)
		}
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	for line := 2; ; line++ {
		rec, err := rd.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return f, invalid("cannot read CSV line %d: %v", line, err)
		}
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		f.Requirements = append(f.Requirements, FileRequirement{
			Ref: get(rec, "ref"), Title: get(rec, "title"), Section: get(rec, "section"), Description: get(rec, "description"),
		})
	}
	return f, f.validate()
}

func (f *File) validate() error {
	f.Key = strings.TrimSpace(f.Key)
	f.Name = strings.TrimSpace(f.Name)
	if !keyPattern.MatchString(f.Key) {
		return invalid("framework key must be 2 to 40 lowercase letters, digits or dashes")
	}
	if f.Name == "" || len(f.Name) > 200 {
		return invalid("framework name must be 1 to 200 characters")
	}
	if len(f.Requirements) == 0 {
		return invalid("the framework has no requirements")
	}
	if len(f.Requirements) > MaxRequirements {
		return invalid("a framework can have at most %d requirements", MaxRequirements)
	}
	seen := map[string]bool{}
	for i := range f.Requirements {
		rq := &f.Requirements[i]
		rq.Ref, rq.Title = strings.TrimSpace(rq.Ref), strings.TrimSpace(rq.Title)
		if rq.Ref == "" || len(rq.Ref) > 60 {
			return invalid("requirement %d: ref must be 1 to 60 characters", i+1)
		}
		if rq.Title == "" || len(rq.Title) > 300 {
			return invalid("requirement %s: title must be 1 to 300 characters", rq.Ref)
		}
		if seen[rq.Ref] {
			return invalid("requirement %s appears twice", rq.Ref)
		}
		seen[rq.Ref] = true
	}
	return nil
}

// ImportResult counts what an import changed.
type ImportResult struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
}

// Import creates or replaces the framework with the file's key. Requirements
// match by ref; ones missing from the file are removed with their control
// mappings and SoA entries.
func Import(ctx context.Context, tx pgx.Tx, f File, source, userID string) (Framework, ImportResult, error) {
	var res ImportResult
	if err := f.validate(); err != nil {
		return Framework{}, res, err
	}
	var id string
	var created bool
	if err := tx.QueryRow(ctx, `INSERT INTO frameworks (key, name, version, description, source, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (key) DO UPDATE SET name = $2, version = $3, description = $4, source = $5, updated_at = now()
		RETURNING id, xmax = 0`, f.Key, f.Name, f.Version, f.Description, source, userID).Scan(&id, &created); err != nil {
		return Framework{}, res, err
	}
	existing := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT ref FROM requirements WHERE framework_id = $1`, id)
	if err != nil {
		return Framework{}, res, err
	}
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			rows.Close()
			return Framework{}, res, err
		}
		existing[ref] = true
	}
	rows.Close()
	refs := make([]string, 0, len(f.Requirements))
	for i, rq := range f.Requirements {
		refs = append(refs, rq.Ref)
		if existing[rq.Ref] {
			res.Updated++
		} else {
			res.Added++
		}
		if _, err := tx.Exec(ctx, `INSERT INTO requirements (framework_id, ref, title, description, section, position)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (framework_id, ref) DO UPDATE SET title = $3, description = $4, section = $5, position = $6`,
			id, rq.Ref, rq.Title, rq.Description, rq.Section, i); err != nil {
			return Framework{}, res, err
		}
	}
	tag, err := tx.Exec(ctx, `DELETE FROM requirements WHERE framework_id = $1 AND NOT (ref = ANY($2))`, id, refs)
	if err != nil {
		return Framework{}, res, err
	}
	res.Removed = int(tag.RowsAffected())
	action := "framework.import"
	if !created {
		action = "framework.reimport"
	}
	if err := audit.Record(ctx, tx, audit.Entry{Action: action, ObjectType: "framework", ObjectID: id,
		After: map[string]any{"key": f.Key, "name": f.Name, "version": f.Version, "source": source}, Metadata: map[string]any{"result": res}}); err != nil {
		return Framework{}, res, err
	}
	fw, err := GetFramework(ctx, tx, f.Key)
	return fw, res, err
}

const frameworkColumns = `f.id, f.key, f.name, f.version, f.description, f.source,
	(SELECT count(*) FROM requirements r WHERE r.framework_id = f.id), f.updated_at`

func scanFramework(row pgx.Row) (Framework, error) {
	var f Framework
	err := row.Scan(&f.ID, &f.Key, &f.Name, &f.Version, &f.Description, &f.Source, &f.RequirementCount, &f.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, identity.ErrNotFound
	}
	return f, err
}

// Frameworks lists all frameworks by name.
func Frameworks(ctx context.Context, db identity.DB) ([]Framework, error) {
	rows, err := db.Query(ctx, `SELECT `+frameworkColumns+` FROM frameworks f ORDER BY f.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Framework
	for rows.Next() {
		f, err := scanFramework(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetFramework returns a framework by key.
func GetFramework(ctx context.Context, db identity.DB, key string) (Framework, error) {
	return scanFramework(db.QueryRow(ctx, `SELECT `+frameworkColumns+` FROM frameworks f WHERE f.key = $1`, key))
}

// Requirements lists a framework's requirements in file order.
func Requirements(ctx context.Context, db identity.DB, frameworkID string) ([]Requirement, error) {
	rows, err := db.Query(ctx, `SELECT id, ref, title, description, section FROM requirements WHERE framework_id = $1 ORDER BY position, ref`, frameworkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Requirement
	for rows.Next() {
		var r Requirement
		if err := rows.Scan(&r.ID, &r.Ref, &r.Title, &r.Description, &r.Section); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RequirementRef is a requirement with its framework, as shown on a control.
type RequirementRef struct {
	ID            string `json:"id"`
	FrameworkKey  string `json:"frameworkKey"`
	FrameworkName string `json:"frameworkName"`
	Ref           string `json:"ref"`
	Title         string `json:"title"`
}

// SearchRequirements finds requirements by ref or title, for mapping controls.
func SearchRequirements(ctx context.Context, db identity.DB, q, frameworkKey string, limit int) ([]RequirementRef, error) {
	pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(q)) + "%"
	rows, err := db.Query(ctx, `SELECT r.id, f.key, f.name, r.ref, r.title FROM requirements r JOIN frameworks f ON f.id = r.framework_id
		WHERE (r.ref ILIKE $1 OR r.title ILIKE $1) AND ($2 = '' OR f.key = $2)
		ORDER BY f.name, r.position LIMIT $3`, pattern, frameworkKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RequirementRef
	for rows.Next() {
		var r RequirementRef
		if err := rows.Scan(&r.ID, &r.FrameworkKey, &r.FrameworkName, &r.Ref, &r.Title); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteFramework removes a framework with its mappings and SoA entries.
func DeleteFramework(ctx context.Context, tx pgx.Tx, key string) error {
	f, err := GetFramework(ctx, tx, key)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM frameworks WHERE id = $1`, f.ID); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Entry{Action: "framework.delete", ObjectType: "framework", ObjectID: f.ID,
		Before: map[string]any{"key": f.Key, "name": f.Name, "requirements": f.RequirementCount}})
}

//go:embed library/*.yaml
var library embed.FS

// LibraryEntry is a framework shipped with ProWiki.
type LibraryEntry struct {
	Key              string `json:"key"`
	Name             string `json:"name"`
	Version          string `json:"version"`
	Description      string `json:"description"`
	RequirementCount int    `json:"requirementCount"`
}

// Library lists the frameworks shipped with ProWiki.
func Library() ([]LibraryEntry, error) {
	names, err := library.ReadDir("library")
	if err != nil {
		return nil, err
	}
	var out []LibraryEntry
	for _, n := range names {
		f, err := LibraryFile(strings.TrimSuffix(n.Name(), ".yaml"))
		if err != nil {
			return nil, err
		}
		out = append(out, LibraryEntry{Key: f.Key, Name: f.Name, Version: f.Version, Description: f.Description, RequirementCount: len(f.Requirements)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// LibraryFile returns a shipped framework by key.
func LibraryFile(key string) (File, error) {
	if !keyPattern.MatchString(key) {
		return File{}, identity.ErrNotFound
	}
	data, err := library.ReadFile(path.Join("library", key+".yaml"))
	if err != nil {
		return File{}, identity.ErrNotFound
	}
	f, err := ParseYAML(data)
	if err != nil {
		return f, fmt.Errorf("library %s: %w", key, err)
	}
	if f.Key != key {
		return f, fmt.Errorf("library %s: file declares key %s", key, f.Key)
	}
	return f, nil
}
