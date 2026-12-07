# Spec Delta

## ADDED Requirements

### Requirement: Multiple labeled exchange credentials
A user SHALL be able to store more than one credential for the same exchange. Each credential SHALL have a non-secret `label` that is unique per user, and the label SHALL be shown wherever the credential is listed or selected. Multiple credentials SHALL remain independently encrypted and masked.

#### Scenario: Save real and testnet keys for one exchange
- **WHEN** a user saves two Binance credentials with distinct labels and different `testnet` flags
- **THEN** both persist as separate credential rows and neither replaces the other

#### Scenario: Duplicate label is rejected
- **WHEN** a user saves a credential whose label is already used by that user
- **THEN** the request is rejected with a field-level validation error and no credential is created

#### Scenario: Listing hides secrets
- **WHEN** the credential list is rendered
- **THEN** each entry shows its label, exchange, testnet or real status, and masked key, and no API key, secret, or passphrase is readable

### Requirement: Explicit bot credential binding
Live bot creation SHALL require an explicit `exchange_credential_id` owned by the user and matching the bot's exchange; a credential change on update SHALL do the same, while an update that keeps the binding MAY omit it. The system SHALL NOT infer a credential by exchange. Creation, binding change, and start SHALL reject a missing, cross-user, mismatched, revoked, or empty-secret credential before any private call.

#### Scenario: Selected credential is bound
- **WHEN** a user creates a live bot with one of their Binance credentials selected
- **THEN** the bot stores that credential's identifier and the engine uses it for private operations

#### Scenario: No implicit first credential
- **WHEN** a user has two Binance credentials and creates a live bot without selecting one
- **THEN** creation is rejected with an operator-facing error rather than choosing a default

#### Scenario: Cross-user credential is rejected
- **WHEN** a user submits a credential identifier owned by another user
- **THEN** creation or update is rejected and no bot is saved

#### Scenario: Mismatched exchange is rejected
- **WHEN** a user selects a credential whose exchange differs from the bot's exchange
- **THEN** creation or update is rejected with a field-level error

#### Scenario: Paper bot may omit a credential
- **WHEN** a user creates a paper bot without selecting a credential
- **THEN** the bot is created and never sends a private or order-placing request to the exchange

#### Scenario: Unchanged binding may be omitted on update
- **WHEN** a user updates a live bot's capital or strategy without submitting `exchange_credential_id`
- **THEN** the update is accepted and the existing binding is unchanged

#### Scenario: Revoked credential blocks start
- **WHEN** a user starts a stopped live bot whose bound credential was revoked or has empty secret fields
- **THEN** the start is rejected before any private exchange or balance call and the bot remains stopped

### Requirement: Credential revocation
The system SHALL let a user revoke a credential. Revocation SHALL clear the API key, secret, and passphrase, set `revoked_at`, and keep the label so archived bots retain a readable reference. Revoked credentials SHALL NOT appear in selectors and SHALL NOT be usable for live operations. A credential still referenced by any bot SHALL NOT be hard-deleted.

#### Scenario: Revocation clears secrets and keeps the label
- **WHEN** a user revokes a credential
- **THEN** its stored key, secret, and passphrase are cleared, `revoked_at` is set, and the label remains readable

#### Scenario: Revoked credential is not selectable
- **WHEN** a user opens the bot form or the credential list
- **THEN** revoked credentials are absent from selection and marked as revoked in history views

#### Scenario: Unused credential may be deleted
- **WHEN** a user deletes a credential that no bot references
- **THEN** the credential row is removed

#### Scenario: Referenced credential cannot be deleted
- **WHEN** a user deletes a credential still referenced by a bot, including an archived bot
- **THEN** deletion is rejected with an operator-facing error and the row remains

### Requirement: Per-credential testnet routing
A bot's effective testnet mode SHALL be the selected credential's `testnet` flag OR the global `TRADING_EXCHANGE_SANDBOX` switch. A bot SHALL NOT store its own testnet flag. When the effective mode is testnet, private requests SHALL use the official testnet host and SHALL fail closed if a relay or custom base URL would rewrite them.

#### Scenario: Testnet credential routes to testnet
- **WHEN** a live bot's credential has `testnet = true` and the global sandbox switch is false
- **THEN** private order requests target the exchange testnet environment

#### Scenario: Global switch forces testnet
- **WHEN** the global sandbox switch is true and the bot's credential has `testnet = false`
- **THEN** private order requests still target the exchange testnet environment

#### Scenario: Real credential with sandbox off routes to production
- **WHEN** a live bot's credential has `testnet = false` and the global sandbox switch is false
- **THEN** private order requests target the production exchange environment

#### Scenario: Rewriting relay is refused
- **WHEN** testnet is effective and a configured base URL would send the request to a non-testnet host
- **THEN** the engine fails closed and sends no private request

### Requirement: Revoked or missing credentials fail closed
When a live bot's bound credential is missing, revoked, undecryptable, or has empty secret fields, the engine SHALL refuse private operations, pause the bot, and record a non-secret error. The engine SHALL NOT fall back to paper mode or to another credential for the same exchange.

#### Scenario: Credential revoked while a live bot runs
- **WHEN** the engine reloads a live bot whose credential is revoked or has empty secret fields
- **THEN** it places no private request, pauses the bot, and records a non-secret credential error

#### Scenario: No fallback credential
- **WHEN** a live bot's credential cannot be used and another credential exists for the same exchange
- **THEN** the engine does not switch to the other credential

## MODIFIED Requirements

### Requirement: Testnet support
The system SHALL allow a live-mode bot to target an exchange testnet or sandbox environment when the exchange supports one, using the `testnet` flag on the bot's explicitly bound credential and/or the global `TRADING_EXCHANGE_SANDBOX` switch. When the effective mode is testnet, the engine SHALL send private requests only to official testnet endpoints.

#### Scenario: Run against testnet
- **WHEN** a bot is configured for live mode with a testnet credential and the exchange supports testnet
- **THEN** order operations are sent to the exchange testnet environment

#### Scenario: Global switch applies to every bot
- **WHEN** the global sandbox switch is enabled
- **THEN** every live bot targets testnet regardless of its credential's `testnet` flag

#### Scenario: Unsupported testnet is rejected
- **WHEN** a live bot selects an exchange whose adapter has no testnet support and testnet is effective
- **THEN** the client construction fails closed and no private request is sent
