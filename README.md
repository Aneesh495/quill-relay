# Quill Relay

Quill Relay is an editorial studio for planning posts, tracking source evidence, and reviewing consent before an outbound action. The PostgreSQL outbox keeps the uncertain interval between provider acceptance and local confirmation visible.

The current slice runs a virtual week with synthetic inputs. Live X mutations are unavailable. The sandbox records its simulated provider receipts independently from the scheduler.

## Run the sandbox

Install Go 1.25.6 and PostgreSQL 17, with `initdb`, `pg_ctl` and `createdb` on PATH.

```sh
go build -o bin/quill ./cmd/quill
scripts/local-db bin/quill demo
```

The run queues a sourced alert, a trend, and a consent-bound reply. It revokes the reply's consent after the worker reserves it, loses the alert acknowledgement, and reconciles the alert from the sandbox receipt. The command returns the exact policy decisions and provider result.
