# risk-controls Specification

## Purpose

Defines the safeguards that limit trading exposure, stop bots when losses exceed configured thresholds, and let a user immediately halt all trading.

## Requirements

### Requirement: Per-bot exposure limits

Each bot SHALL enforce a configured maximum position size and maximum number of open orders, independently of strategy behavior and the user interface. The maximum position size SHALL be a notional in the bot's quote asset. Projected position SHALL include the remaining notional of open and pending buys, and a sell SHALL be limited to base inventory not reserved by open sells. Concurrent ticks SHALL NOT reserve the same base inventory.

#### Scenario: Block an order above the position cap

- **WHEN** placing an order would take the bot's position above its configured maximum position size
- **THEN** the order is not placed and a risk event is recorded

#### Scenario: Block an order above the open-order cap

- **WHEN** placing an order would exceed the bot's configured maximum number of open orders
- **THEN** the order is not placed and a risk event is recorded

#### Scenario: Count open buys toward the position cap

- **WHEN** a bot already has open buy orders whose remaining notional plus its inventory would exceed the position cap
- **THEN** an additional buy that would cross the cap is not placed

#### Scenario: Compare notional in the bot's quote asset

- **WHEN** a `BNB/BTC` bot has a maximum position notional of `0.5`
- **THEN** the cap is compared against `0.5` BTC of projected notional and is never treated as `0.5` USDT

#### Scenario: Defer an uncovered sell

- **WHEN** a paper strategy requests a sell larger than the base inventory not reserved by open sells
- **THEN** the sell is not placed, the decision is reported as `risk.insufficient_inventory`, and no risk event is recorded for the expected deferral

#### Scenario: Serialize concurrent sell reservations

- **WHEN** two ticks attempt to sell against the same unreserved base inventory at the same time
- **THEN** only one order is created and the other intent is deferred

### Requirement: Daily loss limit

Each bot SHALL enforce a configured daily loss limit, and the account SHALL support a global daily loss limit. Enforcement SHALL run in the Go engine when a tick is evaluated. When realized plus unrealized loss for the current day reaches the applicable limit, the engine SHALL pause the affected bot, cancel its open orders, and record a risk event. Laravel SHALL store the configured limits and SHALL NOT compute or apply daily-loss pauses after cutover.

#### Scenario: Per-bot daily limit reached

- **WHEN** a bot's loss for the current day reaches its configured daily loss limit
- **THEN** that bot pauses and its open orders are canceled

#### Scenario: Global daily limit reached

- **WHEN** the account's loss for the current day reaches the global daily loss limit
- **THEN** every running bot pauses and their open orders are canceled

#### Scenario: Loss window reset

- **WHEN** the configured daily reset boundary passes
- **THEN** the day's loss total resets and paused bots remain paused until explicitly resumed

#### Scenario: Baseline for a bot without an override

- **WHEN** a bot has no explicit risk-limit override and the UTC day resets
- **THEN** that bot stores its own daily-loss baseline in its settings without overwriting the account baseline

### Requirement: Daily loss limit resolution

The engine SHALL resolve the effective daily-loss limit from an explicit bot-scope override first, then the account-scope row, then the built-in default, evaluating each column independently. It SHALL NOT place orders when the daily-loss limit or the account daily baseline cannot be read; it SHALL record a clear error for the bot instead.

#### Scenario: Bot override wins

- **WHEN** a bot has an explicit bot-scope daily-loss limit and the account also has a limit
- **THEN** the engine enforces the bot-scope limit

#### Scenario: NULL bot override falls back to the account limit

- **WHEN** a bot-scope row exists but its daily-loss limit is NULL and the account row has a limit
- **THEN** the engine enforces the account limit instead of the built-in default

#### Scenario: No configured limits fall back to the default

- **WHEN** neither a bot-scope nor an account-scope daily-loss limit is stored
- **THEN** the engine enforces the built-in default daily-loss limit

#### Scenario: Unreadable limit data fails closed

- **WHEN** the daily-loss limit or account daily baseline cannot be read from the database
- **THEN** the bot records an error and does not place orders on that tick

### Requirement: Kill-switch

The system SHALL provide an account-wide kill-switch that cancels the user's open orders and pauses those bots. Laravel SHALL write `desired_status` paused and publish `kill_switch`. The engine SHALL cancel without waiting for a tick and honor paused desired status at least once per second if the stream is down. If publish fails or the heartbeat is missing or expired, Laravel SHALL cancel live open orders in the same action via `CancelBotOrders` and SHALL NOT write `status` or `last_error`.

