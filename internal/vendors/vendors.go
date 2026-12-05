// Package vendors seeds vendor management spaces (third-party risk
// management): a vendor register with criticality, data and DORA/NIS2
// fields, assessments with questionnaires, offboarding, register pages and
// periodic reviews. The content is a mstemplates template in vendors.yaml,
// applied when a space of type "vendors" is created.
package vendors

import (
	"context"
	_ "embed"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/mstemplates"
)

// SpaceType is the space type that gets this content.
const SpaceType = "vendors"

//go:embed vendors.yaml
var source []byte

// Template returns the vendor management template.
func Template() (mstemplates.Template, error) { return mstemplates.Parse(source) }

// SeedSpace adds the vendor workflows, item types, pages and recurring
// reviews to a new vendors space that already has its default workflow and
// the task and risk types.
func SeedSpace(ctx context.Context, tx pgx.Tx, spaceID, spaceKey, userID string, today time.Time) error {
	t, err := Template()
	if err != nil {
		return err
	}
	return mstemplates.Apply(ctx, tx, t, spaceID, spaceKey, userID, today)
}
