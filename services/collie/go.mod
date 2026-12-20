module collie

go 1.25.0

require (
	agent-runtime v0.0.0
	dbcheck v0.0.0
	github.com/aws/aws-sdk-go-v2 v1.49.1
	github.com/coreos/go-oidc/v3 v3.17.0
	github.com/go-jose/go-jose/v4 v4.1.3
	github.com/google/uuid v1.6.0
	github.com/jackc/pgx/v5 v5.13.0
	go.opentelemetry.io/otel/trace v1.29.0
	golang.org/x/crypto v0.50.0
	golang.org/x/oauth2 v0.35.0
	golang.org/x/sys v0.43.0
)

require (
	github.com/aws/smithy-go v1.29.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	go.opentelemetry.io/otel v1.29.0 // indirect
	golang.org/x/sync v0.22.0 // indirect
	golang.org/x/text v0.41.0 // indirect
)

replace dbcheck => ../dbcheck

replace agent-runtime => ../../runtimes/agent-runtime
