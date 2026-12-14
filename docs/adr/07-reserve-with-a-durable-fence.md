# 07 Reserve with a durable fence

## Context

The worker can stop after a provider accepts a request and before local confirmation.

## Decision

Commit the reservation before invoking the provider. A fence restricts the original claimant. A later worker reconciles unknown work against a provider receipt before it can requeue.

## Consequences

Reconciliation can advance under a pause. A stale claimant lacks permission to execute after the fence changes.
