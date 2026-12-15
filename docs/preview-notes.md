# Quill Relay sandbox preview

Quill Relay is a PostgreSQL-backed editorial studio with a virtual-clock scheduler and a simulated delivery provider. This preview includes a virtual week with one reconciled publication, a trend left in review, and a queued reply held after consent was withdrawn.

Unpack the archive for your platform. With PostgreSQL executables on your PATH, run `./local-db ./quill demo`. To inspect the studio, run `./local-db ./quill serve -mode sandbox -demo -at 2026-03-12T14:00:00Z`.

The attached acceptance bundle includes the 25,000-intent campaign, exact synthetic snapshots, decisions, provider calls and simulated receipts. The verifier checks the calendar with a separate UTC-minute enumerator and checks the provider-side audit for repeat sends after acceptance. The exact source appears in each archive's `SOURCE_SHA`. Build settings and dependencies are in `BUILD-PROVENANCE.txt`.

## Changes in preview 2

- Enforce optional per-part length and blocked phrases in the studio and at dispatch. Reject obvious script mismatches for supported languages.
- Switch a recurring series to its next approved edition with the cursor preserved. Compare the next seven days of queued content with the policy mix.
- Count sandbox calls independently of receipts. The replay rejects an extra provider call even when the same receipt survives.
- Handle preview windows expressed in offsets on opposite sides of the date line.

Existing Preview 1 databases upgrade in place. The new call audit starts at the upgrade. Use the matching release executable for each acceptance bundle.

## Open gates

- G06 remains open. The X adapter is read-only and account-bound. Live identity, search, account tier, publishing, replying, and applicable platform approvals require a separate authorized test. All preview receipts are simulated.
- The brief's flagship implementation-size and commit-history targets remain open. This is a prerelease.
- Language checks detect script mismatches for supported tags. Copy within the same script still needs editorial review. The source grouping score uses token overlap, and this campaign measures a fixed synthetic workload.
