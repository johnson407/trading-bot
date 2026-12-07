# Proposal

## Why

The application stores exactly one credential per `(user, exchange)` and `SaveExchangeCredential` replaces it in place. A user therefore cannot keep real Binance keys and Binance testnet keys at the same time, so running a testnet drill alongside real trading requires a second user account. Worse, saving new keys or flipping `testnet` on the existing row silently re-points every bot already bound to that row — including a running live bot — with no in-use guard.

## What Changes

- Allow multiple exchange credentials per user and exchange, each with a non-secret `label` that is unique per user.
- Require an explicit `exchange_credential_id` when creating or updating a live bot. The credential must belong to the user and match the bot's exchange; the implicit "first credential for the exchange" lookup is removed.
- Add a credential mutation guard: replace keys, change `testnet`, or revoke a credential while an active live bot (running, paused, or desired running) references it SHALL be rejected with an operator-facing error.
- Add credential revocation: secrets are cleared and `revoked_at` is set, the label and row remain for archived-bot history, and revoked credentials disappear from selectors and fail closed in the engine.
- Bind testnet routing to the selected credential's `testnet` flag; the global `TRADING_EXCHANGE_SANDBOX` switch continues to force testnet for every bot. A bot never carries its own testnet flag.
- Update the credentials UI to list, create, edit, and revoke multiple labeled credentials, and update the bot create/edit forms to select a credential explicitly and show its testnet or real status.
- Add migration support: drop `unique(user_id, exchange)`, add `label` and `revoked_at`, and backfill existing rows with a deterministic non-secret label.
- **BREAKING**: live bot creation without an explicit credential is rejected; request payloads and the credentials list gain `label`, and bot create/update gain `exchange_credential_id`.

## Capabilities

### New Capabilities

None. Credential behaviour already belongs to `exchange-connectivity`; UI behaviour belongs to `trading-dashboard`; active-live-bot and mutation safety belong to `risk-controls`.

### Modified Capabilities

- `exchange-connectivity`: credential identity and multiplicity, explicit per-bot credential binding, revoked-credential fail-closed loading, and per-credential testnet routing.
- `trading-dashboard`: multi-credential management with labels and revocation, and explicit credential selection on the bot form.
- `risk-controls`: credential mutation and revocation guards tied to active live bots, extending the existing single-active-live-bot-per-credential rule.

## Impact

- Data: `exchange_credentials` migration (drop unique index, add `label`, `revoked_at`, backfill, add `unique(user_id, label)`), `ExchangeCredential` model.
- PHP: `SaveExchangeCredential`, `RevokeExchangeCredential`, `DeleteExchangeCredential`, `CreateBot`, `UpdateBot`, `StoreBotRequest`, `UpdateBotRequest`, `BotUpdateInput`, `BotEditDiff`, `ExchangeCredentialController`, `BotController`, `LiveCredentialPolicy`, `LivePreflight`, account-snapshot cache keys.
- Engine: `engine/internal/exchange/credentials.go` loader and fingerprint fail closed on revoked or empty credentials; a startup schema gate waits for `exchange_credentials.revoked_at`; routing already reads `credential.Testnet || factory.Sandbox`.
- Frontend: `resources/js/Pages/ExchangeCredentials/*`, `resources/js/Pages/Bots/Create.vue`, `Edit.vue`, and bot detail/list labels.
- Docs and fixtures asserted by tests: `docs/exchanges.md`, `docs/dashboard.md`, `docs/risk.md`, `docs/live-trading.md`, `docs/deployment.md`, plus `ExchangeDocsTest`, `DashboardDocsTest`, `RiskDocsTest`, `LiveTradingDocsTest`, `LivePreflightTest`, `ExchangeCredentialTest`, `ExchangeCredentialUiTest`, `BotCreationTest`, `LiveConfirmationCreationTest`, `LiveCredentialPolicyTest`.
- Safety: no change to the live gate, balance check, or the `<bot name> on <exchange>` confirmation. The confirmation now applies to an explicitly selected credential; the start path re-reads that credential after locking it and rejects the start if its keys, `testnet` flag, or revocation changed after the checks, and the form SHALL display whether the credential is testnet or real.
