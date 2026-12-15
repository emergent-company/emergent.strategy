# Change: One signal inbox per instance, with edits and external figures as signals

## Why

**The principles (Nikolai, 2026-12-11 to 12-12).**

1. AIM owns every change to a strategy that is driven by signals, and its
   automatic loop is the main loop.
2. Someone proposing a change to part of the strategy is also a signal.
3. KPIs are not part of Emergent Strategy; they belong to operations. But
   signal sources are configurable per instance, and KPIs and their results
   can be used as signals.
4. Keep it light: no more formality than this needs.

**What the server does today** (`apps/strategy-server`, main, 2026-12-13).
What AIM should react to lives in five places, each with its own shape,
lifecycle and tools:

| What | Where | Reaches AIM how |
|---|---|---|
| Ripple signals | `ripple_signals` (`list_signals`, acknowledge, resolve, dismiss) | Counted when `critical` and newer than the last assessment |
| Heartbeat signals | `heartbeat_signals` (`list_heartbeat_signals`) | A record that a trigger fired |
| Cycle proposals | `cycle_proposals` | AIM's own output |
| Watchdog findings | Computed on request (`domain/watchdog`) | Not at all |
| Evidence | `strategy_artifacts` of type `evidence` | Counted when unprocessed |

A proposed edit is in none of them: it is a staged batch that AIM never sees.
A figure from another system can only arrive as evidence, with no way to say
which source it came from or when it should count. The trigger
(`domain/aim/service.go:190-262`) is three separate queries and has one
outcome, a full cycle.

## What Changes

1. **One inbox.** `ripple_signals` becomes the inbox for the instance: every
   signal gets an `origin` (`ripple`, `watchdog`, `evidence`, `time`, `edit`,
   or a configured source). The existing signal tools read and act on all of
   them. `heartbeat_signals` is retired; that a trigger fired is visible on
   the cycle proposal.

2. **Edits are signals.** A person or agent can raise an `edit` signal with or
   without content. With content, it is staged into the working copy at once
   and the signal is the record of why; nobody waits. Without content ("the
   pricing section no longer holds"), it waits for AIM.

3. **Signal sources per instance.** An instance lists the sources it accepts
   in one config artifact: a name, a kind, the artifacts a reading concerns,
   and optionally when a reading counts as `warning` or `critical`.
   `ingest_signal` takes a reading from a configured source. This is how a
   KPI result comes in. The server keeps no KPI definitions, targets or
   history beyond the signals themselves.

4. **AIM reads the inbox and has two outcomes.** The heartbeat evaluates open
   signals in one place. A full cycle is proposed as today when thresholds are
   crossed. Otherwise a signal that concerns specific artifacts can be handled
   as a *small change*: AIM drafts the change into the working copy, tied to
   the signal. Both end at the same gate: the approver's promotion.

5. **A signal is closed by a promotion or a person.** New status `planned`:
   a change for it is in the working copy or a cycle has taken it. It becomes
   `resolved` when that working copy is promoted, and `active` again if the
   change is discarded.

## Non-Goals

- **A KPI register, targets, dashboards or connectors to source systems.**
  Whoever owns the figures sends readings; an integration can call
  `ingest_signal`.
- **Replacing evidence.** Evidence stays the content AIM reads. A new evidence
  item raises one signal that points to it.
- **New gates or roles.** The working copy and the approver come from
  `route-changes-through-working-copy`, which this change builds on.
- **Automatic handling without a person.** A small change still waits for the
  approver.

## Impact

- Affected specs: `strategy-signals` (new: Signal Inbox, Edit Signals, Signal
  Sources, Inbox Triage), `strategy-ripple` (MODIFIED: Signal Lifecycle).
- Affected code: `domain/ripple` (signal store gains origin and `planned`),
  `domain/heartbeat` and `domain/aim` (one trigger query over the inbox, small
  change path, no heartbeat signals), `domain/watchdog` and `domain/evidence`
  (raise signals), `domain/strategy` (staging links a signal), 
  `internal/mcpserver` (`raise_signal`, `ingest_signal`; `list_signals`
  filters; `list_heartbeat_signals` removed), `internal/ui` (one inbox page).
- Migration: `ripple_signals` gains `origin` (default `ripple`) and
  `external_ref`; `heartbeat_signals` is dropped. Source config is one
  artifact, like `aim_trigger_config`.
- Depends on `route-changes-through-working-copy` (sections 2 and 6) for the
  working copy and promotion.
