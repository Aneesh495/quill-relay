# 05 Pin the version that was reviewed

## Context

Editing a queued draft can silently change a later publication.

## Decision

Store immutable versions and append an approval for a specific draft version. An intent pins that version, and the worker holds any superseded version.

## Consequences

An operator must approve the correction and queue it explicitly. A malformed import fails before saving policy or tightening the queue.
