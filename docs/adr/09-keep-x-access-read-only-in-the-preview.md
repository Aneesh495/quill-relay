# 09 Keep X access read-only in the preview

## Context

Available scopes and account tier differ by authorized app. A successful identity read does not establish access to post.

## Decision

Bind the OAuth user token to the expected account using X identity lookup. Make search optional and record status and rate headers. The preview exposes no X mutation transport.

## Consequences

Live account access and approvals are separate acceptance work. Synthetic receipts carry an explicit simulated flag.
