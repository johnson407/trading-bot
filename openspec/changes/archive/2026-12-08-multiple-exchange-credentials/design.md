# Design

## Context

See `proposal.md` for motivation and the three delta specs for required behaviour.

Current constraints that shape the approach:

- `exchange_credentials` has `unique(user_id, exchange)` and `SaveExchangeCredential` uses `updateOrCreate` on that pair.
- `bots.exchange_credential_id` already exists as a nullable FK with `nullOnDelete`; `CreateBot` currently populates it from `exchangeCredentials()->where('exchange', $exchange)->first()` for every mode.
- The engine loader already resolves a credential per bot with `JOIN bots b ON b.exchange_credential_id = c.id`, so per-bot selection is already the runtime model; only the Laravel creation path chooses implicitly.
- Testnet routing is already `credential.Testnet || factory.Sandbox` in the engine and `credential->testnet` in the Laravel CCXT adapters.
- `risk-controls` already enforces one active live bot per credential and skips whole-wallet inventory sync when several live bots share a credential.
- `ExchangeAccountSnapshotService` caches by credential id plus `updated_at`, and the client cache rebuilds on a fingerprint over venue, testnet, and encrypted secret columns.

## Goals / Non-Goals

**Goals:**

- Let one user hold real and testnet credentials for the same exchange without extra accounts.
- Make every live bot's credential explicit and auditable.
- Prevent key rotation, testnet flips, or revocation from silently changing a bot that is already trading.
- Preserve archived-bot history when a credential is retired.
- Keep the existing live gate, balance check, and confirmation phrase unchanged.

**Non-Goals:**

- Multiple exchanges beyond the current allowlist; MAX remains fake-only and non-testnet.
- Per-bot testnet overrides. Testnet stays a credential attribute plus the global switch.
- Running two active real-money bots on the same exchange under one user. The new concurrency rule keeps that at one per mode.
- Automatic key rotation, credential sharing between users, or credential health probes.
- Encrypting or hiding labels; labels are non-secret metadata.

## Decisions

### 1. Drop the exchange uniqueness and add a user-unique label

Schema after the migration:

```
exchange_credentials
  id, user_id, exchange, label, api_key, api_secret, passphrase, testnet,
  revoked_at, created_at, updated_at
  UNIQUE (user_id, label)
  INDEX  (user_id, exchange)
```

- `label` is `varchar(64)`, required after backfill, and unique per user. A user-unique label makes the bot form and error messages unambiguous; uniqueness per `(user, exchange)` would allow two different exchanges to share a label and make selection read awkwardly.
- Backfill uses a deterministic non-secret value: `concat(initcap(exchange), ' ', case when testnet then 'testnet' else 'real' end)`, with an id suffix when `initcap` makes two exchange strings collide.
- Alternative considered: keep one row per exchange and add separate `testnet_api_key` columns. Rejected because it doubles the secret columns, cannot represent more than two credentials, and leaves the unsafe in-place update path in place.

### 2. Bind live bots explicitly and validate ownership

- `CreateBot` and the live update action accept `exchange_credential_id`. For `mode = live` it is required; for paper it is optional and may be null.
- Validation in one place (action or form request) checks: row exists, `user_id` matches, `exchange` matches the bot, and `revoked_at` is null.
- The action locks the credential row with `lockForUpdate()` before the active-bot check, as it does today for live bots.
- Alternative considered: keep `first()` but order by `testnet` to prefer testnet. Rejected because it still guesses and can silently pick real keys.

### 3. Guard mutations on the credential row

- `SaveExchangeCredential` and `DeleteExchangeCredential` run in a transaction that locks the credential row, then query for a non-archived live bot bound to it whose status is `running`/`paused` or whose `desired_status` is `running`.
- If one exists: reject key replacement, `testnet` changes, and revocation. Pure relabel requests skip this check because label is not part of the engine fingerprint and has no routing effect.
- Rejection is a domain exception rendered as an operator-facing validation or action error, matching how `LiveCredentialPolicy` reports conflicts today.
- Alternative considered: allow rotation and rely on the engine fingerprint to rebuild the client. Rejected because a rebuilt client under an active bot would place new orders with changed keys or a changed testnet host without a fresh confirmation, gate check, or balance check.

