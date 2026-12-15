# Data contracts

The studio and CLI use the same Go and PostgreSQL domain logic. The operator-facing REST handlers are in [server.go](../internal/web/server.go). Schema version 2 is applied transactionally under an advisory lock. Preview 1 databases upgrade in place. Provider-call records begin after the upgrade. Use a dedicated database. [Database schema](../internal/quill/schema.sql)

| Record | Identity | Updates |
| --- | --- | --- |
| Account policy | Account and revision | Compare-and-swap with explicit schema version. Prior policies remain in the timeline. |
| Source snapshot | Account and SHA-256 content digest | First observation persists. Capture time is kept in the record and excluded from the source identity. |
| Draft | Account, draft ID and version | A new edit inserts the next version. Approvals identify the exact version and reviewer. |
| Interaction | Account and interaction ID | Exact duplicate delivery is idempotent. The same ID with different input is rejected. |
| Consent | Account and actor | Later observations win. A revocation wins at the same timestamp. |
| Scheduled intent | Account and action ID | Queued actions can be cancelled or moved. The delivery key survives rescheduling. |
| Provider receipt | Delivery key | Immutable sandbox acceptance row committed independently of the outbox. |
| Sandbox provider call | Provider-side sequence | Recorded per call, with rate limit or acceptance outcome. Repeated calls remain visible when the receipt key deduplicates acceptance. |
| Series edition | Account and series ID | An edition swap checks the expected draft version, preserves the cursor and leaves materialized actions pinned. |
| Timeline event | Sequence | Append-only with typed details. Decision records include policy revision, ruleset, draft hash, facts and outcome. |

The calendar returns `(after, through]` and reports the source wall time with its offset. The scheduler uses the first fold instant and drops missing wall times. Quiet hours are start-inclusive and end-exclusive. Caps apply to local civil dates. Manually queued actions are evaluated at dispatch time, including after a 429. The content-mix report counts queued evergreen, alert and series intents in the same seven-day window. Its target percentages come from the current policy. [Calendar implementation](../internal/quill/calendar.go)

Action states are `queued`, `unknown`, `sent`, `held`, and `cancelled`. Holds are review decisions. A corrected draft or renewed authority can be queued using a new intent ID. The UI reports up to 300 action records and pages timeline events separately. [Outbox implementation](../internal/quill/outbox.go)

The HTTP API returns an operation result or a `code` and `message`. Validation errors return HTTP 400, missing records 404 and revision conflicts 409. The loopback server enforces request-size and time limits. Only local operators with machine access should use it.
