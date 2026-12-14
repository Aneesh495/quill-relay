# 01 Civil time defines a slot

## Context

Cadence is configured in an IANA time zone. Offsets can change within a planning window.

## Decision

Enumerate wall dates and wall times, then solve for matching UTC instants from the offsets intersecting the window. Skip gaps and choose the first occurrence of a fold.

## Consequences

The cap counts slots from local midnight, so a preview that starts at midday cannot shift the cap. Pin the release oracle to the Go distribution's tzdata.