`StartBot` closes the remaining window between the pre-transaction confirmation/balance checks and the `desired_status` write. Before `LiveModeGuard` it captures the credential identity: id, `testnet`, `revoked_at`, and the raw encrypted key and secret values (not `updated_at`, so a concurrent relabel does not trigger a retry). Inside the start transaction it locks the user, bot, and credential rows, re-reads the credential, and rejects with an operator-facing retry error if the identity changed. This does not hold a database lock across the exchange balance call, and it guarantees the bot binds to the exact credential the operator confirmed.

### 4. Revoke as a secret-free tombstone; hard-delete only unused rows

- Revocation clears `api_key`, `api_secret`, and `passphrase`, sets `revoked_at`, and keeps the row and label. Because the model uses the `encrypted` cast, key and secret are assigned empty strings (which encrypt to ciphertext of `''`) and `passphrase` becomes null; revocation never writes null to the non-null key and secret columns.
- Selectors (`Create.vue`, `Edit.vue`, bot form credentials list, account-snapshot endpoints) exclude revoked rows.
- Revocation is a dedicated action and `POST /exchange-credentials/{credential}/revoke` (`exchange-credentials.revoke`) so `DELETE` keeps its hard-delete-only meaning and can be guarded separately.
- A hard delete is allowed only when no bot row references the credential, archived included. `nullOnDelete` remains as a database-level backstop, but the action refuses first so archived history is not detached. Archived bots are Eloquent soft-deleted, so the guard uses `Bot::withTrashed()` and the `ExchangeCredential::bots()` relation alone is insufficient.
- Alternative considered: soft delete with `deleted_at`. Rejected because secrets would remain encrypted at rest indefinitely; revocation explicitly removes them.

### 5. Serialize live-bot slots on the user, not only the credential

- The rule becomes one active live bot per `(user, exchange, effective testnet mode)`. Effective mode is computed as `credential.testnet || config('trading.exchange.sandbox')`.
- `CreateBot` and `StartBot` lock the user row (`users` `lockForUpdate`) inside the existing transaction, then count active live bots for that user and exchange whose bound credential has the same effective mode. This serializes starts that use two different credentials, which a credential-row lock cannot do.
- The existing per-credential rule stays as a stricter invariant and keeps its own credential lock; both checks run.
- Lock order is `users` → `bots` → `exchange_credentials` in every path. `CreateBot` takes the user lock before the credential lock; `StartBot` takes user, then bot, then credential; `SaveExchangeCredential` and `DeleteExchangeCredential` take the credential lock and never acquire the user lock afterwards; `UpdateBot` changing a live credential takes user, then bot, then the new credential. PostgreSQL serialization and deadlock failures are retried once or translated to the same operator-facing conflict error, never a 500.
- Existing-state drift from a global sandbox flip is detected by live preflight rather than by auto-pausing or moving bots. The preflight names both conflicting credentials and the operator stops one; no bot is auto-resumed.
- Consequence: a real bot and a testnet bot may run together; two real bots on the same exchange may not. Whole-wallet inventory sync stays unambiguous because each active real credential is used by at most one active bot.
- Alternative considered: extend the per-credential rule only and let two real credentials run. Rejected because user-scoped risk limits and whole-wallet balance attribution would silently under-count aggregate exposure.

### 6. Engine fails closed on revoked or empty credentials

