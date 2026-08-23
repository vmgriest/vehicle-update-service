# OTA Campaign API

A REST API for managing over-the-air software update campaigns for vehicles.
Go + PostgreSQL.

> **Status: complete.** All five endpoints are implemented, with 17 tests
> covering the success and error cases. Assumptions, known gaps, and next steps
> are at the bottom of this file.

## Requirements

- Go 1.26+
- Docker Desktop (or any Docker with Compose v2)

## Setup

```bash
# 1. Create your local settings file and pick a password.
cp .env.example .env
#    Open .env and replace `change-me` with any password.

# 2. Start PostgreSQL.
docker compose up -d --wait

# 3. Load the 25 vehicles. Safe to run as many times as you like.
go run ./app seed
```

There is no migration step: the app creates its own tables from
[app/schema.sql](app/schema.sql) every time it starts.

## Run

```bash
go run ./app
# listening on http://localhost:8080
```

## Test

```bash
go test ./...          # everything (needs Postgres running)
go test ./... -short   # unit tests only, no database
```

The integration tests run against a real PostgreSQL rather than a mock, because
most of the behaviour worth testing lives in SQL. They use a separate
`ota_test` database, created automatically the first time the container starts,
and refuse to run at all if it is configured to be the same database as your
development one.

Each test clears campaign data first, so tests are independent and the order
they run in does not matter.

## Example requests

`jq` is only used to pretty-print the output; drop the `| jq` if you do not
have it installed.

```bash
# List vehicles
curl -s localhost:8080/vehicles | jq

# Create a campaign targeting a feature code shared by all four F150s
curl -s -X POST localhost:8080/campaigns \
  -H 'Content-Type: application/json' \
  -d '{
        "id": "campaign-1",
        "name": "Summer software update",
        "target_version": "4.3.0",
        "target_feature_codes": ["B7STG"]
      }' | jq
# 201 Created, with all four F150 VINs in vehicle_vins

# Get one campaign
curl -s localhost:8080/campaigns/campaign-1 | jq

# List campaigns
curl -s localhost:8080/campaigns | jq

# Add a vehicle by hand (it does not need to match the target codes)
curl -s -X POST localhost:8080/campaigns/campaign-1/vehicles \
  -H 'Content-Type: application/json' \
  -d '{"vin": "1FMCU9G68MUA23456"}' | jq

# A well-formed code that is on no vehicle -> 400, and no campaign is created
curl -s -i -X POST localhost:8080/campaigns \
  -H 'Content-Type: application/json' \
  -d '{"id":"bad","name":"x","target_version":"1.0","target_feature_codes":["ZZZZ9"]}'

# A malformed code (no digit) -> 400, with a message saying why
curl -s -i -X POST localhost:8080/campaigns \
  -H 'Content-Type: application/json' \
  -d '{"id":"bad","name":"x","target_version":"1.0","target_feature_codes":["ZZZZZ"]}'
```

## Endpoints

| Method | Endpoint | Behaviour |
|---|---|---|
| `GET` | `/vehicles` | List all vehicles with their feature codes |
| `GET` | `/campaigns` | List all campaigns |
| `GET` | `/campaigns/{id}` | Get one campaign |
| `POST` | `/campaigns` | Create a campaign, assigning vehicles by feature code |
| `POST` | `/campaigns/{id}/vehicles` | Add one vehicle to a campaign |
| `GET` | `/healthz` | Liveness check |

Full contract: [openapi.yaml](openapi.yaml).

### Status codes

| Code | When |
|---|---|
| `200` | Successful read, or vehicle added |
| `201` | Campaign created |
| `400` | Missing/empty `id`, `name`, or `target_version`; malformed or unknown feature code; malformed JSON |
| `404` | Campaign or vehicle does not exist |
| `409` | Campaign id already exists |
| `500` | Unexpected server error |

## Project layout

All the Go code is one package in `app/`. Each file has one job:

```
app/
  main.go        startup: config, database connection, routes
  models.go      the structs that go in and out as JSON
  store.go       every SQL query
  handlers.go    the five HTTP endpoints
  validate.go    input rules (feature codes, required fields)
  seed.go        loads data/vehicles.json
  schema.sql     the tables, applied automatically at startup

data/vehicles.json    seed data (this path is set by the assignment)
docker-compose.yml    PostgreSQL
create-test-db.sh     creates the test database on first container boot
openapi.yaml          API contract
```

`app/` is the only folder holding Go code, so `go run ./app` runs the server and
`go run ./app seed` loads the data. Both are run from the repository root.

The request path is `handlers.go` → `store.go` → PostgreSQL. Handlers never
write SQL; the store never touches HTTP.

## The database

