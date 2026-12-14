# 08 Treat ambiguous delivery as its own state

## Context

A timeout can happen before or after an external effect.

## Decision

Keep unknown sends in a separate state. Sandbox receipts use an independent committed transaction. A confirmed absence permits retry only because the sandbox lookup is authoritative.

## Consequences

This recovery guarantee applies to the simulator. A live integration would need a provider-supported reconciliation procedure for its unknown sends.
