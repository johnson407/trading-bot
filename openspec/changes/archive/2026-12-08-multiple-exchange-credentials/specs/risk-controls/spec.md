# Spec Delta

## ADDED Requirements

### Requirement: One active live bot per user, exchange, and testnet mode
The system SHALL allow at most one active live bot per user, exchange, and effective testnet mode. A bot is active when it is not archived and either status is running or paused or desired status is running. Effective testnet mode is the bound credential's `testnet` flag OR the global sandbox switch. Creation and start SHALL serialize the check on the user and reject a conflict as an operator-facing error.

#### Scenario: Real and testnet bot may run together
- **WHEN** a user starts a live bot with a real credential and a live bot with a testnet credential on the same exchange
- **THEN** both may be active because their effective testnet modes differ

#### Scenario: Second real bot is rejected
- **WHEN** a user starts a second active live bot with another real credential on the same exchange
- **THEN** the request is rejected with an operator-facing error and the second bot does not start

#### Scenario: Global sandbox collapses the modes
- **WHEN** the global sandbox switch is true and the user starts a second live bot on the same exchange
- **THEN** both credentials are effectively testnet and the second start is rejected

#### Scenario: Different exchanges are independent
- **WHEN** a user starts one active live bot on Binance and one on MAX
- **THEN** the per-exchange rule does not reject either bot, subject to each adapter's own restrictions

#### Scenario: Stopping frees the slot
- **WHEN** the active live bot in a mode is stopped or archived
- **THEN** another live bot may be created or started in that same mode

#### Scenario: Global sandbox change creates an existing conflict
- **WHEN** `TRADING_EXCHANGE_SANDBOX` changes so two existing active live bots on one exchange now share an effective testnet mode
- **THEN** live preflight fails and names both credentials, no bot is auto-resumed or moved, and the operator stops one before enabling live trading

#### Scenario: Concurrent starts produce one winner
- **WHEN** two start requests for live bots in the same user, exchange, and mode run concurrently
- **THEN** the user-scoped lock serializes them and exactly one succeeds

### Requirement: Credential mutation blocked while a live bot is active
Replacing keys, changing the `testnet` flag, revoking, or deleting a credential SHALL be rejected while any non-archived live bot bound to it is running, paused, or desired running. The check SHALL lock the credential row in the same transaction as the mutation. The error SHALL be operator-facing and the credential SHALL remain unchanged.

#### Scenario: Replace is rejected while a bot runs
- **WHEN** a user saves new keys for a credential used by a running live bot
- **THEN** the request is rejected and the stored keys are unchanged

#### Scenario: Testnet flag cannot flip under an active bot
- **WHEN** a user changes a credential's `testnet` flag while a paused live bot is bound to it
- **THEN** the request is rejected and the flag is unchanged

#### Scenario: Revocation is rejected while a bot is active
- **WHEN** a user revokes a credential whose bot has desired status running
- **THEN** revocation is rejected and the secrets and row remain

#### Scenario: Relabeling is allowed
- **WHEN** a user changes only the label of a credential used by an active live bot
- **THEN** the label changes and the keys and testnet flag are unchanged

#### Scenario: Stopped bot frees mutation
- **WHEN** every bot bound to the credential is stopped or archived
- **THEN** the user may replace keys, change the testnet flag, or revoke it

#### Scenario: Concurrent mutation and start cannot both win
- **WHEN** a credential mutation and a live start on that credential run concurrently
- **THEN** the start re-reads the credential after locking it and rejects the start with an operator-facing retry error if the key, `testnet` flag, or `revoked_at` changed after the confirmation and balance checks, so the bot never binds to a credential it did not validate

### Requirement: Live bot credential change requires a stopped bot
Changing the credential bound to a live bot SHALL be rejected unless the bot is stopped and has no pending, open, or partially filled orders. The new credential SHALL belong to the user, match the bot's exchange, and not be revoked. The next start SHALL repeat the confirmation, live gate, and balance checks.

#### Scenario: Active bot cannot change credential
- **WHEN** a user edits a running or paused live bot to select a different credential
- **THEN** the update is rejected and the existing binding is unchanged

#### Scenario: Stopped bot may change credential
- **WHEN** a user edits a stopped live bot and selects another valid credential
- **THEN** the binding changes and no engine command runs until the user starts the bot again

#### Scenario: Invalid replacement is rejected
- **WHEN** a user selects a revoked, cross-user, or mismatched-exchange credential for a stopped live bot
- **THEN** the update is rejected with an operator-facing error

#### Scenario: Restart repeats live checks
- **WHEN** the user starts the bot after changing its credential
- **THEN** the confirmation phrase, live gate, and balance check run again for the newly bound credential

## MODIFIED Requirements

### Requirement: Single active live bot per exchange credential
The system SHALL allow at most one active live bot per exchange credential and SHALL also enforce the user, exchange, and effective-testnet slot rule. Active means not archived and status running/paused or desired status running. Creation and start SHALL lock the credential for the credential rule and the user for the slot rule. Live preflight SHALL report conflicts with credential labels and ids, and conflicts SHALL be operator-facing errors.

#### Scenario: Second live bot is rejected while one runs

- **WHEN** a user creates or starts a live bot and another non-archived live bot on the same credential is running
- **THEN** the request is rejected with an operator-facing error and no second bot is started

#### Scenario: In-flight start blocks a second start

- **WHEN** a live bot already has desired status running but the engine has not changed its status yet
- **THEN** a second start on the same credential is rejected

#### Scenario: Resuming the same paused bot is allowed

- **WHEN** a user starts a paused live bot and it is the only non-archived live bot on that credential
- **THEN** the start is allowed

#### Scenario: Stopped bot frees the credential

- **WHEN** the previous live bot on a credential is stopped or archived
- **THEN** another live bot on that credential may be created or started

#### Scenario: Paper bots are unaffected

- **WHEN** any number of paper bots exist on an exchange
- **THEN** the single-live-bot rule does not reject them

#### Scenario: Live bot without a credential is rejected

- **WHEN** a user creates a live bot without an exchange credential
- **THEN** creation is rejected with an operator-facing error

#### Scenario: Concurrent starts produce one winner

- **WHEN** two start requests for different live bots on the same credential run concurrently
- **THEN** the credential lock serializes them and exactly one succeeds

#### Scenario: Preflight reports a user-scope conflict
- **WHEN** live preflight runs and one user has two active live bots on different credentials with the same exchange and effective testnet mode
- **THEN** the preflight fails and names both credential labels and ids