#### Scenario: Activate the kill-switch

- **WHEN** a user activates the kill-switch
- **THEN** all open orders for that user's bots are canceled and all of those bots are paused

#### Scenario: Kill-switch reports failures

- **WHEN** an open order cannot be canceled during a kill-switch
- **THEN** the failure is recorded per bot and surfaced to the user without stopping the rest of the cancellation work

#### Scenario: Kill-switch does not wait for a tick

- **WHEN** a user activates the kill-switch in the middle of a bot's tick interval
- **THEN** the engine begins cancellation immediately rather than waiting for the next tick

#### Scenario: Kill-switch cancels live orders when the engine is unavailable

- **WHEN** a user activates the kill-switch and the engine heartbeat is missing or expired, or publishing the command fails
- **THEN** Laravel still marks the bots' desired status paused and, in the same action, cancels open orders on that user's live bots, recording per-order failures without stopping the rest of the work

### Requirement: Live-mode safeguards

Live mode SHALL require an explicit confirmation that names the bot and the exchange, enforced by Laravel before a command is published. Before a live bot starts or places its first order, the engine SHALL verify that `TRADING_LIVE_ENABLED` is true and that the exchange reports sufficient balance; a closed gate or shortfall SHALL prevent the start. A closed live gate SHALL pause a live bot and SHALL NOT run it as paper.

#### Scenario: Confirm live mode

- **WHEN** a user switches a bot from paper to live mode
- **THEN** the system requires an explicit confirmation before the mode change is saved

#### Scenario: Insufficient balance

- **WHEN** a live bot is started but the exchange reports a balance below the configured capital allocation
- **THEN** the bot does not start and the shortfall is reported

#### Scenario: Closed live gate does not fall back to paper

- **WHEN** a live bot is running or is started and `TRADING_LIVE_ENABLED` is false
- **THEN** the engine does not place live orders and does not convert the bot to paper mode

### Requirement: Paper mode default

The system SHALL default every new bot to paper mode and SHALL require an explicit user action to enable live trading. No automated process SHALL promote a bot from paper to live mode.

#### Scenario: No automatic live promotion

- **WHEN** a paper bot meets its strategy conditions and runs successfully
- **THEN** it remains in paper mode until a user explicitly changes its mode

### Requirement: Risk events

Every limit breach, automatic pause, kill-switch action, and live-mode rejection SHALL be recorded as a risk event with the bot, the rule, the observed value, and the configured limit. Risk events SHALL be visible in the activity log. An expected inventory deferral SHALL NOT be recorded as a risk event.

#### Scenario: Record a limit breach

- **WHEN** an order is blocked by an exposure limit
- **THEN** a risk event records the bot, the limit, the observed value, and the configured threshold

#### Scenario: Do not record an expected deferral

- **WHEN** a sell is deferred because its base inventory is not yet available
- **THEN** no risk event is recorded

### Requirement: Live confirmation names bot and exchange

Creating or starting a live bot SHALL require an explicit confirmation phrase containing both the bot name and the exchange. The exact required phrase SHALL be `<bot name> on <exchange>`. The system SHALL reject a missing or mismatched phrase at creation and at start.

#### Scenario: Confirm a live bot at creation

- **WHEN** a user creates a live bot with the exact phrase `<bot name> on <exchange>`
- **THEN** the bot is created and remains subject to the live configuration gate

#### Scenario: Reject a live bot without confirmation

- **WHEN** a user submits a live bot with a missing or wrong confirmation phrase
- **THEN** the form reports a confirmation error and no bot is created

#### Scenario: Confirm starting a live bot

- **WHEN** a user starts a live bot and supplies the exact phrase
- **THEN** the start proceeds to the configuration gate and balance check

#### Scenario: Reject starting without the exchange

- **WHEN** a user starts a live bot with a confirmation that names only the bot
- **THEN** the start is rejected and the confirmation error is displayed

### Requirement: Live fill fees

Live fills SHALL record fee and fee asset from the venue trade, applying each trade once. Unreported fees fall back to the bot's fee rate; explicit zero stays zero; negative fees are rebates. A base-asset fee SHALL reduce base inventory (buys receive net base; sells dispose quantity plus fee), reduce realized P&L at fill price on buys and average-entry cost on sells, and increase fees paid at fill price. Quote fees keep existing behavior. Third-asset fees SHALL be recorded only.

