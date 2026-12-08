package tools

import (
	"context"
	"encoding/json"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/recurrences"
	"github.com/clbi/prowiki/internal/risks"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// GRC tools: risk assessment and acceptance, controls, frameworks and the
// Statement of Applicability, page approvals and the annual wheel.

var grcTools = []Tool{
	{
		Name:  "get_risk_matrix",
		Title: "Get risk matrix",
		Description: "Reads the risk matrix: the likelihood and impact scales with their labels, the score levels and the risk appetite. " +
			"Use it to pick likelihood and impact values for assess_risk.",
		Schema: object(map[string]any{}),
		Run:    getRiskMatrix,
	},
	{
		Name:  "list_frameworks",
		Title: "List frameworks",
		Description: "Lists the compliance frameworks (such as ISO 27001 or GDPR) that are installed, with their keys. " +
			"Framework keys are used by get_soa, set_applicability and the requirements of controls.",
		Schema: object(map[string]any{}),
		Run:    listFrameworks,
	},
	{
		Name:  "search_requirements",
		Title: "Search framework requirements",
		Description: "Finds requirements (clauses, controls, articles) of the installed frameworks by reference or title, " +
			"such as A.5.1 or \"access control\".",
		Schema: object(map[string]any{
			"query":     str("Reference or words of the title."),
			"framework": str("Optional framework key."),
		}, "query"),
		Run: searchRequirements,
	},
	{
		Name:  "get_control",
		Title: "Get control",
		Description: "Reads a control: description, owner, status, effectiveness, test schedule, evidence, the framework requirements " +
			"it meets and the risks, evidence items and policy pages linked to it.",
		Schema: object(map[string]any{
			"control": str("Control id, or its reference such as AC-01 together with space."),
			"space":   str("Space key, needed when control is a reference."),
		}, "control"),
		Run: getControl,
	},
	{
		Name:  "get_soa",
		Title: "Get Statement of Applicability",
		Description: "Reads a space's Statement of Applicability for one framework: per requirement whether it applies, the " +
			"justification, its coverage (covered, partial, gap, not_applicable) and the controls that meet it, plus a summary.",
		Schema: object(map[string]any{
			"space":     str("Space key."),
			"framework": str("Framework key (list_frameworks)."),
			"coverage":  enum("Optional: only requirements with this coverage.", "covered", "partial", "gap", "not_applicable"),
		}, "space", "framework"),
		Run: getSoA,
	},
	{
		Name:  "compliance_overview",
		Title: "Compliance overview",
		Description: "Summarizes compliance per space and framework: requirements covered, partial, gaps and not applicable, " +
			"the number of controls and overdue control tests.",
		Schema: object(map[string]any{}),
		Run:    complianceOverview,
	},
	{
		Name:        "list_pending_approvals",
		Title:       "List pending page approvals",
		Description: "Lists page drafts that wait for approval and that you can see, with who submitted them and whether you may approve.",
		Schema:      object(map[string]any{}),
		Run:         listPendingApprovals,
	},
	{
		Name:  "get_annual_wheel",
		Title: "Get annual wheel",
		Description: "Reads the annual wheel (årshjul) for a year: recurring work, page reviews, risk reviews and contract dates, " +
			"with whether each is done or only planned.",
		Schema: object(map[string]any{
			"year":     integer("Year; default the current year.", 2000, 2200),
			"space":    str("Optional space key."),
			"category": str("Optional: only events in this category."),
		}),
		Run: getAnnualWheel,
	},
	{
		Name:        "list_recurrences",
		Title:       "List recurring work",
		Description: "Lists the recurring work of a space (what feeds the annual wheel): title, item type, rule, next date and owner.",
		Schema:      object(map[string]any{"space": str("Space key.")}, "space"),
		Run:         listRecurrences,
	},
	{
		Name:  "assess_risk",
		Title: "Assess risk",
		Write: true,
		Description: "Sets the risk assessment of a risk item: likelihood and impact before and after treatment, treatment and plan, " +
			"owner, category, threat, vulnerability, assets and next review date. Only the fields you pass change. Likelihood and " +
			"impact go together and run from 1 to the matrix size (get_risk_matrix); 0 clears a pair. Choosing the accept treatment " +
			"asks for acceptance approval.",
		Schema: object(map[string]any{
			"key":                str("Risk item key, such as RISK-4."),
			"likelihood":         integer("Inherent likelihood (before treatment); 0 clears.", 0, 10),
			"impact":             integer("Inherent impact (before treatment); 0 clears.", 0, 10),
			"residualLikelihood": integer("Residual likelihood (after treatment); 0 clears.", 0, 10),
			"residualImpact":     integer("Residual impact (after treatment); 0 clears.", 0, 10),
			"treatment":          enum("Treatment; empty clears.", "", "mitigate", "accept", "transfer", "avoid"),
			"treatmentPlan":      str("How the risk is treated."),
			"owner":              str("Risk owner: an email address, a name, \"me\", or empty to clear."),
			"category":           str("Category."),
			"threat":             str("Threat."),
			"vulnerability":      str("Vulnerability."),
			"assets":             str("Affected assets."),
			"reviewDate":         str("Next review date, YYYY-MM-DD, or empty to clear."),
		}, "key"),
		Run: assessRisk,
	},
	{
		Name:  "decide_risk_acceptance",
		Title: "Decide risk acceptance",
		Write: true,
		Description: "Approves or rejects the pending acceptance of a risk. Space admins decide; risks above the risk appetite " +
			"need an admin.",
		Schema: object(map[string]any{
			"key":     str("Risk item key."),
			"approve": boolean("true to approve, false to reject."),
			"note":    str("Optional reason."),
		}, "key", "approve"),
		Run: decideRiskAcceptance,
	},
	{
		Name:  "create_control",
		Title: "Create control",
		Write: true,
		Description: "Adds a control to a space's control catalog. requirements are framework requirements the control meets, " +
			"written framework:ref such as iso27001:A.5.15.",
		Schema: object(map[string]any{
			"space":                   str("Space key."),
			"ref":                     str("Control reference, such as AC-01."),
			"title":                   str("Title."),
			"description":             str("Optional description."),
			"owner":                   str("Optional owner: an email address, a name or \"me\"."),
			"status":                  enum("Status (default planned).", "planned", "in_progress", "implemented", "not_applicable"),
			"effectiveness":           enum("Optional effectiveness.", "", "effective", "partially_effective", "ineffective"),
			"testFrequencyMonths":     integer("Optional months between control tests.", 1, 60),
			"evidenceFrequencyMonths": integer("Optional months between evidence collections; the owner is reminded when evidence is due.", 1, 60),
			"evidence":                str("Optional evidence notes."),
			"requirements":            strList("Optional requirements, as framework:ref."),
		}, "space", "ref", "title"),
		Run: createControl,
	},
	{
		Name:  "update_control",
		Title: "Update control",
		Write: true,
		Description: "Changes a control. Only the fields you pass change. Use it to record a test (lastTestedAt and effectiveness), " +
			"record collected evidence (lastEvidenceAt), set intervals, update status or evidence notes, or map requirements (addRequirements and removeRequirements, as framework:ref).",
		Schema: object(map[string]any{
			"control":                 str("Control id, or its reference together with space."),
			"space":                   str("Space key, needed when control is a reference."),
			"ref":                     str("New reference."),
			"title":                   str("New title."),
			"description":             str("New description."),
			"owner":                   str("Owner: an email address, a name, \"me\", or empty to clear."),
			"status":                  enum("Status.", "planned", "in_progress", "implemented", "not_applicable"),
			"effectiveness":           enum("Effectiveness; empty clears.", "", "effective", "partially_effective", "ineffective"),
			"testFrequencyMonths":     integer("Months between control tests; 0 clears.", 0, 60),
			"lastTestedAt":            str("Date of the last test, YYYY-MM-DD, or empty to clear."),
			"evidenceFrequencyMonths": integer("Months between evidence collections; 0 clears.", 0, 60),
			"lastEvidenceAt":          str("Date evidence was last collected, YYYY-MM-DD, or empty to clear. Linking an evidence item sets it to today."),
			"evidence":                str("Evidence notes (replaces the old ones)."),
			"addRequirements":         strList("Requirements to map, as framework:ref."),
			"removeRequirements":      strList("Requirements to unmap, as framework:ref."),
		}, "control"),
		Run: updateControl,
	},
	{
		Name:  "link_control",
		Title: "Link control",
		Write: true,
		Description: "Links a control to a risk it mitigates (kind mitigates, pass item), an item that is evidence for it " +
			"(kind evidence, pass item) or a policy page (kind policy, pass pageId).",
		Schema: object(map[string]any{
			"control": str("Control id, or its reference together with space."),
			"space":   str("Space key, needed when control is a reference."),
			"kind":    enum("Kind of link.", "mitigates", "evidence", "policy"),
			"item":    str("Item key, for mitigates and evidence."),
			"pageId":  str("Page id, for policy."),
		}, "control", "kind"),
		Run: linkControl,
	},
	{
		Name:  "set_applicability",
		Title: "Set requirement applicability",
		Write: true,
		Description: "Marks a framework requirement as applicable or not applicable in a space's Statement of Applicability. " +
			"A requirement that does not apply needs a justification.",
		Schema: object(map[string]any{
			"space":         str("Space key."),
			"framework":     str("Framework key."),
			"requirement":   str("Requirement reference, such as A.5.1."),
			"applicable":    boolean("Whether the requirement applies."),
			"justification": str("Why it applies or does not apply."),
		}, "space", "framework", "requirement", "applicable"),
		Run: setApplicability,
	},
	{
		Name:  "decide_page_approval",
		Title: "Approve or reject page draft",
		Write: true,
		Description: "Approves (publishes) or rejects the pending draft of a page that requires approval. Only the page's approvers " +
			"may decide.",
		Schema: object(map[string]any{
			"pageId":  str("Page id."),
			"approve": boolean("true to approve and publish, false to reject."),
			"comment": str("Optional comment to the author."),
		}, "pageId", "approve"),
		Run: decidePageApproval,
	},
	{
		Name:  "create_recurrence",
		Title: "Create recurring work",
		Write: true,
		Description: "Adds recurring work to a space, which creates an item each time it is due and shows on the annual wheel. " +
			"rule is an iCalendar RRULE: FREQ (DAILY, WEEKLY, MONTHLY, YEARLY), INTERVAL, BYMONTH, BYMONTHDAY, BYDAY (1MO, -1FR), " +
			"COUNT and UNTIL. Example: FREQ=YEARLY;BYMONTH=3;BYMONTHDAY=1 is every 1 March.",
		Schema: object(map[string]any{
			"space":       str("Space key."),
			"title":       str("Title of the items it creates."),
			"description": str("Optional description."),
			"type":        str("Item type key, such as task."),
			"category":    str("Optional wheel category, such as Audits."),
			"rule":        str("RRULE."),
			"startDate":   str("First date, YYYY-MM-DD."),
			"leadDays":    integer("Days before each date to create the item (default 0).", 0, 365),
			"owner":       str("Optional assignee: an email address, a name or \"me\"."),
			"priority":    enum("Optional priority.", "lowest", "low", "medium", "high", "highest"),
		}, "space", "title", "type", "rule", "startDate"),
		Run: createRecurrence,
	},
}

func getRiskMatrix(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	var m risks.Matrix
	if err := env.read(func(db identity.DB) (err error) {
		m, err = risks.GetMatrix(ctx, db)
		return err
	}); err != nil {
		return nil, err
	}
	return asMap(m)
}

func assessRisk(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Key                string  `json:"key"`
		Likelihood         *int    `json:"likelihood"`
		Impact             *int    `json:"impact"`
		ResidualLikelihood *int    `json:"residualLikelihood"`
		ResidualImpact     *int    `json:"residualImpact"`
		Treatment          *string `json:"treatment"`
		TreatmentPlan      *string `json:"treatmentPlan"`
		Owner              *string `json:"owner"`
		Category           *string `json:"category"`
		Threat             *string `json:"threat"`
		Vulnerability      *string `json:"vulnerability"`
		Assets             *string `json:"assets"`
		ReviewDate         *string `json:"reviewDate"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("key", a.Key); err != nil {
		return nil, err
	}
	// Only the attributes given are sent; the server keeps the others.
	in := map[string]any{}
	score := func(name string, v *int) {
		if v == nil {
			return
		}
		if *v == 0 {
			in[name] = nil
		} else {
			in[name] = *v
		}
	}
	score("likelihood", a.Likelihood)
	score("impact", a.Impact)
	score("residualLikelihood", a.ResidualLikelihood)
	score("residualImpact", a.ResidualImpact)
	for name, v := range map[string]*string{"treatment": a.Treatment, "treatmentPlan": a.TreatmentPlan, "category": a.Category,
		"threat": a.Threat, "vulnerability": a.Vulnerability, "assets": a.Assets, "reviewDate": a.ReviewDate} {
		if v != nil {
			in[name] = *v
		}
	}
	if a.Owner != nil {
		id, err := optionalUser(ctx, env, *a.Owner)
		if err != nil {
			return nil, err
		}
		in["ownerId"] = id
	}
	v, err := withRisk(ctx, env, a.Key, func(tx pgx.Tx, o risks.Opened) (risks.View, error) {
		return o.Patch(ctx, tx, raw(in))
	})
	if err != nil {
		return nil, err
	}
	m, err := asMap(v)
	if err != nil {
		return nil, err
	}
	return riskResult(env, a.Key, m), nil
}

func decideRiskAcceptance(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Key     string `json:"key"`
		Approve *bool  `json:"approve"`
		Note    string `json:"note"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("key", a.Key); err != nil {
		return nil, err
	}
	if a.Approve == nil {
		return nil, argErr("approve is required")
	}
	v, err := withRisk(ctx, env, a.Key, func(tx pgx.Tx, o risks.Opened) (risks.View, error) {
		return o.Decide(ctx, tx, *a.Approve, a.Note)
	})
	if err != nil {
		return nil, err
	}
	m, err := asMap(v)
	if err != nil {
		return nil, err
	}
	return riskResult(env, a.Key, m), nil
}

func riskResult(env Env, key string, r map[string]any) map[string]any {
	out := pick(r, "category", "owner", "threat", "vulnerability", "assets", "likelihood", "impact", "inherentScore", "inherentLevel",
		"treatment", "treatmentPlan", "residualLikelihood", "residualImpact", "residualScore", "residualLevel", "aboveAppetite",
		"reviewDate", "reviewDue", "acceptance", "canDecide")
	out["key"] = key
	out["url"] = env.link(itemPath(key))
	return prune(out)
}

func listFrameworks(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	var fws []controls.Framework
	if err := env.read(func(db identity.DB) (err error) {
		fws, err = controls.Frameworks(ctx, db)
		return err
	}); err != nil {
		return nil, err
	}
	list := make([]map[string]any, 0, len(fws))
	for _, f := range fws {
		m, err := asMap(f)
		if err != nil {
			return nil, err
		}
		list = append(list, pick(m, "key", "name", "version", "description", "requirementCount"))
	}
	return map[string]any{"frameworks": prune(list)}, nil
}

type requirementRef struct {
	ID           string `json:"id"`
	FrameworkKey string `json:"frameworkKey"`
	Ref          string `json:"ref"`
	Title        string `json:"title"`
}

func searchRequirements(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Query     string `json:"query"`
		Framework string `json:"framework"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("query", a.Query); err != nil {
		return nil, err
	}
	list, err := findRequirements(ctx, env, a.Query, a.Framework)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(list))
	for _, r := range list {
		out = append(out, map[string]any{"requirement": r.FrameworkKey + ":" + r.Ref, "frameworkKey": r.FrameworkKey, "ref": r.Ref, "title": r.Title})
	}
	return map[string]any{"requirements": out}, nil
}

func findRequirements(ctx context.Context, env Env, q, framework string) ([]requirementRef, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	var found any
	if err := env.read(func(db identity.DB) (err error) {
		found, err = controls.SearchRequirements(ctx, db, strings.TrimSpace(q), strings.TrimSpace(framework), 50)
		return err
	}); err != nil {
		return nil, err
	}
	var out []requirementRef
	err := json.Unmarshal(mustJSON(found), &out)
	return out, err
}

// requirementID resolves "framework:ref" to a requirement id.
func requirementID(ctx context.Context, env Env, spec string) (string, error) {
	fw, ref, ok := strings.Cut(strings.TrimSpace(spec), ":")
	if !ok || fw == "" || ref == "" {
		return "", argErr("write requirements as framework:ref, such as iso27001:A.5.15 (got %q)", spec)
	}
	list, err := findRequirements(ctx, env, ref, fw)
	if err != nil {
		return "", err
	}
	for _, r := range list {
		if strings.EqualFold(r.Ref, strings.TrimSpace(ref)) {
			return r.ID, nil
		}
	}
	return "", argErr("requirement %s not found in framework %s", ref, fw)
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func isID(s string) bool { return uuidPattern.MatchString(strings.TrimSpace(s)) }

// controlID resolves a control id, or a reference within space, to an id.
func controlID(ctx context.Context, env Env, control, space string) (string, error) {
	control = strings.TrimSpace(control)
	if err := required("control", control); err != nil {
		return "", err
	}
	if isID(control) {
		return control, nil
	}
	if strings.TrimSpace(space) == "" {
		return "", argErr("pass space together with a control reference, or use the control id")
	}
	list, _, err := spaceControls(ctx, env, space)
	if err != nil {
		return "", err
	}
	for _, c := range list {
		if strings.EqualFold(c.Ref, control) {
			return c.ID, nil
		}
	}
	return "", argErr("no control %s in space %s", control, space)
}

func controlResult(env Env, c map[string]any) map[string]any {
	delete(c, "spaceId")
	if links, ok := c["links"].([]any); ok {
		for _, l := range links {
			if m, ok := l.(map[string]any); ok {
				if k, _ := m["itemKey"].(string); k != "" {
					m["url"] = env.link(itemPath(k))
				}
			}
		}
	}
	return prune(c)
}

func getControl(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Control, Space string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	id, err := controlID(ctx, env, a.Control, a.Space)
	if err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var c controls.Control
	err = env.read(func(db identity.DB) error {
		o, err := controls.As(p).Open(ctx, db, id)
		if err != nil {
			return err
		}
		list := []controls.Control{o.Control}
		err = controls.As(p).VisibleLinks(ctx, db, list)
		c = list[0]
		return err
	})
	if err != nil {
		return nil, err
	}
	m, err := asMap(c)
	if err != nil {
		return nil, err
	}
	return controlResult(env, m), nil
}

type controlArgs struct {
	Control                 string   `json:"control"`
	Space                   string   `json:"space"`
	Ref                     *string  `json:"ref"`
	Title                   *string  `json:"title"`
	Description             *string  `json:"description"`
	Owner                   *string  `json:"owner"`
	Status                  *string  `json:"status"`
	Effectiveness           *string  `json:"effectiveness"`
	TestFrequencyMonths     *int     `json:"testFrequencyMonths"`
	LastTestedAt            *string  `json:"lastTestedAt"`
	EvidenceFrequencyMonths *int     `json:"evidenceFrequencyMonths"`
	LastEvidenceAt          *string  `json:"lastEvidenceAt"`
	Evidence                *string  `json:"evidence"`
	Requirements            []string `json:"requirements"`
	AddRequirements         []string `json:"addRequirements"`
	RemoveRequirements      []string `json:"removeRequirements"`
}

func (a controlArgs) apply(ctx context.Context, env Env, in map[string]any) error {
	for name, v := range map[string]*string{"ref": a.Ref, "title": a.Title, "description": a.Description, "status": a.Status,
		"effectiveness": a.Effectiveness, "evidence": a.Evidence} {
		if v != nil {
			in[name] = *v
		}
	}
	for name, v := range map[string]*string{"lastTestedAt": a.LastTestedAt, "lastEvidenceAt": a.LastEvidenceAt} {
		if v != nil {
			if *v == "" {
				in[name] = nil
			} else {
				in[name] = *v
			}
		}
	}
	for name, v := range map[string]*int{"testFrequencyMonths": a.TestFrequencyMonths, "evidenceFrequencyMonths": a.EvidenceFrequencyMonths} {
		if v != nil {
			if *v == 0 {
				in[name] = nil
			} else {
				in[name] = *v
			}
		}
	}
	if a.Owner != nil {
		id, err := optionalUser(ctx, env, *a.Owner)
		if err != nil {
			return err
		}
		in["ownerId"] = id
	}
	return nil
}

func createControl(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a controlArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	for name, v := range map[string]string{"space": a.Space, "ref": deref(a.Ref), "title": deref(a.Title)} {
		if err := required(name, v); err != nil {
			return nil, err
		}
	}
	in := map[string]any{"status": "planned"}
	if err := a.apply(ctx, env, in); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, spec := range a.Requirements {
		id, err := requirementID(ctx, env, spec)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	in["requirementIds"] = ids
	var ci controls.Input
	if err := json.Unmarshal(mustJSON(in), &ci); err != nil {
		return nil, argErr("invalid arguments: %v", err)
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var c controls.Control
	err = env.tx(ctx, func(tx pgx.Tx) error {
		s, err := spaces.GetByKey(ctx, tx, strings.TrimSpace(a.Space))
		if err != nil {
			return err
		}
		c, err = controls.As(p).Create(ctx, tx, s.ID, ci, today())
		return err
	})
	if err != nil {
		return nil, err
	}
	return env.controlAfterWrite(ctx, p, c.ID, ci.ScheduleTests)
}

func updateControl(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a controlArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	id, err := controlID(ctx, env, a.Control, a.Space)
	if err != nil {
		return nil, err
	}
	// Only what is given is sent; the server keeps the rest, so two
	// changes at the same time don't undo each other.
	in := map[string]any{}
	if err := a.apply(ctx, env, in); err != nil {
		return nil, err
	}
	for name, specs := range map[string][]string{"addRequirementIds": a.AddRequirements, "removeRequirementIds": a.RemoveRequirements} {
		ids := []string{}
		for _, spec := range specs {
			rid, err := requirementID(ctx, env, spec)
			if err != nil {
				return nil, err
			}
			ids = append(ids, rid)
		}
		if len(ids) > 0 {
			in[name] = ids
		}
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var ci controls.Input
	err = env.tx(ctx, func(tx pgx.Tx) error {
		o, err := controls.As(p).Open(ctx, tx, id)
		if err != nil {
			return err
		}
		_, ci, err = o.Patch(ctx, tx, controls.Patch(raw(in)), today())
		return err
	})
	if err != nil {
		return nil, err
	}
	return env.controlAfterWrite(ctx, p, id, ci.ScheduleTests)
}

func linkControl(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Control, Space, Kind, Item, PageID string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	id, err := controlID(ctx, env, a.Control, a.Space)
	if err != nil {
		return nil, err
	}
	if err := required("kind", a.Kind); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	err = env.tx(ctx, func(tx pgx.Tx) error {
		o, err := controls.As(p).Open(ctx, tx, id)
		if err != nil {
			return err
		}
		return o.Link(ctx, tx, a.Kind, strings.TrimSpace(a.Item), strings.TrimSpace(a.PageID))
	})
	if err != nil {
		return nil, err
	}
	return env.controlAfterWrite(ctx, p, id, false)
}

type soaRow struct {
	ID            string `json:"id"`
	Ref           string `json:"ref"`
	Title         string `json:"title"`
	Section       string `json:"section"`
	Applicable    bool   `json:"applicable"`
	Justification string `json:"justification"`
	Coverage      string `json:"coverage"`
	Controls      []struct {
		Ref    string `json:"ref"`
		Title  string `json:"title"`
		Status string `json:"status"`
	} `json:"controls"`
}

func loadSoA(ctx context.Context, env Env, space, framework string) ([]soaRow, map[string]any, error) {
	for name, v := range map[string]string{"space": space, "framework": framework} {
		if err := required(name, v); err != nil {
			return nil, nil, err
		}
	}
	var out struct {
		Rows    []soaRow       `json:"rows"`
		Summary map[string]any `json:"summary"`
	}
	path := "/spaces/" + esc(space) + "/soa?" + url.Values{"framework": {strings.TrimSpace(framework)}}.Encode()
	err := env.call(ctx, http.MethodGet, path, nil, &out)
	return out.Rows, out.Summary, err
}

func getSoA(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Space, Framework, Coverage string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	rows, sum, err := loadSoA(ctx, env, a.Space, a.Framework)
	if err != nil {
		return nil, err
	}
	list := []map[string]any{}
	for _, r := range rows {
		if a.Coverage != "" && r.Coverage != a.Coverage {
			continue
		}
		row := map[string]any{"ref": r.Ref, "title": r.Title, "section": r.Section, "applicable": r.Applicable,
			"justification": r.Justification, "coverage": r.Coverage}
		var cs []any
		for _, c := range r.Controls {
			cs = append(cs, map[string]any{"ref": c.Ref, "title": c.Title, "status": c.Status})
		}
		row["controls"] = cs
		list = append(list, prune(row))
	}
	return map[string]any{"summary": sum, "requirements": list}, nil
}

func setApplicability(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Space, Framework, Requirement, Justification string
		Applicable                                   *bool
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.Applicable == nil {
		return nil, argErr("applicable is required")
	}
	if err := required("requirement", a.Requirement); err != nil {
		return nil, err
	}
	rows, _, err := loadSoA(ctx, env, a.Space, a.Framework)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if strings.EqualFold(r.Ref, strings.TrimSpace(a.Requirement)) {
			body := map[string]any{"applicable": *a.Applicable, "justification": a.Justification}
			if err := env.call(ctx, http.MethodPut, "/spaces/"+esc(a.Space)+"/soa/"+esc(r.ID), body, nil); err != nil {
				return nil, err
			}
			return map[string]any{"updated": true, "requirement": r.Ref, "title": r.Title, "applicable": *a.Applicable}, nil
		}
	}
	return nil, argErr("requirement %s not found in framework %s", a.Requirement, a.Framework)
}

func complianceOverview(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var list any
	if err := env.read(func(db identity.DB) (err error) {
		cond, args := authz.SpaceFilter(p, "s", 0)
		list, err = controls.Overview(ctx, db, cond+" AND "+authz.ActiveSpace("s"), args)
		return err
	}); err != nil {
		return nil, err
	}
	out, err := asMap(map[string]any{"postures": list})
	if err != nil {
		return nil, err
	}
	return prune(out), nil
}

func listPendingApprovals(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var out struct {
		Approvals []map[string]any `json:"approvals"`
	}
	if err := env.call(ctx, http.MethodGet, "/approvals", nil, &out); err != nil {
		return nil, err
	}
	for _, ap := range out.Approvals {
		id, _ := ap["pageId"].(string)
		space, _ := ap["spaceKey"].(string)
		if id != "" {
			ap["url"] = env.link(pagePath(space, id))
		}
	}
	return map[string]any{"approvals": prune(out.Approvals)}, nil
}

func decidePageApproval(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		PageID  string `json:"pageId"`
		Approve *bool  `json:"approve"`
		Comment string `json:"comment"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("pageId", a.PageID); err != nil {
		return nil, err
	}
	if a.Approve == nil {
		return nil, argErr("approve is required")
	}
	action := "reject"
	if *a.Approve {
		action = "approve"
	}
	var pg struct {
		SpaceKey string `json:"spaceKey"`
		Version  int    `json:"version"`
	}
	if err := env.call(ctx, http.MethodPost, "/pages/"+esc(a.PageID)+"/draft/"+action, map[string]any{"comment": a.Comment}, &pg); err != nil {
		return nil, err
	}
	return map[string]any{"decided": action + "d", "pageId": a.PageID, "version": pg.Version, "url": env.link(pagePath(pg.SpaceKey, a.PageID))}, nil
}

func getAnnualWheel(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Year     int    `json:"year"`
		Space    string `json:"space"`
		Category string `json:"category"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	v := url.Values{}
	if a.Year != 0 {
		v.Set("year", strconv.Itoa(a.Year))
	}
	if a.Space != "" {
		v.Set("space", a.Space)
	}
	var out struct {
		Year   int              `json:"year"`
		Events []map[string]any `json:"events"`
	}
	if err := env.call(ctx, http.MethodGet, "/wheel?"+v.Encode(), nil, &out); err != nil {
		return nil, err
	}
	list := []map[string]any{}
	for _, e := range out.Events {
		if a.Category != "" && !strings.EqualFold(str2(e["category"]), a.Category) {
			continue
		}
		delete(e, "recurrenceId")
		if k := str2(e["itemKey"]); k != "" {
			e["url"] = env.link(itemPath(k))
		}
		list = append(list, e)
	}
	return map[string]any{"year": out.Year, "events": prune(list)}, nil
}

func str2(v any) string {
	s, _ := v.(string)
	return s
}

func listRecurrences(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Space string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("space", a.Space); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var list any
	if err := env.read(func(db identity.DB) error {
		s, err := spaces.As(p).Open(ctx, db, strings.TrimSpace(a.Space))
		if err != nil {
			return err
		}
		list, err = recurrences.List(ctx, db, s.ID, today())
		return err
	}); err != nil {
		return nil, err
	}
	out, err := asMap(map[string]any{"recurrences": list})
	if err != nil {
		return nil, err
	}
	if out["recurrences"] == nil {
		out["recurrences"] = []any{}
	}
	return prune(out), nil
}

func createRecurrence(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Space, Title, Description, Type, Category, Rule, StartDate, Owner, Priority string
		LeadDays                                                                    int
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	for name, v := range map[string]string{"space": a.Space, "title": a.Title, "type": a.Type, "rule": a.Rule, "startDate": a.StartDate} {
		if err := required(name, v); err != nil {
			return nil, err
		}
	}
	body := map[string]any{"title": a.Title, "description": a.Description, "type": a.Type, "category": a.Category,
		"rrule": strings.TrimPrefix(strings.TrimSpace(a.Rule), "RRULE:"), "startDate": a.StartDate, "leadDays": a.LeadDays,
		"priority": a.Priority, "active": true}
	if a.Owner != "" {
		id, err := resolveUser(ctx, env, a.Owner)
		if err != nil {
			return nil, err
		}
		body["ownerId"] = id
	}
	var out map[string]any
	if err := env.call(ctx, http.MethodPost, "/spaces/"+esc(a.Space)+"/recurrences", body, &out); err != nil {
		return nil, err
	}
	return prune(out), nil
}

// optionalUser resolves who to a user id, or nil for an empty string.
func optionalUser(ctx context.Context, env Env, who string) (any, error) {
	if strings.TrimSpace(who) == "" {
		return nil, nil
	}
	return resolveUser(ctx, env, who)
}

// withRisk opens the risk on the item with the given key as the user in
// ctx and runs f on it in a transaction.
func withRisk[T any](ctx context.Context, env Env, key string, f func(pgx.Tx, risks.Opened) (T, error)) (T, error) {
	var out T
	p, err := principal(ctx)
	if err != nil {
		return out, err
	}
	err = env.tx(ctx, func(tx pgx.Tx) error {
		o, err := risks.Open(ctx, tx, p, strings.TrimSpace(key))
		if err != nil {
			return err
		}
		out, err = f(tx, o)
		return err
	})
	return out, err
}

// controlAfterWrite runs due control tests once a change has committed and
// returns the control as the caller sees it.
func (e Env) controlAfterWrite(ctx context.Context, p auth.Principal, id string, scheduled bool) (any, error) {
	if scheduled {
		// Like the REST API, a failed run is not the tool's failure: the
		// hourly run creates the tests later.
		_ = controls.RunDueTests(ctx, e.DB, id, today())
	}
	var c controls.Control
	err := e.read(func(db identity.DB) error {
		var err error
		if c, err = controls.Get(ctx, db, id); err != nil {
			return err
		}
		list := []controls.Control{c}
		err = controls.As(p).VisibleLinks(ctx, db, list)
		c = list[0]
		return err
	})
	if err != nil {
		return nil, err
	}
	m, err := asMap(c)
	if err != nil {
		return nil, err
	}
	return controlResult(e, m), nil
}

// spaceControls lists the controls in the space with key, with links the
// caller may not see left out, and whether the caller may edit them.
func spaceControls(ctx context.Context, env Env, key string) ([]controls.Control, bool, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, false, err
	}
	var list []controls.Control
	var canEdit bool
	err = env.read(func(db identity.DB) error {
		s, err := spaces.As(p).Open(ctx, db, strings.TrimSpace(key))
		if err != nil {
			return err
		}
		canEdit = s.Require(authz.EditContent) == nil
		if list, err = controls.List(ctx, db, s.ID); err != nil {
			return err
		}
		return controls.As(p).VisibleLinks(ctx, db, list)
	})
	return list, canEdit, err
}
