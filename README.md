# toll-calculator

A toll calculation system built from Go microservices. Simulated on-board units (OBU) send GPS
points, the distance driven by each vehicle is calculated and summed up, and an invoice can be
requested through an HTTP gateway.

```
 OBU ──websocket──▶ receiver ──Kafka──▶ calculator ──gRPC──▶ aggregator ◀──gRPC── gateway ◀──HTTP── client
                                                                 │
                                                          Prometheus / Grafana
```

| Service      | Command           | What it does                                                         |
|--------------|-------------------|----------------------------------------------------------------------|
| `obu`        | `make obu`        | simulates 20 vehicles, sends their coordinates over websocket        |
| `receiver`   | `make receiver`   | accepts websocket connections, publishes points to Kafka             |
| `calculator` | `make calculator` | consumes points, calculates distance per vehicle (haversine, km)     |
| `aggregator` | `make agg`        | sums distances per vehicle, calculates invoices (HTTP + gRPC)        |
| `gateway`    | `make gate`       | public HTTP API for invoices                                         |

All services stop gracefully on `Ctrl+C` / `SIGTERM`.

## Requirements

- Docker with the Compose plugin for the full stack
- Go 1.26+ for local development and tests
- [Buf](https://buf.build) and the Go protobuf plugins for code generation
  ```
  go install github.com/bufbuild/buf/cmd/buf@v1.75.0
  go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
  go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
  ```
  Make sure `$(go env GOPATH)/bin` is in your `PATH`.

The generated code in `gen/` is committed, so building and running the project does not need `buf`.

## Quick start

1. Build and start the full stack with `docker compose up -d --build` or `make up`.
   The `migrate` service applies the PostgreSQL migrations before the aggregator starts.
2. Run `docker compose logs --tail=30 aggregator` and find an `obuID` in an
   `aggregating distance` log entry. If there are no measurements yet, give the simulator a few
   seconds and check the log again.
3. Request the invoice from the gateway. Replace `123` with the ID from the log.

   ```bash
   curl -fsS http://localhost:6000/invoice/123
   ```

Stop the stack with `docker compose down` or `make down`.

## Infrastructure

Compose runs Kafka in KRaft mode, PostgreSQL, Kafka UI, Prometheus and Grafana alongside the Go services.

| Service    | Host address          | Notes                             |
|------------|-----------------------|-----------------------------------|
| Gateway    | http://localhost:6000 | invoice API                       |
| Kafka      | `localhost:9092`      | broker address for host clients   |
| Kafka UI   | http://localhost:8090 | topics, partitions, messages      |
| PostgreSQL | `localhost:5433`      | local development database        |
| Prometheus | http://localhost:9091 | metrics from all five Go services |
| Grafana    | http://localhost:3030 | default login `admin` / `admin`   |

Check [Prometheus Targets](http://localhost:9091/targets) for the five Go services. Each target should be
`UP` once the stack is running.

Grafana loads the Prometheus datasource and the **Aggregator** and **Toll pipeline** dashboards
from `.config/grafana/provisioning`. Open them under **Dashboards → Toll Calculator**.

## Configuration

Services read their settings from environment variables. They load a `.env` file from the working
directory if it exists. Variables already set in the environment take precedence.
For local Go processes, see `.env.example`. Compose sets the internal service addresses and
configures the aggregator to use PostgreSQL.

| Variable            | Default                   | Used by              |
|---------------------|---------------------------|----------------------|
| `KAFKA_BROKERS`     | `localhost:9092`          | receiver, calculator |
| `KAFKA_TOPIC`       | `obuData`                 | receiver, calculator |
| `OBU_WS_URL`        | `ws://127.0.0.1:30000/ws` | obu                  |
| `RECEIVER_ADDR`     | `:30000`                  | receiver             |
| `CALC_KAFKA_GROUP`  | `distance-calculator`     | calculator           |
| `AGG_HTTP_ENDPOINT` | `:4000`                   | aggregator           |
| `AGG_GRPC_ENDPOINT` | `:3001`                   | aggregator           |
| `AGG_STORE_TYPE`    | `memory`                  | aggregator           |
| `AGG_DB_DSN`        | empty                     | aggregator           |
| `AGG_GRPC_URL`      | `127.0.0.1:3001`          | calculator, gateway  |
| `GATEWAY_ADDR`      | `:6000`                   | gateway              |

The gateway also accepts `-listenAddr`, which overrides `GATEWAY_ADDR`.

## API

### Gateway (HTTP, `:6000`)

| Method | Path               | Response                                                   |
|--------|--------------------|------------------------------------------------------------|
| `GET`  | `/invoice/{obuID}` | `200` invoice, `400` invalid id, `404` no data for the OBU |

```
$ curl localhost:6000/invoice/7
{"obuID":7,"totalDistance":10,"totalAmount":31.5}
```

### Aggregator (HTTP, `:4000`)

In the Compose stack, the aggregator's HTTP and gRPC ports are internal. The gateway is the host
entry point for invoices.

| Method | Path                | Description                         |
|--------|---------------------|-------------------------------------|
| `POST` | `/aggregate`        | body `{"obuID":7,"value":10,"unix":1}` |
| `GET`  | `/invoice?obu={id}` | invoice for the OBU, `404` if none  |
| `GET`  | `/metrics`          | Prometheus metrics                  |

### Aggregator (gRPC, `:3001`)

Service `aggregator.v1.AggregatorService`, defined in `api/proto/aggregator/v1/aggregator.proto`:
`Aggregate` and `GetInvoice` (`NotFound` if there is no data for the OBU).
Server reflection is enabled. With the aggregator running on the host via `make agg`, you can call
it with [grpcurl](https://github.com/fullstorydev/grpcurl).

```
grpcurl -plaintext localhost:3001 list
grpcurl -plaintext -d '{"obu_id": 7}' localhost:3001 aggregator.v1.AggregatorService/GetInvoice
```

## Development

Run the Go tests with race detection.

```bash
go test -race ./...
```

### PostgreSQL integration test

`TestPostgresStore` uses a dedicated database named `toll_test` and skips when `TEST_DB_DSN` is unset.
Start PostgreSQL and create the test database once.

```bash
docker compose up -d --wait postgres
docker compose exec -T postgres psql -U toll -d postgres -c 'CREATE DATABASE toll_test'
```

Install Goose and make sure `$(go env GOPATH)/bin` is on your `PATH`.

```bash
go install github.com/pressly/goose/v3/cmd/goose@v3.30.0
```

Apply the migrations and run the test against `toll_test`.

```bash
test_db_dsn='postgres://toll:toll@localhost:5433/toll_test?sslmode=disable'
make migrate DB_DSN="$test_db_dsn"
TEST_DB_DSN="$test_db_dsn" go test ./internal/aggregator -run '^TestPostgresStore$' -count=1 -v
```

GitHub Actions runs `go vet`, Go tests with race detection, and Buf lint on pushes and pull requests
to `main`. A separate CI job starts PostgreSQL 17, applies the migrations, and runs
`TestPostgresStore` against `toll_test`.

### Protobuf

After changing a `.proto` file, lint it and regenerate the code into `gen/`.
```
make buf
```

### Project layout

```
cmd/<service>/main.go   entry points: config, wiring, start and graceful shutdown
internal/<service>/     business logic of each service
internal/aggregator/client/  HTTP and gRPC clients of the aggregator (used by calculator and gateway)
internal/config/        environment and .env loading
internal/httpx/         shared HTTP helpers: JSON responses, error handling, request logging
internal/types/         data types shared between services
api/proto/              protobuf definitions
gen/                    generated protobuf / gRPC code (do not edit)
go-kit-example/         separate go-kit learning sandbox, not part of the pipeline
```