```mermaid
erDiagram
    VEHICLES ||--o{ VEHICLE_FEATURE_CODES : has
    FEATURE_CODES ||--o{ VEHICLE_FEATURE_CODES : "installed on"
    CAMPAIGNS ||--o{ CAMPAIGN_TARGET_FEATURE_CODES : targets
    FEATURE_CODES ||--o{ CAMPAIGN_TARGET_FEATURE_CODES : "targeted by"
    CAMPAIGNS ||--o{ CAMPAIGN_VEHICLES : assigns
    VEHICLES ||--o{ CAMPAIGN_VEHICLES : "assigned to"

    VEHICLES {
        text vin PK
        text model
        text software_version
    }
    FEATURE_CODES {
        text code PK "CHECK: 5 chars, A-Z and 0-9, one of each"
    }
    VEHICLE_FEATURE_CODES {
        text vin PK,FK
        text code PK,FK
    }
    CAMPAIGNS {
        text id PK
        text name
        text target_version
        text status "DRAFT | ACTIVE"
        timestamptz created_at
    }
    CAMPAIGN_TARGET_FEATURE_CODES {
        text campaign_id PK,FK
        text code PK,FK
    }
    CAMPAIGN_VEHICLES {
        text campaign_id PK,FK
        text vin PK,FK
    }
```

**Why feature codes are their own table, not a `text[]` column.** An array would
be one fewer table, but three things get harder. The "must exist on a vehicle"
rule stops being a foreign key and becomes application code. The five-character
format rule can no longer be a `CHECK`. And "which vehicles have this code?"
becomes a scan instead of an indexed lookup.

**Why every join table's primary key is the pair of foreign keys.** Three of the
assignment's requirements — no duplicate target-code records, no duplicate
assignments, and never adding the same vehicle twice — are all the same rule:
this pair is unique. As a primary key plus `ON CONFLICT DO NOTHING`, the
database enforces it, and it stays correct even if two requests arrive at the
same moment. Checking "does this row exist?" first would be slower and could
still double-insert under concurrency.

## Configuration

All settings come from the environment. `.env` is git-ignored and holds the only
copy of the password; `.env.example` is committed and contains no real secret.
`docker-compose.yml` and the app read the same `POSTGRES_*` variables, so the
password is written in exactly one place.

| Variable | Default | Purpose |
|---|---|---|
| `POSTGRES_USER` | `ota` | Database user |
| `POSTGRES_PASSWORD` | — | **Required.** No default, deliberately |
| `POSTGRES_DB` | `ota` | Database name |
| `POSTGRES_PORT` | `5433` | Host port, avoiding a clash with a local 5432 |
| `DB_HOST` | `localhost` | Host the app connects to |
| `DB_SSLMODE` | `disable` | `require` outside local development |
| `TEST_DB_NAME` | `ota_test` | Database the tests may wipe |
| `DATABASE_URL` | unset | Full connection string; overrides everything above |
| `HTTP_PORT` | `8080` | API port |
| `SEED_FILE` | `data/vehicles.json` | Seed data path |

## Useful commands

```bash
docker compose up -d --wait   # start Postgres
docker compose down           # stop it, keeping data
docker compose down -v        # stop it and delete all data

go run ./app                  # start the API
go run ./app seed             # load the vehicles
go test ./...                 # run the tests
gofmt -s -w . && go vet ./...  # format and check
```

## Notes

**Time spent:** 4 hours and 35 minutes

**Assumptions**

- Campaign `id` is supplied by the client, so a repeated id is a `409 Conflict`
  rather than an overwrite.
- Adding a vehicle that is already in the campaign is a success, not an error.
  The requirement is that it must not be duplicated, and the caller's intent —
  "this vehicle should be in this campaign" — is already true.
- Feature codes are checked for format *and* for existing on some vehicle, but
  the API never creates new ones. They enter only through seeding.
- VIN format is not validated beyond being non-empty; the spec does not ask for
  it, and a strict 17-character rule would reject test data.

**Known gaps**

These are deliberate, not oversights:

- **No authentication.** The assignment says it is not expected.
- **No pagination.** There are 25 vehicles, so `GET /vehicles` and
  `GET /campaigns` return everything. At real scale both would need a cursor.
- **No migration tool.** `app/schema.sql` uses `CREATE TABLE IF NOT EXISTS` and
  is applied at startup, which is enough for a project this size. The cost is
  that it cannot alter a table that already exists, so **changing the schema
  means `docker compose down -v` and re-seeding**. A service that had to change
  a live schema without downtime would need versioned migrations.
- **No campaign rollout mechanics.** No download tracking, staged rollout, or
  vehicle-side state -- the assignment scopes to managing campaigns.
- **No linting or CI.** Skipped by choice; easy to add later.
- **Campaign status is stored but never changes.** Every campaign is `DRAFT`;
  there is no endpoint to activate one.
- **Feature codes cannot be created through the API.** They arrive only through
  seeding, which is exactly what makes "unknown code" a meaningful error.
- **`GET /campaigns` has no filtering or sorting options.** Results come back
  oldest-first.

**Next steps**

In the order I would do them:

1. **The remaining optional improvements** -- `PATCH` and `DELETE
   /campaigns/{id}`, `DELETE /campaigns/{id}/vehicles/{vin}`, and an endpoint
   to move a campaign from `DRAFT` to `ACTIVE`. Delete is nearly free because
   the foreign keys already cascade.
2. **Pagination** on the two list endpoints, before the vehicle count grows.
3. **Versioned migrations**, if the schema ever has to change on a database
   that cannot be dropped.
4. **Authentication**, since campaigns push software to real vehicles and the
   write endpoints have none.
5. **CI**, running `go test ./...` against a Postgres service container on
   every push.
