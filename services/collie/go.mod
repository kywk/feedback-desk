module collie

go 1.27.5

require (
	agent-runtime v0.0.0
	collie-contracts/routing v0.0.0
	dbcheck v0.0.0
	github.com/aws/aws-sdk-go-v2 v1.51.1
	github.com/coreos/go-oidc/v3 v3.22.0
	github.com/go-jose/go-jose/v4 v4.1.9
	github.com/google/uuid v1.6.0
	github.com/jackc/pgx/v5 v5.13.0
	github.com/whippet/corgi/sdks/go v0.0.0-20261222080142-872434964e2e
	go.opentelemetry.io/otel/trace v1.48.0
	golang.org/x/crypto v0.62.0
	golang.org/x/oauth2 v0.38.0
	golang.org/x/sys v0.51.0
)

require (
	github.com/aws/smithy-go v1.31.2 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace dbcheck => ../dbcheck

replace agent-runtime => ../../runtimes/agent-runtime

replace collie-contracts/routing => ../../contracts/agents/routing

replace github.com/whippet/corgi/sdks/go => ../../contracts/agents/corgi/sdks/go
