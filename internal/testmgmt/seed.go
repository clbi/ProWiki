package testmgmt

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/pages"
)

// SeedSpace gives a new test management space its start page.
func SeedSpace(ctx context.Context, tx pgx.Tx, spaceID, spaceKey, userID string) error {
	md := func(s string) []byte { return pages.DocFromMarkdown(s, spaceKey) }
	_, err := pages.Create(ctx, tx, spaceID, userID, pages.New{Title: "Test management", Body: md(
		"This space holds our test cases and the test cycles that run them.\n\n" +
			"## How to use this space\n" +
			"- Write test cases under Tests: an objective, a precondition and steps, each with an action, test data and the expected result. Put them in folders such as Login/SSO.\n" +
			"- Link each test case to the story or requirement it tests with \"tests\". The story then shows its test coverage and latest results.\n" +
			"- A test case goes Draft, In review and Approved. Deprecated cases keep their history but are no longer run.\n" +
			"- Plan a test run as a test cycle (for a release, sprint or environment) and add the test cases to it. Group cycles for a release under a test plan.\n" +
			"- Execute a test case in the cycle step by step: pass, fail or block each step and note the actual result. The result of the test follows from its steps.\n" +
			"- Raise a bug from a failed test, or link an existing one. The bug gets the failed steps.\n" +
			"- The Traceability view shows which stories are tested and how their tests went.\n\n" +
			"## Open test cycles\n" +
			"[[items type = test-cycle AND statusCategory != done]]\n")})
	return err
}
