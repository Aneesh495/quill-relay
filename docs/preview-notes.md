# Quill Relay sandbox preview

Quill Relay is a PostgreSQL-backed editorial studio with a virtual-clock scheduler and a simulated delivery provider. This preview includes a virtual week with one reconciled publication, a trend left in review, and a queued reply held after consent was withdrawn.

Unpack the archive for your platform. With PostgreSQL executables on your PATH, run `./local-db ./quill demo`. To inspect the studio, run `./local-db ./quill serve -mode sandbox -demo -at 2026-03-12T14:00:00Z`.

The attached acceptance bundle includes the 25,000-intent campaign, exact synthetic snapshots, decisions, and simulated receipts. The verifier checks the calendar with a separate UTC-minute enumerator and replays the delivery decisions. The exact source appears in each archive's `SOURCE_SHA`. Build settings and dependencies are in `BUILD-PROVENANCE.txt`.

## Open gates

- G06 remains open. The X adapter is read-only and account-bound. Live identity, search, account tier, publishing, replying, and applicable platform approvals require a separate authorized test. All preview receipts are simulated.
- The brief's flagship implementation-size and commit-history targets remain open. This is a prerelease.
- Style and language checks are limited to operator guidance, language-tag consistency, and conservative post-text validation. The source grouping score uses token overlap, and this campaign measures a fixed synthetic workload.
