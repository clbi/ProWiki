package pages

import "encoding/json"

// Small builders for template documents (TipTap JSON).
type tnode = map[string]any

func text(s string) tnode { return tnode{"type": "text", "text": s} }

func bold(s string) tnode {
	return tnode{"type": "text", "text": s, "marks": []tnode{{"type": "bold"}}}
}

func heading(level int, s string) tnode {
	return tnode{"type": "heading", "attrs": tnode{"level": level}, "content": []tnode{text(s)}}
}

func para(parts ...tnode) tnode {
	if len(parts) == 0 {
		return tnode{"type": "paragraph"}
	}
	return tnode{"type": "paragraph", "content": parts}
}

func bullets(items ...string) tnode {
	list := make([]tnode, len(items))
	for i, s := range items {
		list[i] = tnode{"type": "listItem", "content": []tnode{para(text(s))}}
	}
	return tnode{"type": "bulletList", "content": list}
}

func tasks(items ...string) tnode {
	list := make([]tnode, len(items))
	for i, s := range items {
		list[i] = tnode{"type": "taskItem", "attrs": tnode{"checked": false}, "content": []tnode{para(text(s))}}
	}
	return tnode{"type": "taskList", "content": list}
}

func table(header []string, rows ...[]string) tnode {
	row := func(cells []string, kind string) tnode {
		c := make([]tnode, len(cells))
		for i, s := range cells {
			var content []tnode
			if s != "" {
				content = []tnode{text(s)}
			}
			c[i] = tnode{"type": kind, "content": []tnode{{"type": "paragraph", "content": content}}}
		}
		return tnode{"type": "tableRow", "content": c}
	}
	all := []tnode{row(header, "tableHeader")}
	for _, r := range rows {
		all = append(all, row(r, "tableCell"))
	}
	return tnode{"type": "table", "content": all}
}

func tdoc(content ...tnode) json.RawMessage {
	b, _ := json.Marshal(tnode{"type": "doc", "content": content})
	return b
}

func months(n int) *int { return &n }

// builtinTemplates ship with ProWiki. Their ids start with "builtin-".
func builtinTemplates() []Template {
	t := func(id, name, desc, title string, props TemplateProperties, body json.RawMessage) Template {
		if props.Custom == nil {
			props.Custom = map[string]string{}
		}
		return Template{ID: "builtin-" + id, Scope: "builtin", Name: name, Description: desc, Title: title, Body: body, Properties: props}
	}
	return []Template{
		t("policy", "Policy", "A governing policy with scope, roles and review cycle.", "Policy: ",
			TemplateProperties{Status: "draft", Classification: "internal", ReviewIntervalMonths: months(12)},
			tdoc(
				heading(2, "Purpose"), para(text("Why this policy exists and what it protects.")),
				heading(2, "Scope"), para(text("Who and what the policy applies to.")),
				heading(2, "Policy statements"), bullets("Statement 1", "Statement 2"),
				heading(2, "Roles and responsibilities"), table([]string{"Role", "Responsibility"}, []string{"Policy owner", "Keeps the policy current and reviews it yearly"}, []string{"", ""}),
				heading(2, "Exceptions"), para(text("How to request an exception and who approves it.")),
				heading(2, "Related documents"), bullets("Standard or procedure"),
			)),
		t("procedure", "Procedure", "Step-by-step instructions with inputs, outputs and records.", "Procedure: ",
			TemplateProperties{Status: "draft", Classification: "internal", ReviewIntervalMonths: months(12)},
			tdoc(
				heading(2, "Purpose"), para(),
				heading(2, "Trigger"), para(text("When this procedure is performed.")),
				heading(2, "Steps"), tnode{"type": "orderedList", "content": []tnode{
					{"type": "listItem", "content": []tnode{para(text("First step"))}},
					{"type": "listItem", "content": []tnode{para(text("Second step"))}},
				}},
				heading(2, "Records"), para(text("What evidence is kept and where.")),
			)),
		t("spec", "Product spec", "Problem, goals, scope and open questions for a feature.", "Spec: ",
			TemplateProperties{Status: "draft", Classification: "internal"},
			tdoc(
				heading(2, "Problem"), para(text("What problem are we solving, and for whom?")),
				heading(2, "Goals and success metrics"), bullets("Goal"),
				heading(2, "Non-goals"), bullets("Out of scope"),
				heading(2, "Solution"), para(),
				heading(2, "Privacy and security"), para(text("Personal data processed, risks and controls. Link a DPIA if needed.")),
				heading(2, "Open questions"), tasks("Question"),
			)),
		t("adr", "Architecture decision record", "Context, decision and consequences of a technical choice.", "ADR: ",
			TemplateProperties{Status: "draft", Classification: "internal"},
			tdoc(
				para(bold("Date: "), text("{{date}}"), text("  "), bold("Deciders: "), text("{{user}}")),
				heading(2, "Context"), para(),
				heading(2, "Decision"), para(),
				heading(2, "Alternatives considered"), bullets("Alternative"),
				heading(2, "Consequences"), para(),
			)),
		t("meeting", "Meeting notes", "Attendees, agenda, decisions and action items.", "Meeting {{date}}",
			TemplateProperties{Classification: "internal"},
			tdoc(
				para(bold("Date: "), text("{{date}}")),
				para(bold("Attendees: "), text("{{user}}")),
				heading(2, "Agenda"), bullets("Topic"),
				heading(2, "Notes"), para(),
				heading(2, "Decisions"), bullets("Decision"),
				heading(2, "Action items"), tasks("Action, owner, due date"),
			)),
		t("management-review", "Management review", "ISO management review inputs and outputs (ISO 27001 9.3, ISO 27701).", "Management review {{date}}",
			TemplateProperties{Status: "draft", Classification: "confidential"},
			tdoc(
				para(bold("Date: "), text("{{date}}"), text("  "), bold("Space: "), text("{{space}}")),
				heading(2, "Inputs"),
				table([]string{"Input", "Summary"},
					[]string{"Status of actions from previous reviews", ""},
					[]string{"Changes in external and internal issues", ""},
					[]string{"Changes in needs and expectations of interested parties", ""},
					[]string{"Nonconformities and corrective actions", ""},
					[]string{"Monitoring and measurement results", ""},
					[]string{"Audit results", ""},
					[]string{"Fulfilment of objectives", ""},
					[]string{"Risk assessment and treatment status", ""},
					[]string{"Opportunities for continual improvement", ""},
				),
				heading(2, "Decisions and outputs"), bullets("Improvement opportunities", "Changes to the management system", "Resource needs"),
				heading(2, "Action items"), tasks("Action, owner, due date"),
			)),
	}
}
