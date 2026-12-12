# Tasks

## 1. Data model and migration

- [x] 1.1 Add a new forward-only migration `database/migrations/<timestamp>_add_label_and_revocation_to_exchange_credentials_table.php`; do not edit `2026_11_20_000001_create_exchange_credentials_table.php`. Drop `exchange_credentials_user_id_exchange_unique`, add nullable `label`, backfill `initcap(exchange) || ' ' || (testnet ? 'testnet' : 'real')` with an id suffix for collisions, set `label` NOT NULL, add `unique(user_id, label)` and `index(user_id, exchange)`, add nullable `revoked_at`, and add `index(revoked_at)` unless the query plan shows it is unnecessary.
- [x] 1.2 Verify the migration on a database seeded with the old one-credential-per-exchange shape, including a label collision and a case-varied exchange, then run `migrate:fresh`; inspect that every pre-existing row has a deterministic label and the old unique index is gone.
- [x] 1.3 Extend `ExchangeCredential` with `label`, a `revoked_at` datetime cast, `active()`/`revoked()` scopes, `label`/`revoked` fields in `toMaskedArray()`, and matching PHPDoc plus `whereLabel`/`whereRevokedAt` annotations; verify `ExchangeCredentialTest` covers the new resource keys and PHPStan resolves the model.
- [x] 1.4 Update `ExchangeCredentialFactory` with a unique-per-user default label and `real()`, `testnet()`, and `revoked()` states so multiple credentials can be created for one user in a single test; verify with a factory test that creates two rows for one user.

## 2. Credential actions and routes

- [x] 2.1 Rework `SaveExchangeCredential` to create with `(user, exchange, label)` attributes or update by explicit credential id; enforce `UNIQUE(user_id, label)` even when the exchange differs, and allow a label-only update without requiring or re-encrypting secrets. Verify with tests for two credentials on one exchange, duplicate-label rejection, and an update that leaves the sibling row's ciphertext, label, `testnet`, and `updated_at` unchanged.
- [x] 2.2 Add the active-live-bot mutation guard inside a transaction that locks the credential row: reject key replacement, `testnet` changes, and revocation when a non-archived live bot is running, paused, or desired running, while allowing relabel. `RevokeExchangeCredential` SHALL call the same guard inside its credential lock. Verify each branch, including that a rejected mutation leaves everything unchanged, in `LiveCredentialPolicyTest`/`ExchangeCredentialTest`.
- [x] 2.3 Add credential revocation that sets key and secret to empty strings, sets passphrase to null, sets `revoked_at`, and keeps the label; never write null to the non-null key/secret columns. Verify the fresh decrypted values are `''`, `''`, and `null`, the stored ciphertext differs from before, and a revoked credential no longer appears in `active()`.
- [x] 2.4 Add `RevokeExchangeCredential` and `POST /exchange-credentials/{credential}/revoke` (`exchange-credentials.revoke`) with `authorize('update', $credential)`. Keep `DELETE /exchange-credentials/{credential}` hard-delete-only and reject referenced credentials. Verify `ExchangeCredentialUiTest` and the route assertions.
- [x] 2.5 Update `DeleteExchangeCredential` to reject deletion when any bot row references the credential, including soft-deleted/archived bots; use `Bot::withTrashed()` rather than `ExchangeCredential::bots()`, and forget the snapshot cache on delete. Verify with archived-bot and unused-credential cases.
- [x] 2.6 Exclude revoked credentials from the account-snapshot controller and cache keys; verify `ExchangeAccountSnapshotEndpointTest` and `ExchangeAccountSnapshotServiceTest`.

## 3. Bot binding, concurrency, and preflight

- [x] 3.1 Update `StoreBotRequest` and `CreateBot`: add `exchange_credential_id` as required for live mode, nullable for paper, integer, existing, owned by the user, matching `exchange`, and `revoked_at IS NULL`; remove the exchange-only existence check in `StoreBotRequest` and surface failures on `exchange_credential_id`. Verify `BotCreationTest`, `LiveConfirmationCreationTest`, and `ExchangeSelectionTest` cover missing, cross-user, mismatched-exchange, and revoked selections.
- [x] 3.2 Add the one-active-live-bot-per-user/exchange/effective-testnet rule in creation and start, locking `users` before `bots` and `exchange_credentials`, and comparing `credential.testnet || config('trading.exchange.sandbox')`. Verify real+testnet allowed, second real rejected, global sandbox collapses the modes, and concurrent starts yield one winner in `LiveCredentialPolicyTest`.
- [x] 3.3 Add the start-time credential identity check to `StartBot`: capture `(id, testnet, revoked_at, raw encrypted key/secret)` before `LiveModeGuard`, then lock and re-read the credential in the start transaction; reject a changed credential with an operator-facing retry error, and confirm a relabel alone does not trigger it. Verify with a key-rotation case and a `testnet` flip between the check and the write.
- [x] 3.4 Add a concurrent create-vs-start and start-vs-rotate test that asserts the loser gets the operator-facing conflict error, not a 500; state and implement the `users` → `bots` → `exchange_credentials` order in every path and retry once or translate PostgreSQL serialization/deadlock errors.
- [x] 3.5 Add `exchange_credential_id` to `UpdateBotRequest`, `BotUpdateInput`, `BotEditDiff`, `UpdateBot`, and `BotController::update`; a credential-only change must persist instead of returning `Noop`, require a stopped bot with no pending/open/partially filled orders, and reject cross-user, mismatched-exchange, and revoked credentials. Verify `BotUpdateTest` and `UpdateBotActionTest` cover active, stopped, credential-only, and invalid replacements.
- [x] 3.6 Reject a live start whose credential is revoked or has empty decrypted secrets before the balance check, keep the existing per-credential active-bot rule and credential lock alongside the new slot rule, and verify both reject independently with operator-facing errors in `LiveCredentialPolicyTest` and `BotControlTest`.
- [x] 3.7 Extend `LiveCredentialPolicy::conflictingCredentialIds()` or add `conflictingLiveSlots()` to detect user+exchange+mode conflicts; update `LivePreflight` to report both kinds with labels and ids, update `LivePreflightTest` for same-credential and different-credential conflicts, and update the preflight table in `docs/deployment.md`.
- [x] 3.8 Add a regression test that two credentials with different labels produce the same `<bot name> on <exchange>` phrase and that relabeling does not change it; verify `LiveConfirmationCreationTest`.

