# 06 Serialize consent with dispatch

## Context

A queued reply can outlive the recipient's opt-in, or a duplicate webhook can arrive after it.

## Decision

Keep explicit consent and directed interaction evidence. Use the account lock during the final policy read and provider dispatch. On tied consent timestamps, revocation wins.

## Consequences

A completed effect cannot be undone by a subsequent opt-out. A committed revocation before final dispatch prevents the effect.