#### Scenario: Record an exchange fee

- **WHEN** a live fill is synchronized and the exchange reports a fee in the quote asset
- **THEN** the fill stores that fee and realized profit and loss reflects it

#### Scenario: Fall back to the configured rate

- **WHEN** a live fill is synchronized and the venue reports no fee while the bot has a fee rate
- **THEN** the fee is computed from the filled notional and the bot fee rate

#### Scenario: Keep an explicit zero fee

- **WHEN** the exchange reports a fee of zero while the bot has a configured fee rate
- **THEN** the recorded fee is zero and no fallback is applied

#### Scenario: Credit a rebate

- **WHEN** the exchange reports a negative fee
- **THEN** realized profit and loss is increased by the rebate and fees paid is reduced

#### Scenario: Fee denominated in the base asset

- **WHEN** the exchange reports a fee in the base asset
- **THEN** the fill records the fee and its currency, base inventory reflects the fee (buys receive net base; sells dispose quantity plus fee), realized profit and loss is reduced at fill-price value on buys and average-entry cost on sells, and fees paid increases at fill-price value

#### Scenario: Fee denominated in a third asset

- **WHEN** the exchange reports a fee in an asset other than the base or quote asset
- **THEN** the fill records the fee and its currency, and base inventory, quote inventory, realized profit and loss, and fees paid are unchanged

### Requirement: Risk limit configuration

Account-scope risk limits SHALL apply to every bot that does not have an explicit per-bot override. A user SHALL be able to view and update the account limits from the Settings area. Legacy bot-scope rows created automatically for every bot SHALL be removed.

#### Scenario: Apply account limits to a bot without an override

- **WHEN** a bot has no explicit override and an order would exceed the account position or open-order limit
- **THEN** the order is blocked by the account limit

#### Scenario: Update account limits

- **WHEN** a user saves valid account limits from the Settings area
- **THEN** the new limits are stored and applied to every bot without an override

#### Scenario: Reject invalid limits

- **WHEN** a user submits a non-positive position or daily-loss limit, or an out-of-range open-order limit
- **THEN** the form reports validation errors and the stored limits are unchanged

### Requirement: Shared-account balance safety

When more than one live bot uses the same exchange credential, or the same user has multiple live bots without a credential, the system SHALL skip refreshing per-bot inventory from the whole-wallet balance and SHALL record why the sync was skipped. Reconciliation SHALL skip the whole-wallet balance comparison on the same condition.

#### Scenario: Skip shared-account balance sync

- **WHEN** scheduled balance synchronization runs and another live bot shares the account
- **THEN** the bot's inventory is left unchanged and a `bot.balance_sync_skipped` activity with `reason: shared_account` is recorded

#### Scenario: Reconcile a shared account

- **WHEN** a running live bot on a shared account is reconciled
- **THEN** the whole-wallet balance comparison is skipped and no reconciliation conflict is raised for the shared balance

### Requirement: Per-bot protective exits

Each bot SHALL support optional stop-loss, take-profit, and price-range exit rules. The Go engine SHALL evaluate them on every tick after the mark is updated and before daily-loss and strategy evaluation. A trigger SHALL pause the bot, cancel open and pending orders, record a risk event, and leave base inventory unchanged. Laravel SHALL store the configuration and SHALL NOT evaluate exits after cutover.

#### Scenario: Stop-loss triggers

- **WHEN** a bot holds base inventory and the mark price is at or below its average entry price reduced by the configured stop-loss percentage
- **THEN** the bot pauses, its open and pending orders are canceled, and a `risk.stop_loss_triggered` risk event records the observed price and configured threshold

#### Scenario: Take-profit triggers

- **WHEN** a bot holds base inventory and the mark price is at or above its average entry price increased by the configured take-profit percentage
- **THEN** the bot pauses, its open and pending orders are canceled, and a `risk.take_profit_triggered` risk event records the observed price and configured threshold

#### Scenario: Range exit triggers on either bound

- **WHEN** the mark price is at or below the configured range low or at or above the configured range high
- **THEN** the bot pauses, its open and pending orders are canceled, and a `risk.range_exit_triggered` risk event records the observed price and the crossed bound

#### Scenario: Rules do not trigger inside their thresholds

- **WHEN** every enabled rule is satisfied and the mark price is inside all configured thresholds
- **THEN** the bot remains running and the strategy is evaluated normally