## 4. Engine credential loading

- [x] 4.1 Add `engine/internal/exchange/credentials_test.go` (new) or extend `exchange_test.go`; filter `revoked_at IS NULL` in both `Load` and `Fingerprint`, and reject empty decrypted keys or secrets rather than checking raw ciphertext for `''`. Verify revoke, missing-row, empty-ciphertext, and empty-decrypted-secret cases fail closed.
- [x] 4.2 Confirm the client fingerprint still covers venue, testnet, and secret columns but not label or `revoked_at`, and that a revoked credential never builds a client; verify `clientcache` and runtime tests.
- [x] 4.3 Verify a live bot whose credential becomes unusable pauses with a non-secret error and does not fall back to paper or another credential; verify with a runtime/exchange failure test and check logs redact secrets.
- [x] 4.4 Add `runtime.WaitForCredentialRevocation` (or extend `WaitForPauseProvenance`) to wait for `exchange_credentials.revoked_at` before the engine loads credentials; verify the engine refuses to start against an unmigrated database with a clear "apply the pending migration" error and starts after the migration.

## 5. UI and backend selectors

- [x] 5.1 Update `ExchangeCredentials/Index.vue`, `Create.vue`, and `Edit.vue` for labeled rows, testnet/real status, masked keys, revoke action, revoked history, duplicate-label and in-use errors, and no secret display; verify `ExchangeCredentialUiTest` and the frontend build.
- [x] 5.2 Update `BotController::create` and the bot create/edit resources to pass only `active()` credentials with `id, exchange, label, testnet`, and choose the snapshot for the explicitly selected credential or the default active credential, never `where('exchange')->first()` over all rows. Update `Bots/Create.vue` and `Bots/Edit.vue` to require a selection for live mode, block live when none exist with a link to Settings, and show the effective testnet warning; verify UI feature tests and `npm run test:js`.
- [x] 5.3 Add the bound credential's `label`, `testnet`, and `revoked_at` to the bot list/detail resources and Vue views without exposing secrets; verify `BotListTest`, `BotListViewTest`, `BotDetailTest`, and `ExchangeCredentialUiTest`.

## 6. Docs and executable fixtures

- [x] 6.1 Update `docs/dashboard.md`: the create-form prop becomes `[{id, exchange, label, testnet}]`, live creation requires a selected credential, the credentials page covers revoke and revoked history, and the route list includes `exchange-credentials.revoke`; verify `DashboardDocsTest` and `ExchangeCredentialUiTest`.
- [x] 6.2 Update `docs/exchanges.md` for multiple labeled credentials, rotation by selected credential, per-credential testnet routing plus the global sandbox switch, revocation, and fail-closed loading; verify `ExchangeDocsTest`.
- [x] 6.3 Update `docs/risk.md`, `docs/live-trading.md`, and `docs/deployment.md`: replace the one-credential rationale with labeled real+testnet credentials and the user/exchange/effective-mode slot, update the live prerequisite to require a selected credential, keep the separate invalid-credentials user or rewrite that recipe with a labeled deliberately-bad testnet credential, preserve second-user isolation where independent drills still need it, and update the preflight table. Verify `RiskDocsTest` and `LiveTradingDocsTest`, and grep the docs for stale one-credential wording.
- [x] 6.4 Re-read the three delta specs against the implementation and update any task or doc that drifted; verify `openspec validate multiple-exchange-credentials --strict` passes.

## 7. Integration verification

- [x] 7.1 Run the full PHP suite with the documented `-e` overrides and `composer test`; verify all tests pass.
- [x] 7.2 Run `vendor/bin/phpstan analyse --memory-limit=1G --no-progress` and `vendor/bin/pint --dirty`; verify no errors and no formatting diff.
- [x] 7.3 Run `npm run build` and `npm run test:js`; verify both succeed.
- [x] 7.4 Run the engine suite (`go test ./...` in `engine/`) and a manual UI smoke with two synthetic or Binance-testnet credentials only (never production keys, and do not start either bot): select each on separate bots, confirm the label and testnet badge, confirm a relabel succeeds while a bound live bot is active, and confirm key/testnet/revoke changes are rejected. Use the fake exchange client or the `docs/live-trading.md` testnet drill for any live-path check.
- [x] 7.5 Verify the deploy order end to end: apply the migration, start the new engine, confirm the schema gate passes, then confirm an engine started against the old schema exits with the pending-migration error and does not pause or resume any live bot; only then confirm the revocation action is reachable in the UI.

## Workflow follow-up

- Review the change with the project's OpenSpec review flow, then archive it after implementation and verification.
- Do the live drill and canary work only under the existing `docs/live-trading.md` gate rules; this change does not authorize real-money trading.
