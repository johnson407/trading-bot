# Proposal

## Why

The live-trading runbook required a destructive PostgreSQL/Redis/application-storage volume reset, a new `APP_KEY`, a fresh `.env`, and re-creation of the production owner, real exchange credential, and risk limits after drills or an aborted canary. That forced operators to re-enter production exchange credentials and destroyed useful production state even when the code fix did not require a fresh database or keys.

## What Changes

- Replace the mandatory "hard reset" with **in-place cleanup** for production baselines.
- Preserve production database volumes, `APP_KEY`, owner account, real credentials, and risk limits across drill/canary cleanup; rotate `APP_KEY` only for an intentional fresh database reset.
- Tear down only a dedicated non-production drill stack (`down -v` in its own directory) when real credentials already exist; never delete production volumes or `.env`.
- Clean shared-stack drills in place: stop drill bots, cancel orders, flatten inventory or record dust below `MIN_NOTIONAL`, remove drill users/bots/testnet credentials, restore production `.env` values, set gate/sandbox false, recreate gate-reading services.
- Replace the `reset-record.md` with `baseline-cleanup-record.md` recording the cleanup method, preserved credentials/`APP_KEY`, actual baseline counts, zero testnet credentials, zero open orders, and production configuration.
- Keep all safety gates: gate false/sandbox false until named go-live decision, authoritative `live:preflight --pre-enable` on the populated baseline, exact confirmations, and new drills for a new tag.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `deployment`: Replace mandatory hard reset and reset record with in-place baseline cleanup and baseline cleanup record while preserving production credentials, volumes, and `APP_KEY`.

## Impact

- `AGENTS.md`: safety exception ends at in-place cleanup rather than a destructive reset.
- `docs/live-trading.md`: renames section 3 and rewrites cleanup/baseline verification/production bootstrap/record procedure.
- `docs/deployment.md`: updates preflight, poll, `.env`, and checklist wording.
- `openspec/specs/deployment/spec.md`: syncs updated requirements/scenarios.
- `tests/Unit/LiveTradingDocsTest.php`: updates runbook heading and assertions.