#### Scenario: Stop-loss takes precedence over a range exit

- **WHEN** the mark price is below both the stop-loss threshold and the range low at the same evaluation
- **THEN** the bot pauses once and records the stop-loss event

#### Scenario: Disabled rules are ignored

- **WHEN** a bot has no configured exit rules, or a rule is blank
- **THEN** that rule does not trigger and the bot continues running

#### Scenario: Protective exit never liquidates inventory

- **WHEN** a protective exit pauses a bot that holds base inventory
- **THEN** the bot's base and quote inventory quantities are unchanged by the exit and only open orders are canceled

#### Scenario: Paused bot stays paused

- **WHEN** a bot has paused from a protective exit and the price remains beyond the threshold on later ticks
- **THEN** the bot does not resume automatically and does not place new orders

#### Scenario: Exit cancellation failure is reported

- **WHEN** an open order cannot be canceled while pausing for a protective exit
- **THEN** a `risk.exit_cancel_failed` risk event is recorded and the remaining orders are still canceled

#### Scenario: Resume while still beyond the threshold

- **WHEN** a user resumes a bot that is still beyond its protective-exit threshold
- **THEN** the engine pauses it again on the next tick

### Requirement: Protective exit configuration

A protective exit rule SHALL be optional and SHALL be disabled when its value is blank. Stop-loss and take-profit percentages SHALL be greater than zero and less than one hundred. Range bounds SHALL be positive, and a configured range low SHALL be less than its range high. Invalid rules SHALL NOT replace previously stored rules.

#### Scenario: Valid rules are accepted

- **WHEN** a user saves a stop-loss below one hundred percent, a positive take-profit, and a range whose low is below its high
- **THEN** the rules are stored for that bot and apply on its next tick

#### Scenario: Invalid rules are rejected

- **WHEN** a user submits a stop-loss of one hundred percent or more, a non-positive percentage or range bound, or a range low at or above its high
- **THEN** the request reports validation errors and the stored rules are unchanged

### Requirement: Per-order live risk gates

The engine SHALL apply the same runtime risk limits immediately before every live order place, not only at bot start. Default and production configuration SHALL leave `TRADING_LIVE_ENABLED` false unless an operator explicitly enables it for a named environment.

#### Scenario: Risk gates apply to each live place

- **WHEN** a running live bot attempts to place an order that would breach a risk limit
- **THEN** the engine blocks the place, does not send it to the exchange, and records a risk event

#### Scenario: Default live gate is closed

- **WHEN** the default or production composition starts without an explicit operator override
- **THEN** `TRADING_LIVE_ENABLED` is false

### Requirement: Automatic resume scope

Automatic resume SHALL apply only to a non-archived paper bot with a current, engine-recorded stale-tick pause. A live bot, a bot on an unsupported paper exchange, and a pause caused by a risk limit, protective exit, daily loss, kill-switch, reconciliation conflict, repeated tick failure, live-gate failure, strategy stop, or user action SHALL NOT resume automatically and SHALL remain paused until an operator explicitly resumes it.

#### Scenario: Risk-limit pause is not resumed

- **WHEN** a bot is paused by a risk limit and its desired status is running
- **THEN** it remains paused after an engine start and places no orders

#### Scenario: Protective-exit pause is not resumed

- **WHEN** a bot is paused by a stop-loss, take-profit, or range exit
- **THEN** it remains paused until an operator resumes it, even if the price later returns inside the threshold

#### Scenario: Daily-loss pause is not resumed

- **WHEN** a bot is paused by a per-bot or account daily-loss limit
- **THEN** it remains paused across the day reset and engine restarts until an operator resumes it

#### Scenario: Kill-switch pause is not resumed

- **WHEN** the kill-switch pauses bots
- **THEN** no bot resumes automatically, including after an engine restart

#### Scenario: Repeated tick-failure pause is not resumed

- **WHEN** a bot is paused after three consecutive tick failures
- **THEN** it remains paused until an operator resumes it

#### Scenario: Live bot is not resumed

- **WHEN** a live bot is paused with desired status running
- **THEN** it does not resume automatically on engine start and requires an explicit user start through the live checks

#### Scenario: Unsupported exchange is not resumed

- **WHEN** a paper bot uses an exchange the Go runtime does not support for paper trading
- **THEN** it does not resume automatically

#### Scenario: Only current stale pauses are eligible

