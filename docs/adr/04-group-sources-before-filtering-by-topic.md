# 04 Group sources before filtering by topic

## Context

A story can enter several topic queues and surface duplicates to different editors.

## Decision

Compare newest representatives by canonical source URL or token-set overlap within a provenance kind. Apply topic relevance to the whole group, then sort by freshness.

## Consequences

The latest 300 snapshots bound pairwise work. Lexical overlap can miss paraphrases and can merge similar events with shared vocabulary.
