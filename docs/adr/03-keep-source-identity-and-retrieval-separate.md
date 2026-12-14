# 03 Keep source identity and retrieval separate

## Context

Repeated collection may produce the same source story, and different feeds may report it.

## Decision

Digest the item ID scope, exact content, URL, publication time, topic, provenance kind and license. Exclude the capture clock from identity. Preserve the first capture for identical evidence.

## Consequences

A correction becomes a new snapshot. A captured item remains auditable after the allowlist changes.
