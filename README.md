Casita is a household management app I'm developing for fun and practice that me and my and my wife use. It's running self hosted on a server in my office.  

## Local development

From the repository root:

```bash
make dev        # start PostgreSQL, Kafka, Kafka Connect, and all app servers, then attach to tmux
make dev-start  # start without attaching
make dev-stop   # stop app servers; leave PostgreSQL, Kafka, Kafka Connect, and their data running
```

`make dev` uses `compose.yml` to run PostgreSQL, Kafka (`localhost:9092`),
and Kafka Connect (`localhost:8083`), and registers the Debezium connector
that publishes new rows of the API's `outbox` table to Kafka; the app servers
run on the host. See
[plans/outbox-reader-debezium-kafka.md](plans/outbox-reader-debezium-kafka.md).

## Production

Production runs on Kubernetes on the home server, not on Docker Compose. The
manifests live in the separate `homelab-infra` repository (`apps/casita/`),
and secrets are generated from Infisical by its `scripts/apply-*-secret`
helpers. Images are built by the manually triggered "Publish images" GitHub
Actions workflow and pushed to GHCR as `casita-<component>:sha-<commit>`; a
release is deployed by updating those image tags in `homelab-infra`. The
database is a CloudNativePG cluster (`casita-db`) holding the `casita` and
`notifications` databases. A Strimzi-managed Kafka cluster and Kafka Connect
(with Debezium) carry outbox messages from the API to the notification
service; the Connect image is built from `kafka-connect/` by the same workflow.

The `api`, `notifications`, `ui`, and `cloudflared` services in
`compose.yml` are left over from the previous Compose deployment and are not
used in production.
