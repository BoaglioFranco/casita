# Notifications

## Service authentication

`POST /notifications/subscribe` requires `Authorization: Bearer <JWT>`. The main
backend signs the JWT with HS256 using the shared `S2S_TOKEN`; it derives the user
ID from the authenticated session. The token must contain:

- `sub`: a nonzero user UUID.
- `iss`: `casita-api`.
- `aud`: `notifications` (or an audience array containing it).
- `exp`: expiration as a Unix timestamp; issue short-lived tokens, e.g. five minutes.

The service validates the signature, algorithm, issuer, audience, expiration, and
`nbf` when present, then sets the verified UUID in Gin's `user_id` context.
Identity headers or body fields do not establish identity. Invalid requests return
401 without exposing token details. `/health` and `/vapid-public-key` remain public.

Both services must load the same `S2S_TOKEN` into their environment. The notification
service refuses startup if it is missing or shorter than 32 bytes. `.env` files are
not automatically loaded by `go run`; export them or use your development runner.
The main backend forwards subscription requests with the authenticated user's UUID.
It also resolves immediate list-change recipients by canonical user ID.

## Configuration

The API and this service share `S2S_TOKEN`, but use separate databases
(`casita` and `notifications`) on the same PostgreSQL instance, and listen on
different ports (API: 2345, notifications: 2346). Only this service needs the
VAPID keypair; the API fetches the public key from it over HTTP.

Set `VAPID_SUBSCRIBER` to an operator contact email (without `mailto:`) or an
HTTPS contact URL. The service requires this value at startup and includes it
in VAPID claims sent to push providers. Keep the actual contact out of the
repository.

**Local development:** `make dev` loads `api/.env` and `notifications/.env`
(both gitignored). Before the first startup, create the database with
`make -C notifications db-create` after PostgreSQL is running; this uses the
Compose PostgreSQL container.

**Production** runs on Kubernetes; the manifests live in the separate
`homelab-infra` repository (`apps/casita/`). Environment variables come from the
`notifications-config` and `api-config` Secrets, generated from Infisical by
`scripts/apply-notifications-secret` and `scripts/apply-api-secret` there.
The database is the CloudNativePG cluster `casita-db`; connections use its
`casita-db-rw` Service (`casita-db-rw:5432/notifications?sslmode=require`), and
the API's `NOTIFICATIONS_SERVICE_URL` is
`http://notifications:2346`, the in-cluster `notifications` Service. That
Service is `ClusterIP`, so the port is not reachable from outside the cluster.

## Database migrations

Use the existing PostgreSQL container, with a separate `notifications` database.
Run from this directory, after starting PostgreSQL from the repository root with
`docker compose up -d --wait postgres`:

```bash
make db-create  # once, to create the database
make db-up     # optional: startup also applies pending migrations
```

Both services apply embedded SQL with golang-migrate before serving HTTP. Each
database has its own `schema_migrations` version table. Repeated startup is safe;
PostgreSQL advisory locks coordinate concurrent migration runners. A failed or
dirty migration prevents startup. Startup never rolls back or forces a version.

Set `DATABASE_URL` when starting the service. It must point to the existing
notifications database, not the main backend database. From the host, use the
published PostgreSQL port (`localhost:5432`); from another Compose container,
use `postgres:5432`. The Make targets have a local development URL that can be
overridden with `DATABASE_URL`. No local `psql` or migrate CLI is required.

`db-create` uses the PostgreSQL container's admin user. The service's startup
credentials need DDL permissions in its own database because it runs migrations.

`make db-down` explicitly rolls back all migrations and deletes subscription data.
For shared deployment/baseline instructions, see [database-migrations.md](../docs/database-migrations.md).