- `CredentialLoader.Load` and `Fingerprint` add `AND c.revoked_at IS NULL` and reject empty key/secret after decryption. A missing or revoked row returns a non-secret error.
- The runtime already pauses a live bot when client construction or a private call fails; no fallback to paper or another credential is added.
- The fingerprint stays over venue, testnet, and secret columns. `label` and `revoked_at` need no fingerprint slot because a label change must not rebuild a client and a revocation must fail before a client is built.
- The raw SQL joins remain valid because archived bots are inert and active bots cannot be bound to a revoked credential under the mutation guard.

### 7. Keep the confirmation phrase and surface routing in the UI

- The live confirmation remains `<bot name> on <exchange>`; it is not extended with the credential label, to avoid changing an established safety gate.
- The bot form and detail show the selected credential's label and whether it is testnet or real, so the operator sees routing before confirming.
- The credentials page uses the existing masked representation, adding `label` and `revoked_at` to the resource.

## Risks / Trade-offs

- **Migration lock on `exchange_credentials`** → The table is small (one row per user per exchange today). Drop the old unique index, add nullable `label`, backfill, set `NOT NULL`, then add the new unique index inside one migration; run it during the normal entrypoint migration step.
- **Rollback cannot restore overwritten keys** → The old model already destroyed previous keys on save, so there is no lost data to recover. A rollback that re-adds `unique(user_id, exchange)` fails while multiple rows exist; document that forward-only migrations require consolidating rows manually before any rollback attempt.
- **Global sandbox flips real and testnet into one slot** → This is intentional: when `TRADING_EXCHANGE_SANDBOX=true`, every bot is testnet and only one may be active per exchange. A flip that creates an existing conflict is caught by live preflight, which fails and names both credentials; no bot is auto-paused, moved, or auto-resumed.
- **Revoked credential still referenced by an archived bot** → The engine never ticks archived bots (`bot-lifecycle`), and the loader rejects revoked rows if one is ever selected. History keeps the label because archived bots are soft-deleted and the delete guard uses `withTrashed()`.
- **Old engine image during a rolling deploy** → An engine that predates the `revoked_at` filter would keep loading a revoked credential. The deploy order and startup schema gate prevent that combination; revocation is not exposed in the UI until the new engine is running.
- **User-row lock adds contention** → Creation and start are low-frequency control actions; the lock is held only for the active-bot count and bot write, matching the existing credential-lock pattern.
- **Label collisions after backfill** → The migration derives labels from the old unique key; if a future manual insert violates the new index, the database rejects it and the form reports the duplicate.
- **Existing bots created with the implicit `first()` credential** → The migration does not rebind them; `exchange_credential_id` already points at the single row they were using. Only new or edited live bots require explicit selection.

## Migration Plan

1. Deploy the migration: drop `exchange_credentials_user_id_exchange_unique`, add nullable `label`, backfill, set `label` non-null, add `unique(user_id, label)` and `index(user_id, exchange)`, add nullable `revoked_at`.
2. Deploy the migration first. Add an engine startup schema gate for `exchange_credentials.revoked_at`, mirroring `runtime.WaitForPauseProvenance`: probe `information_schema.columns` with a bounded timeout and fail closed with a clear "apply the pending migration" error. The engine service depends only on `postgres` and `redis` in both Compose files, so the app entrypoint does not order the engine behind `migrate --force`. After the migration is applied, deploy Laravel and the engine; do not expose revocation in the UI until the engine image that reads `revoked_at` is running.
3. Run the PHP suite, JS unit tests, frontend build, PHPStan, and Pint. Run the engine suite for the credential loader.
4. Backfill verification: every existing row has a non-null label and the old one-per-exchange behavior still resolves to the same row.
5. Rollback: revert application code first, then remove `revoked_at`, the new indexes, and `label`. Re-adding the old unique index is only possible after consolidating duplicate `(user_id, exchange)` rows; the repo treats migrations as forward-only, so production rollback is a forward fix rather than a down migration.

## Open Questions

None. The concurrency rule, revocation semantics, and confirmation phrase are resolved above because they change the specs and task breakdown.
