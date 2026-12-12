# Guardian

Gateway service for the Slotty platform.

## Stack

Go · Go modules · Docker · Docker Compose · NGINX

## Development requirements

- Docker Engine
- Docker Compose plugin

For local Go development

- Go 1.27.2 or later (as declared in `go.mod`)
- Make for the shortcut commands below

## Quick start

Clone the repository and enter its directory:

```sh
git clone https://github.com/hqdumbcoders/guardian.git
cd guardian
```

Create a local environment file from the example:

```sh
cp example.env .env
```

Start the application and NGINX:

```sh
docker compose up --build -d
```

Guardian will be available through NGINX on port `80`.

Check application health:

```sh
curl -i -X GET http://localhost/health
```

A successful response returns `HTTP 200 OK`.

Check container status:

```sh
docker compose ps
```

Guardian should have the `healthy` status.

Stop the application:

```sh
docker compose down
```

To view application logs:

```sh
docker compose logs -f
```

## Configuration

Set the required environment variables before starting Guardian.

- `ERDTREE_URL` is the URL of the Erdtree Core service.
- `GLADOS_URL` is the URL of the Glados Identity service.
- `ACCESS_TOKEN_SECRET` is the shared secret Guardian uses to verify HS256 access
  tokens.

The `.env` file is used for local configuration 
and must not be committed to the repository. 
Use `example.env` as a template

Guardian uses a fixed 5-second timeout for upstream response headers. The timer
starts after Guardian finishes sending the request, including its body.

## Authentication

These endpoints are available without an access token.

- `POST /api/v1/users`
- `POST /api/v1/auth/login`
- `POST /api/v1/auth/refresh`

All other proxied routes require `Authorization: Bearer <access-token>`. Guardian
verifies the HS256 signature, requires a valid `exp`, and checks that `type` is
`access`, `sub` is a UUID, and `role` is `master` or `client`. Missing or invalid
access tokens receive `401 Unauthorized` before the request is forwarded.

Guardian removes client-supplied `X-User-Id` and `X-User-Role` headers before
proxying. For authenticated requests, it sets them from the verified `sub` and
`role` claims.

GLADOS issues access tokens with an eight-minute lifetime.
`POST /api/v1/auth/logout` requires a valid access token. GLADOS revokes the
refresh token on logout. Guardian accepts issued access tokens until their `exp`,
including after logout.

## Authorization

Guardian applies the following role rules to ERDTREE routes after access-token
verification, using the role from the verified JWT.

| Method | Endpoint | Allowed roles |
| --- | --- | --- |
| POST | `/api/v1/products` | `master` |
| GET | `/api/v1/products` | `master`, `client` |
| GET | `/api/v1/products/{id}` | `master`, `client` |
| PUT | `/api/v1/products/{id}` | `master` |
| PATCH | `/api/v1/products/{id}` | `master` |
| DELETE | `/api/v1/products/{id}` | `master` |
| POST | `/api/v1/slots` | `master` |
| GET | `/api/v1/slots` | `master`, `client` |
| GET | `/api/v1/slots/{slot_id}` | `master`, `client` |
| PATCH | `/api/v1/slots/{slot_id}` | `master` |
| DELETE | `/api/v1/slots/{slot_id}` | `master` |
| POST | `/api/v1/bookings` | `client` |
| GET | `/api/v1/bookings/{id}` | `client` |
| DELETE | `/api/v1/bookings/{id}` | `master`, `client` |

For protected routes, access checks return the following statuses with an empty
response body. The request ends at Guardian before an upstream call.

- `401 Unauthorized` when the access token is missing or invalid.
- `403 Forbidden` when the access token is valid and its role lacks permission
  for the requested operation.

ERDTREE is responsible for checking business permissions and resource ownership
using the verified user identity forwarded by Guardian.

## Error responses

These examples use NGINX on port `80` as in the quick start. If you run Guardian
with `make run`, use `http://localhost:8000` instead.

```sh
# Unknown route returns 404 Not Found.
curl -i http://localhost/api/v1/unknown

# Unsupported method on a known route returns 405 Method Not Allowed.
curl -i -X POST http://localhost/api/v1/products/42
```

The `405` response includes an `Allow` header listing the supported methods for
that path.

To reproduce upstream failures, send this request with `ERDTREE_URL` pointing
to a test upstream.

```sh
curl -i http://localhost/api/v1/products/42
```

- `502 Bad Gateway` if the test upstream refuses the connection.
- `504 Gateway Timeout` if the test upstream takes longer than 5 seconds to send
  its response headers.

Guardian returns an empty response body for both upstream errors.

## Development 

When running Guardian locally, load the 
required environment variables from .env 
before executing make run. Docker Compose 
loads the variables from .env for container 
configuration.

Run from the repository root:

```sh
make init  # Download dependencies declared in go.mod
make run   # Run the Go application locally
```

The module is already initialized; you do not need to run `go mod init` again.
There are currently no external dependencies to download.

Without Make:

```sh
go mod download
go run ./cmd/guardian
```

Set `ERDTREE_URL`, `GLADOS_URL`, and `ACCESS_TOKEN_SECRET` before running Guardian
locally.

## Development commands

```sh
make build  # Build bin/guardian
make fmt    # Format Go source files
make test   # Run all package tests
make vet    # Run Go's static checks
make check  # Run tests and static checks
```

Tests have not been added yet. A successful `make test` currently confirms that
packages compile, but does not verify application behavior.

## Dependencies and code

```sh
go get <module-path>  # Add or update a dependency
go mod tidy          # Reconcile dependencies with source imports
```

Commit `go.mod` and, when generated, `go.sum` with dependency changes.

## Project structure 

```text
cmd/guardian/main.go       Executable entry point and startup
internal/auth/             Authentication package placeholder
internal/config/           Application configuration       
internal/proxy/            Proxy package placeholder
nginx/nginx.conf           NGINX configuration
Dockerfile                 Multi-stage Docker build
docker-compose.yml         Application and NGINX services
example.env                Environment variables template
```

The current module path is `hqdumbcoders/guardian`. Imports of packages in this
module use that prefix. `internal/` keeps these packages private to the project.

Agent development instructions are in `AGENTS.md`.
