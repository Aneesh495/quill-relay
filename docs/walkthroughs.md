# Source walkthroughs

## A scheduled alert survives an ambiguous acknowledgement

Run `make demo`. The `swap` action references its exact source snapshot. The worker reserves the delivery key, the simulated provider inserts its receipt, and the reply from the provider is lost. The next worker reconciles the key and records `reconciled_present`. Read the independent receipt and the action's final state in the JSON. [Virtual-week scenario](../internal/quill/example.go), [Dispatch and reconciliation](../internal/quill/outbox.go)

## An opt-out wins before dispatch

The same demo reserves `hours`, then commits a consent revocation before the dispatcher reacquires the account lock. The provider records no reply receipt. Review the interaction record, both consent events and the `opt_in_required_or_revoked` decision in the timeline. A concurrent worker that has already acquired the dispatch lock can commit before revocation. [Consent transaction](../internal/quill/store.go), [Virtual-week scenario](../internal/quill/example.go)

## Calendar preview and worker restart use the same civil slots

Set the zone to `America/New_York`, enter custom time 01:30 and use a catch-up limit of 2. The first 01:30 on a fall-back Sunday is the only slot for that wall time. The series cursor is advanced with the action inserts. The recovery test reopens the database pool to rehearse an interrupted reservation and verifies a lone simulated effect. [Calendar](../internal/quill/calendar.go), [Series cursor](../internal/quill/series.go), [Recovery test](../internal/quill/recovery_test.go), [Independent oracle](../internal/evidence/calendar.go)

## A newer draft and evidence review change delivery decisions

The editorial campaign captures overlapping Transit, Cycling and Infrastructure coverage. The newest cluster retains both source receipts across topic boundaries. Version 2 corrects an erroneous weekday. The queued first version is held, the corrected thread and eligible reply each receive a sandbox receipt, and stale, outside-conversation and provider-disabled actions stay held. [Editorial fixture](../internal/evidence/capture.go), [Research and drafts](../internal/quill/editor.go), [Independent evidence checks](../internal/evidence/verify.go)