- **WHEN** a paused paper bot with desired status running is evaluated for auto-resume
- **THEN** it resumes only when the recorded pause cause is a current stale-tick pause

### Requirement: Daily-loss baseline failures fail closed

The engine SHALL NOT place orders on a tick when it cannot read account realized profit and loss, when reading or writing an existing account-scope rollover baseline fails, or when it cannot persist a per-bot daily-loss baseline. A failed rollover SHALL NOT store a zero baseline and SHALL be retried on the next tick.

#### Scenario: Account loss read failure fails closed

- **WHEN** the account realized profit and loss query fails during daily-loss evaluation
- **THEN** the bot records the error and places no orders on that tick

#### Scenario: Rollover read failure does not store zero

- **WHEN** the account realized profit and loss cannot be read while rolling the UTC day
- **THEN** the stored account baseline is unchanged and the rollover is retried on the next tick

#### Scenario: Rollover persist failure retries

- **WHEN** the account baseline read succeeds but writing the new rollover day or baseline fails
- **THEN** the engine records the error, places no orders on that tick, and retries the rollover on the next tick

#### Scenario: A rollover already completed by another tick is not repeated

- **WHEN** another tick has already rolled the account baseline to the current UTC day
- **THEN** the zero-row rollover update is treated as success and this tick evaluates normally with the baseline it computed for this tick

#### Scenario: No account-scope row keeps the default in-memory baseline

- **WHEN** the user has no account-scope risk-limit row
- **THEN** the engine uses the built-in default account limit and the current realized total as an in-memory baseline, without persisting an account baseline

#### Scenario: Per-bot baseline persist failure fails closed

- **WHEN** the engine cannot persist a bot's new daily-loss baseline in its settings
- **THEN** the bot records the error and places no orders on that tick

### Requirement: Deduplicated invalid-order risk events

Invalid-order risk events SHALL exclude expected deferrals, including a live sell capped below venue minimums. Repeated invalid orders for the same bot during one placement attempt SHALL be recorded as at most one `risk.invalid_order` event with `orders_skipped` and a `reasons` breakdown. Repeats inside the cooldown window SHALL NOT create additional events while the bot remains running.

#### Scenario: Aggregate invalid orders in one tick

- **WHEN** several orders for one bot are skipped as invalid during the same placement attempt
- **THEN** one risk event records the total skipped count and the reasons

#### Scenario: One event carries the per-reason breakdown

- **WHEN** several skips in one attempt have different invalid-order reasons
- **THEN** the single `risk.invalid_order` event carries the total and one count per reason, with no separate event per reason

#### Scenario: Repeat inside the invalid-order cooldown is suppressed

- **WHEN** invalid orders recur on later ticks inside the cooldown window
- **THEN** no additional risk event is recorded

#### Scenario: Invalid-order cooldown expiry records a new event

- **WHEN** the cooldown window has elapsed and orders are still being skipped as invalid
- **THEN** a new aggregated risk event is recorded

#### Scenario: Failed event write allows a retry

- **WHEN** writing the aggregated invalid-order event fails
- **THEN** the cooldown reservation is released so a later attempt can record the event

#### Scenario: Expected capped-sell deferrals are excluded

- **WHEN** a live sell is skipped only because its capped quantity falls below the venue minimum amount or notional
- **THEN** the skip is not counted in `risk.invalid_order` and does not create that critical event

### Requirement: Deduplicated blocked-order risk events

Repeated order blocks for the same bot, reason, and placement attempt SHALL be aggregated into one risk event that includes the number of skipped orders. Repeats inside a cooldown window SHALL NOT create additional events.

#### Scenario: Aggregate blocked orders in one tick

- **WHEN** several orders for one bot are blocked by the position limit during the same placement attempt
- **THEN** one risk event records the block and the number of skipped orders

#### Scenario: Repeat inside the cooldown is suppressed

- **WHEN** the same position-limit block recurs on later ticks inside the cooldown window
- **THEN** no additional risk event is recorded

#### Scenario: Cooldown expiry records a new event

- **WHEN** the cooldown window has elapsed and the position-limit block is still present
- **THEN** a new aggregated risk event is recorded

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

### Requirement: Manual liquidation on safety pauses

