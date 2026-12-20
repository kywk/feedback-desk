// Overlay this new package into the archived R3 module. It only exposes the
// ordinary bootstrap and HTTP handler to the QA process.
package crossqa

import (
	"airedale/internal/api"
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Fixture struct {
	Handler       http.Handler
	Workspace     string
	ServiceMember string
}

func New(ctx context.Context, pool *pgxpool.Pool, adminPassword, reporterPassword string) (Fixture, error) {
	setup := api.Setup{
		Organization: "Cross QA",
		Project:      "Cross QA",
		Slug:         "cross-qa",
		KeyPrefix:    "QA",
		Admin:        api.Account{Login: "qa-admin", DisplayName: "QA Admin", Password: adminPassword},
		Members: []api.Account{
			{Login: "qa-reporter", DisplayName: "QA Reporter", Password: reporterPassword},
			{DisplayName: "QA Service", Service: true},
		},
	}
	result, err := api.Bootstrap(ctx, pool, setup)
	if err != nil {
		return Fixture{}, err
	}
	handler, err := api.New(ctx, pool)
	if err != nil {
		return Fixture{}, err
	}
	return Fixture{
		Handler:       handler,
		Workspace:     result["workspaceId"].(string),
		ServiceMember: result["memberIds"].([]string)[2],
	}, nil
}
