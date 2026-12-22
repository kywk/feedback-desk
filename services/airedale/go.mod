module airedale

go 1.27.5

require (
	dbcheck v0.0.0
	github.com/aws/aws-sdk-go-v2 v1.51.1
	github.com/jackc/pgx/v5 v5.13.0
	go.opentelemetry.io/otel/trace v1.48.0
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