Every automatic safety pause SHALL cancel pending, open, and partially filled orders and SHALL NOT submit a market or liquidation order. The covered causes SHALL be daily loss, protective exit, exchange failure threshold, repeated tick failure, stale tick, live gate, reconciliation conflict, strategy stop, unsupported exchange, and kill switch. Pausing SHALL NOT change base or quote inventory; inventory changes only from exchange fills. The operator SHALL flatten inventory manually.

#### Scenario: Daily-loss pause cancels without liquidating

- **WHEN** a bot pauses because the daily-loss limit is reached
- **THEN** pending, open, and partially filled orders are canceled, no market or liquidation order is submitted, and inventory is unchanged

#### Scenario: Kill switch cancels without liquidating

- **WHEN** the kill switch pauses a live bot with resting orders
- **THEN** those orders are canceled, no market or liquidation order is submitted, and inventory is unchanged

#### Scenario: Protective exit cancels without liquidating

- **WHEN** a stop-loss, take-profit, or range exit pauses a bot
- **THEN** its orders are canceled, no market or liquidation order is submitted, and inventory is unchanged

#### Scenario: Every automatic pause cause follows the policy

- **WHEN** a cause from daily loss, protective exit, exchange failure threshold, repeated tick failure, stale tick, live gate, reconciliation conflict, strategy stop, unsupported exchange, or kill switch pauses a bot
- **THEN** the pause cancels pending, open, and partially filled orders and submits no market or liquidation order

#### Scenario: Partial fills are canceled and retained

- **WHEN** an order has partially filled before a safety pause
- **THEN** the remaining order is canceled, the filled quantity remains in inventory, and no compensating market order is submitted

#### Scenario: No automatic liquidation path exists

- **WHEN** any safety pause path runs against a recording exchange fake
- **THEN** the exchange records zero market or liquidation orders and the bot's base and quote inventory are unchanged

#### Scenario: Operator flattens manually

- **WHEN** a safety pause leaves live inventory open
- **THEN** the operator follows the runbook's manual flatten steps, verifies the exchange balance, and records the evidence

### Requirement: Risk-limit quote-asset labeling

A per-bot risk surface SHALL label the bot's quote asset. The account-scope risk-limit form SHALL state that the numeric value is applied separately in each bot's quote asset and SHALL NOT display a single asset label or convert between assets.

#### Scenario: Show the quote asset on a bot

- **WHEN** a bot's risk summary displays a position or daily-loss limit
- **THEN** it names that bot's quote asset as the asset the numeric value applies to

#### Scenario: Account form stays neutral

- **WHEN** the account-scope risk-limit form displays a position or daily-loss limit
- **THEN** it states that the value is applied separately in each bot's quote asset and does not display a single asset label

#### Scenario: Mixed quote assets remain distinct

- **WHEN** an account has bots quoted in `USDT` and in `BTC`
- **THEN** each bot's risk summary shows the limit in that bot's own quote asset and no limit is converted between the two assets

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

### Requirement: Credential mutation blocked while a live bot is active or has open orders
Replacing keys, changing the `testnet` flag, revoking, or deleting a credential SHALL be rejected while a non-archived live bot bound to it is active, or while one still has pending, open, or partially filled orders even after stopping. The mutation SHALL lock the credential row in the same transaction. The error SHALL be operator-facing and the credential SHALL remain unchanged.

#### Scenario: Replace is rejected while a bot runs
- **WHEN** a user saves new keys for a credential used by a running live bot
- **THEN** the request is rejected and the stored keys are unchanged

#### Scenario: Testnet flag cannot flip under an active bot
- **WHEN** a user changes a credential's `testnet` flag while a paused live bot is bound to it
- **THEN** the request is rejected and the flag is unchanged

#### Scenario: Revocation is rejected while a bot is active
- **WHEN** a user revokes a credential whose bot has desired status running
- **THEN** revocation is rejected and the secrets and row remain

#### Scenario: Outstanding orders block mutation after stop
- **WHEN** a stopped live bot bound to the credential still has a pending, open, or partially filled order
- **THEN** replacing keys, changing the testnet flag, or revoking the credential is rejected until the engine has canceled those orders

#### Scenario: Relabeling is allowed
- **WHEN** a user changes only the label of a credential used by an active live bot
- **THEN** the label changes and the keys and testnet flag are unchanged

#### Scenario: Stopped bot with no open orders frees mutation
- **WHEN** every bot bound to the credential is stopped or archived and no bound live bot has pending, open, or partially filled orders
- **THEN** the user may replace keys, change the testnet flag, or revoke it

