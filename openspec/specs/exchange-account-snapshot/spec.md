# exchange-account-snapshot Specification

## Purpose

Provide a credential-scoped, read-only view of an exchange account's active spot markets and balances, and use it to assist—not replace—the existing bot-creation validation and live-start safety.

## Requirements

### Requirement: Owner-scoped read-only account snapshot

The system SHALL provide a credential-scoped, read-only snapshot containing active spot markets, symbol metadata, free/used/total balances, credential testnet provenance, capture time, and truncation state. Only the credential owner may read it. Responses SHALL exclude keys, secrets, and unsanitized exchange payloads. A missing credential SHALL produce no balance snapshot; a paper bot SHALL never seed capital or P&L from a live balance.

#### Scenario: Owner reads the account snapshot

- **WHEN** the credential owner requests the snapshot
- **THEN** the response contains active spot markets with precision and nullable minimums, balances, the credential's testnet flag, and a UTC capture time

#### Scenario: Non-owner is denied

- **WHEN** another authenticated user requests the snapshot
- **THEN** the request is denied without exposing markets, balances, or credential details

#### Scenario: Missing credential has no balance snapshot

- **WHEN** no exchange credential exists for the selected exchange
- **THEN** no real balance snapshot is returned and the UI treats balances as unavailable

#### Scenario: Paper mode shows balances as reference only

- **WHEN** the user is creating a paper bot while a live snapshot is available
- **THEN** balances are labelled as reference only and never seed capital or P&L

#### Scenario: Secrets are never exposed

- **WHEN** a snapshot or permission failure is returned
- **THEN** API keys, secrets, passphrases, and raw exchange error bodies are absent

#### Scenario: Unknown minimums stay unknown

- **WHEN** the exchange does not report a minimum amount or notional
- **THEN** the snapshot returns null for that minimum rather than zero

### Requirement: Snapshot freshness and failure handling

Snapshots SHALL be stored for 300 seconds and fresh for 30 seconds. After freshness, at most one refresh SHALL be attempted per 10-second cooldown; before that, return stale or unavailable with `retry_after_seconds` and no exchange call. Market lists SHALL cap at 300 entries with a truncation flag. Failures SHALL return unavailable or bounded stale data, never zero balances. Credential rotation or deletion SHALL invalidate cached data. Requests SHALL use the `account-snapshot` limiter.

#### Scenario: Fresh cache avoids an exchange call

- **WHEN** a snapshot exists inside its cache TTL
- **THEN** the cached snapshot is returned without calling the exchange

#### Scenario: Refresh inside cooldown is rejected without an exchange call

- **WHEN** a refresh is requested before the 10-second cooldown expires
- **THEN** the cached snapshot is returned with `retry_after_seconds` and the exchange is not called

#### Scenario: Cold cache inside cooldown is unavailable

- **WHEN** a refresh is requested with no cached snapshot and the cooldown is still active
- **THEN** the response is explicitly unavailable with `retry_after_seconds` and the exchange is not called

#### Scenario: Partial snapshot is explicit

- **WHEN** markets load but the balance read fails
- **THEN** markets are returned with balances marked unavailable rather than zero

#### Scenario: Bounded stale fallback

- **WHEN** a refresh fails but a cached snapshot is no older than 300 seconds
- **THEN** the stale snapshot is returned with its capture time and a stale indicator

#### Scenario: Expired snapshot is unavailable

- **WHEN** a refresh fails and the cached snapshot is older than 300 seconds
- **THEN** the response is explicitly unavailable and does not report zero balances

#### Scenario: Credential rotation or deletion invalidates cache

- **WHEN** a credential's keys or testnet setting change, or the credential is deleted
- **THEN** subsequent snapshot reads cannot return data captured under the previous credential state

#### Scenario: Market list is bounded

- **WHEN** the exchange reports more than 300 active spot markets
- **THEN** the snapshot returns 300 deterministically ordered markets and `truncated: true`

### Requirement: Live-mode capital prefill

Capital prefill SHALL apply only when creating a live bot. It SHALL use the selected symbol's quote asset free balance and compute `max(0, free_quote * (1 - reserve_percent / 100) - reserve_min_quote)`. It SHALL display the result at the quote asset's amount precision and submit the exact raw amount. Paper and backtest-derived capital SHALL NOT use exchange balance. Missing or non-positive balance SHALL keep the current value. User-edited or source-run capital SHALL not be overwritten.

#### Scenario: Live prefill applies the reserve

