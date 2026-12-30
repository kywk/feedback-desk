module airedale

go 1.27.5

require (
	agent-runtime v0.0.0
	dbcheck v0.0.0
	github.com/aws/aws-sdk-go-v2 v1.51.4
	github.com/google/uuid v1.6.0
	github.com/jackc/pgx/v5 v5.14.1
	github.com/kywk/corgi/sdks/go v0.1.0
	github.com/kywk/rudy v0.2.0
	go.opentelemetry.io/otel/trace v1.48.0
)

require (
	github.com/a2aproject/a2a-go/v2 v2.9.0 // indirect
	github.com/aws/smithy-go v1.33.1 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/coder/websocket v1.8.17 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	github.com/openai/openai-go/v3 v3.111.0 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/tidwall/gjson v1.22.3 // indirect
	github.com/tidwall/match v1.2.3 // indirect
	github.com/tidwall/pretty v1.4.0 // indirect
	github.com/tidwall/sjson v1.2.12 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace dbcheck => ../dbcheck

replace agent-runtime => ../../runtimes/agent-runtime
