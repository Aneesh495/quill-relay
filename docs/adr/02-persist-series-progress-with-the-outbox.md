# 02 Persist series progress with the outbox

## Context

The process can stop between planning a slot and making it visible to the worker.

## Decision

Advance the cursor in the transaction that inserts deterministic slot IDs. A series pins one draft version. Limit replay to its configured catch-up count and bound the historical scan.

## Consequences

Restart cannot create a second intent for the same slot. Series reuse still passes ordinary duplicate and freshness checks.