#### Scenario: Concurrent mutation and start cannot both win
- **WHEN** a credential mutation and a live start on that credential run concurrently
- **THEN** the start re-reads the credential after locking it and rejects the start with an operator-facing retry error if the key, `testnet` flag, or `revoked_at` changed after the confirmation and balance checks, so the bot never binds to a credential it did not validate

### Requirement: Live bot credential change requires a stopped bot without fills
Changing the credential bound to a live bot SHALL be rejected unless the bot is stopped, has no pending, open, or partially filled orders, and has no fills. A bot with any filled quantity SHALL require a new bot for the replacement credential because the system does not reconcile inventory across accounts. The new credential SHALL belong to the user, match the bot's exchange, and not be revoked. The next start SHALL repeat the confirmation, live gate, and balance checks.

#### Scenario: Active bot cannot change credential
- **WHEN** a user edits a running or paused live bot to select a different credential
- **THEN** the update is rejected and the existing binding is unchanged

#### Scenario: Outstanding orders block a credential change
- **WHEN** a user edits a stopped live bot that still has a pending, open, or partially filled order to select a different credential
- **THEN** the update is rejected and the existing binding is unchanged

#### Scenario: Bot with fills must be replaced
- **WHEN** a user edits a stopped live bot that has any filled quantity to select a different credential
- **THEN** the update is rejected with an operator-facing error that a new bot is required

#### Scenario: Stopped bot without fills may change credential
- **WHEN** a user edits a stopped live bot with no fills and no pending, open, or partially filled orders and selects another valid credential
- **THEN** the binding changes and no engine command runs until the user starts the bot again

#### Scenario: Invalid replacement is rejected
- **WHEN** a user selects a revoked, cross-user, or mismatched-exchange credential for a stopped live bot
- **THEN** the update is rejected with an operator-facing error

#### Scenario: Restart repeats live checks
- **WHEN** the user starts the bot after changing its credential
- **THEN** the confirmation phrase, live gate, and balance check run again for the newly bound credential

### Requirement: Live sell quantity bounds

A live sell SHALL be capped to the lesser of local unreserved base after fees and venue free base minus sells placed earlier in the batch, floored to venue step, and skipped below minimums; unreadable venue balance defers sells without submitting a sell. A capped sell with a positive quantity skipped below venue minimums is an expected deferral recorded as throttled warning activity, not a critical invalid order; a cap that rounds to zero remains a silent deferral.

#### Scenario: Cap an oversized live sell

- **WHEN** a live sell intent exceeds the lesser of local unreserved base after fees and venue free base minus sells placed earlier in the batch
- **THEN** the submitted quantity is capped down to that bound and floored to the venue amount step instead of submitting the full intent

#### Scenario: Skip a live sell below venue minimums

- **WHEN** a capped live sell quantity is positive but falls below the venue minimum amount or notional
- **THEN** no sell is submitted, no rejected order is created, and no critical `risk.invalid_order` event is recorded

#### Scenario: Capped sell rounded to zero stays silent

- **WHEN** the available-base cap floors a live sell quantity to zero
- **THEN** no sell is submitted, no rejected order is created, no `risk.invalid_order` event is recorded, and no `order.sell_deferred` activity entry is recorded

#### Scenario: Throttle capped-sell deferral activity

- **WHEN** positive capped live sells continue to be deferred below venue minimums across ticks inside the deferral cooldown window
- **THEN** one aggregated warning `order.sell_deferred` activity entry is recorded for the window with the deferred count and reasons, and later deferrals inside the window add no additional entry

#### Scenario: Deferral cooldown expiry records a new entry

- **WHEN** the deferral cooldown window has elapsed and positive capped live sells are still being deferred below venue minimums
- **THEN** a new aggregated warning `order.sell_deferred` activity entry is recorded

#### Scenario: Failed deferral activity write allows a retry

- **WHEN** writing the aggregated `order.sell_deferred` activity entry fails
- **THEN** the cooldown reservation is released so a later attempt can record the warning

#### Scenario: Uncapped sell below minimums remains invalid

- **WHEN** a live sell intent whose quantity was not reduced by the inventory cap is already below the venue minimum amount or notional
- **THEN** the skip remains an invalid order counted toward `risk.invalid_order`

#### Scenario: Unreadable venue balance defers sells

- **WHEN** the live placement pass cannot read the venue free base balance
- **THEN** no sell is submitted in that pass
