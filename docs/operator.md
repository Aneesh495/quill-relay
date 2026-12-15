# Operator runbook

## Start the studio

Build with Go 1.25.6 and Node 24.21.0. A PostgreSQL 17 server or the PostgreSQL tools on PATH provide storage. `make studio` starts a disposable database and loads the deterministic sandbox week. For persistence, use a dedicated database and set `QUILL_DATABASE_URL` before starting.

```sh
make bootstrap
bin/quill bootstrap
bin/quill serve -account editorial -mode sandbox
bin/quill work -account editorial -mode sandbox -interval 15s
```

The studio is available at `http://127.0.0.1:7345`. Run the worker in a separate terminal only if you want periodic simulated delivery. Disabled mode is the default. The disabled worker still evaluates queued actions and records the provider-disabled hold. Stop it if you only want to compose.

## Set source and editorial policy

Use Account policy to set a time zone, cadence, quiet hours, caps, topic and allowed sources. Explicitly confirm that each feed can be used under the recorded license. Enter the account and exact source ID to fetch an allowlisted RSS feed.

```sh
bin/quill rss editorial field-notes 'Civic events'
bin/quill policy-export editorial > editorial-policy.json
bin/quill policy-import editorial 1 editorial-policy.json
```

The import takes the current account revision, shown on the studio toolbar. Use 0 to create a new account. A stale revision is rejected. The built-in `field-notes.example` is a synthetic namespace. Replace it with an authorized feed before requesting an actual HTTP fetch. RSS input is limited to 1 MiB, 100 dated items, verified HTTPS on port 443 and public destinations. Capture supports licensed and synthetic text.

## Set copy rules and rotate a series

In Account policy, set an optional per-part character limit and list any blocked phrases, one per line. The composer counts Unicode code points, matches whole phrases case-insensitively across punctuation, and checks common language scripts in substantial copy. Languages that share a script still require editorial review. The worker rechecks rules when publishing a queued version.

In Calendar, use **Change edition** on an existing series and enter the latest approved series draft and version. The next materialized slot uses that edition. Existing intents keep their pinned draft and remain subject to current policy and supersession checks. The calendar compares queued content counts for the next seven days with your mix targets.

## Pause or revoke

Use **Pause publisher** to take a global database pause. This serializes with workers and applies across every account in the database. The account policy's pause flag affects only that account. If a provider acceptance is already committed, the worker may still record its reconciliation. Confirm the recorded global pause in the timeline. Resume dispatch after reviewing holds. Queued actions are rechecked before any dispatch.

In Account policy, record the actor with **Opted in** unchecked. This revokes consent and prevents a reply if dispatch has not started its locked provider operation. A reply accepted before the revocation cannot be reversed by Quill Relay. A new interaction needs fresh eligible context and an opted-in actor.

For X preflight credentials, revoke the connected app or token through X and remove `QUILL_X_USER_TOKEN` from the process environment. Stop any process that inherited the token. Relaunch and check that the preflight shows credentials blocked. Keep tokens out of logs, evidence and shell command history.

## Recover interrupted delivery

An unknown send has a reservation or an ambiguous response. Inspect the timeline and the simulated provider calls. The simulator checks the independent receipt store by delivery key. A matching receipt confirms delivery, and known absence allows requeue. The worker records explicit 429 responses and waits sixty virtual seconds before retry. Six attempts exhaust the preview budget. Policy holds require an intentional new queue operation once the reason is resolved. [Outbox transitions](diagrams/07-outbox.png)

## Optional X preflight

With an authorized OAuth user token and expected account ID already in the environment, `bin/quill x-preflight` performs one identity read. Supplying a query also requests up to ten recent matches if identity matches. X may bill those reads. The report records the observed account, HTTP status, rate headers and a capability hash. The preview exposes no live mutation command. Written X approval is required for AI-powered automatic replies. [OAuth flow](https://docs.x.com/fundamentals/authentication/oauth-2-0/authorization-code), [X automation rules](https://help.x.com/en/rules-and-policies/x-automation)
