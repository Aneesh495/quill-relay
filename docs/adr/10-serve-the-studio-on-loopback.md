# 10 Serve the studio on loopback

## Context

The preview has an operator identity in receipts and relies on the local workstation boundary.

## Decision

Bind 127.0.0.1, check the expected host and request origin, require structured JSON mutations, and render captured text as DOM text.

## Consequences

The studio is single-operator local software. Remote or multi-user operation needs an authentication boundary and operator identity tied to authorization.
