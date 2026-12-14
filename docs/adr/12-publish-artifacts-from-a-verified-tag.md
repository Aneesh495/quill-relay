# 12 Publish artifacts from a verified tag

## Context

A binary or a Git tag does not prove an installable release.

## Decision

Build from the tagged source on a hosted runner. Unpack the Linux executable outside the checkout, exercise demo and verification, and compare published files with the manifest.

## Consequences

The Darwin archive must also be verified on a Darwin host. Stable publication requires all mandatory product gates.