- **WHEN** live creation has `1000` free `USDT`, a 2 percent reserve, and a zero absolute floor
- **THEN** the displayed prefill is `980.00` and the submitted value preserves the exact computed amount

#### Scenario: BTC-quoted prefill keeps its precision

- **WHEN** live creation for `BNB/BTC` has `0.05` free `BTC`, a 2 percent reserve, and a zero absolute floor
- **THEN** the displayed prefill is `0.049` and the submitted value preserves the exact computed amount

#### Scenario: Tiny BTC-quoted prefill is not zero

- **WHEN** the computed prefill is `0.004923` BTC
- **THEN** the field shows `0.004923` rather than `0.00`

#### Scenario: Paper creation is not seeded from the exchange

- **WHEN** the user creates a paper bot while balances are available
- **THEN** capital keeps its normal or source-derived value and is not replaced by the exchange balance

#### Scenario: Switching from live to paper restores untouched capital

- **WHEN** the user receives a live prefill, leaves it untouched, and switches to paper
- **THEN** the previous paper or source-derived capital is restored and a user-edited value is never reverted

#### Scenario: Missing quote balance leaves capital unchanged

- **WHEN** the snapshot has no free balance for the selected symbol's quote asset, or the amount is not positive
- **THEN** the current capital value is kept and the UI states that no usable free quote balance is available

#### Scenario: User-edited or source-derived capital is preserved

- **WHEN** the user has edited capital or creation comes from a backtest source
- **THEN** snapshot prefill does not overwrite that value

#### Scenario: Display and submit preserve precision

- **WHEN** the prefill is displayed
- **THEN** it uses the quote-aware monetary formatter with the quote asset's amount precision and submits the untouched raw value rather than the rounded display value

### Requirement: Create-page symbol assistance and fallbacks

Snapshot symbols SHALL be offered only when the snapshot is usable and a source run does not lock the symbol. Manual `BASE/QUOTE` entry SHALL remain available. A cold cache, unavailable snapshot, or symbol absent from the snapshot SHALL fall back to manual entry without blocking paper creation. The plan evaluator and live-start guard SHALL remain authoritative.

#### Scenario: Snapshot symbols are offered when usable

- **WHEN** a usable snapshot is available and no source run locks the symbol
- **THEN** the create page offers the snapshot's active spot symbols

#### Scenario: Create page lists only owner credentials

- **WHEN** the create page loads
- **THEN** it receives only the owner's credential ids, exchanges, and testnet flags, with no keys or secrets, so it can request the snapshot for the selected exchange

#### Scenario: Source-run symbol wins

- **WHEN** creation comes from a backtest source run
- **THEN** the source symbol is used even if it is absent from the snapshot or the snapshot is unavailable

#### Scenario: Manual symbol remains available

- **WHEN** the snapshot is cold, unavailable, or does not contain the desired symbol
- **THEN** the user can still enter a `BASE/QUOTE` symbol and create a paper bot

#### Scenario: Snapshot assistance cannot bypass validation

- **WHEN** a snapshot provides a symbol, market metadata, or a suggested capital amount
- **THEN** the plan evaluator and `LiveModeGuard` still decide whether the bot can be created or started

### Requirement: Balance context and permissions

Balances SHALL be labelled whole-account. Testnet provenance SHALL come from the credential and be labelled sandbox funds. Read-only keys MAY power discovery; live trading SHALL still require trade permission with withdrawals disabled. Permission failures SHALL be sanitized. The create page SHALL show the one-live-bot-per-credential and shared whole-account context.

#### Scenario: Whole-account balance is labelled

- **WHEN** balances are displayed
- **THEN** they are identified as whole-account balances, not balances reserved for one bot

#### Scenario: Testnet funds are labelled sandbox

- **WHEN** the credential is a testnet credential
- **THEN** its balances are labelled sandbox funds and are not presented as production funds

#### Scenario: Read-only keys support discovery

- **WHEN** the credential has read-only permission
- **THEN** market and balance discovery can still succeed

#### Scenario: Live trading still requires trade permission

- **WHEN** a user attempts to start a live bot
- **THEN** discovery permissions alone are insufficient and the existing trade-permission and withdrawals-disabled requirements still apply

#### Scenario: Permission failure is sanitized

- **WHEN** the exchange rejects the balance request for insufficient permission
- **THEN** the UI receives a sanitized unavailable result with remediation and no raw exchange error or secret

#### Scenario: Shared-wallet context is visible

- **WHEN** the create page shows a live credential
- **THEN** it states that the balance is shared and that only one active live bot may use that credential
