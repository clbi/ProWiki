package polls

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/pages"
)

// SeedSpace gives a new poll space its start page.
func SeedSpace(ctx context.Context, tx pgx.Tx, spaceID, spaceKey, userID string) error {
	_, err := pages.Create(ctx, tx, spaceID, userID, pages.New{Title: "Polls", Body: pages.DocFromMarkdown(
		"This space holds our polls: live votes in meetings and workshops, and surveys people answer when it suits them.\n\n"+
			"## Run a poll\n"+
			"- Create a poll under Polls and add questions: choose between options, rate options, score risks or free text.\n"+
			"- Start it and open Present on the shared screen. Participants scan the QR code or type the code on their phone.\n"+
			"- Votes stay hidden until you show the results, so nobody is steered by the others. Reopen voting after the discussion if people changed their mind.\n\n"+
			"## Score risks together\n"+
			"- Add risks from the risk register as questions. Everyone places each risk on the risk matrix.\n"+
			"- Show the results, talk about the differences, then save the agreed score to the risk.\n", spaceKey)})
	return err
}
