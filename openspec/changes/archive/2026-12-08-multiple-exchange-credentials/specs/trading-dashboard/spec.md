# Spec Delta

## ADDED Requirements

### Requirement: Credential selection on bot forms
The bot create and edit forms SHALL list the user's active credentials with label, exchange, and testnet or real status. Live mode SHALL require selecting one credential explicitly. When no credential is available, live creation SHALL be blocked with a link to Settings. The form SHALL state when the selected credential targets testnet.

#### Scenario: Form lists labeled credentials
- **WHEN** a user with several credentials opens the bot create form
- **THEN** each active credential is listed with its label, exchange, and testnet or real status

#### Scenario: Live mode requires a selection
- **WHEN** a user chooses live mode without selecting a credential
- **THEN** submission is rejected with an operator-facing error and no bot is created

#### Scenario: Testnet status is visible
- **WHEN** the user selects a credential whose `testnet` flag is true
- **THEN** the form states that orders will target the exchange testnet

#### Scenario: No credential blocks live creation
- **WHEN** a user has no active credential and chooses live mode
- **THEN** the form explains that a credential is required and links to the credentials page

#### Scenario: Bot views show the bound credential
- **WHEN** a user views a bot's detail or list entry
- **THEN** the bound credential's label and testnet or real status are shown without revealing secrets

#### Scenario: Revoked credentials are history only
- **WHEN** a user has revoked a credential
- **THEN** it is absent from the bot create and edit selectors but remains in the credentials list marked revoked with its label

### Requirement: Credential mutation feedback
The credentials page SHALL show server-side in-use, duplicate-label, and ownership errors next to the affected field or action. Successful save, relabel, or revocation SHALL be confirmed without displaying a secret.

#### Scenario: In-use mutation is explained
- **WHEN** a user tries to replace or revoke a credential that an active live bot uses
- **THEN** the page reports that the bot must be stopped first and the credential is unchanged

#### Scenario: Duplicate label is explained
- **WHEN** a user submits a label already used by another of their credentials
- **THEN** the error appears on the label field and no credential is saved

#### Scenario: Revocation is confirmed
- **WHEN** a user revokes an unused credential
- **THEN** the page confirms the revocation and shows the credential as revoked without revealing secrets

## MODIFIED Requirements

### Requirement: Exchange credentials management
The dashboard SHALL let a user add, relabel, replace, and revoke multiple exchange credentials for live trading from the Settings area. Each credential SHALL show a non-secret label, its exchange, testnet or real status, and a masked key. After saving, the secret SHALL be displayed only as a masked value and SHALL NOT be readable through the interface.

#### Scenario: Reach credentials from settings
- **WHEN** a user opens the Settings hub
- **THEN** a link to exchange credentials is available without typing a URL

#### Scenario: Save credentials
- **WHEN** a user saves valid exchange credentials with a label
- **THEN** the dashboard confirms the saved key in masked form and does not show the secret

#### Scenario: Save several credentials for one exchange
- **WHEN** a user saves a second Binance credential with a different label
- **THEN** both credentials are listed and neither is replaced

#### Scenario: Replace credentials
- **WHEN** a user saves new keys for an existing credential that no active live bot uses
- **THEN** that credential's keys are replaced and no longer used

#### Scenario: Relabel a credential
- **WHEN** a user changes only a credential's label, even while an active live bot is bound to it
- **THEN** the new label is shown and the stored keys and testnet flag are unchanged

#### Scenario: Revoke a credential
- **WHEN** a user revokes a credential that no active live bot uses
- **THEN** the credential is shown as revoked, is removed from bot-form selection, and its secrets are cleared

#### Scenario: In-use credential cannot have keys, testnet, or revocation changed
- **WHEN** a user tries to replace keys, change the testnet flag, or revoke a credential used by an active live bot
- **THEN** the request is rejected with an operator-facing error and the credential is unchanged
