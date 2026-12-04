# Controls and compliance

ProWiki connects three things that usually live in separate spreadsheets: the requirements you must meet
(frameworks), what you actually do about them (controls), and the proof (evidence, tests and policies).

## Frameworks

**Controls > Frameworks** lists the frameworks in use. Administrators **Install** frameworks from the
built-in library:

- ISO/IEC 27001:2022 Annex A
- ISO/IEC 27701:2019 Annex A and B
- GDPR (EU) 2016/679
- NIS2 Directive (EU) 2022/2555

Other frameworks, such as internal policies or customer requirements, can be imported as YAML or CSV.
Importing again with the same key updates the framework.

## Controls

![Controls in a space](../images/guide/controls.png)

Controls belong to a space, usually a management system. Click **New control** and fill in:

- A reference and title, such as *C-01 Offline backups tested quarterly*, and a description.
- An **owner**, a **status** (planned, in progress, implemented, not applicable) and an **effectiveness**
  rating.
- The **requirements** it meets, searched across all installed frameworks. One control can cover
  requirements in several frameworks at once.
- How often it is **tested**, when it was last tested, and where the **evidence** lives. Tick
  **schedule tests** and ProWiki creates a test task ahead of each due date, which shows in the
  [annual wheel](management-systems.md). Completing the task records the test.

Link a control to the **risks** it mitigates, to **evidence items** such as audits or test tasks, and to the
**policy pages** that describe it. Overdue tests are flagged in red; filter with **Test overdue** to find
them. **Controls** in the left menu shows controls from all spaces, and every list exports to Excel and CSV.

## Statement of Applicability

![Statement of Applicability](../images/guide/soa.png)

**Statement of Applicability** in a management system space lists every requirement of a framework with
the controls that meet it. The bar at the top shows how much of the framework is covered by implemented
controls, partially covered, or still a gap. Filter by **Gap**, **Partial**, **Covered** or **Not
applicable** to plan your work.

Every requirement starts as applicable. Untick **Applicable** and write the justification to exclude one;
the justification is part of the statement. Export to Excel or CSV when the auditor asks for it.
