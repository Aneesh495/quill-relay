# Quill Relay

Quill Relay schedules editorial posts and records why each one was accepted or held. The TypeScript studio manages source receipts, versioned drafts, a civil-time calendar, and reply consent. The Go worker uses a PostgreSQL outbox and a simulated provider that can lose an acknowledgement after accepting a post. The studio can enforce copy rules, update an approved series edition, and compare the next week’s queue with the account’s editorial mix.

![Quill Relay system architecture](docs/diagrams/01-system.png)

## Run the sandbox

Install Go 1.25.6, Node 24.21.0, and PostgreSQL 17 with `initdb`, `pg_ctl` and `createdb` on PATH.

```sh
make bootstrap
make demo
make studio
```

Open [the local studio](http://127.0.0.1:7345). The seeded week has a source alert with one reconciled receipt, a trend left in review, and a reply held after opt-out. The studio can also start with an empty sandbox account or with X disabled. Use a dedicated PostgreSQL database and set `QUILL_DATABASE_URL` for persistence. [Operator runbook](docs/operator.md)

## Reproduce the evidence

```sh
make test
make browser
make acceptance
make verify
```

For `make browser`, use installed Google Chrome on macOS, set `QUILL_CHROME` to the browser executable, or install the pinned Playwright Chrome on Linux with `npx --no-install playwright-core install chromium`. Acceptance requires a clean database. Each shell command defaults to temporary storage when the PostgreSQL tools are available. The release includes the source SHA, runnable archives, a SHA-256 manifest and the captured evidence.

The preview gates cover the calendar oracle, a 25,000-intent fault run, source grouping, the browser workflow and independent semantic replay. The X adapter exposes an operator-invoked, read-only preflight. Live X publishing, live account verification and the flagship completion gates are open. [Acceptance scope](docs/acceptance.md), [GitHub Releases](https://github.com/Aneesh495/quill-relay/releases)

- [Data contracts](docs/contracts.md)
- [Decision records](docs/adr/README.md)
- [Editable and rendered diagrams](docs/diagrams/README.md)
- [Source-linked walkthroughs](docs/walkthroughs.md)
