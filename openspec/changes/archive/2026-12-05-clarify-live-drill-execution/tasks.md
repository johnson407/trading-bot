# Tasks

## 1. Drill phase and go-live sequence

- [x] 1.0 Amend `AGENTS.md` **before any gate-true step**. Copy the exact
  scoped exception from `design.md` §Decision 5 without paraphrasing: gate true
  is allowed only during the pre-live drill phase, only with no real-money
  exchange credentials, no real exchange account, and no real-money portfolio,
  only with testnet-only credentials and sandbox true, and only until the hard
  reset. Confirm `AGENTS.md` remains in the proposal Impact and that the rule
  still forbids gate true in local development, automated tests, and the
  production stack before the named decision.
- [x] 1.1 Update the runbook introduction and non-negotiable rules to define the
  pre-live drill phase on the existing NAS stack, state its eligibility
  condition (no real-money exchange credentials, no real exchange account, no
  real-money portfolio; paper bots and the operator login are not real), state
  that the production baseline and canary keep the gate false until the named
  decision, and state that gate and sandbox settings are never committed. Scope
  the "only live-gate source" rule: the production `.env` is the only
  production gate source; during the drill phase the same `.env` is the only
  drill gate source and is true for that phase only; there is no separate gate
  or per-service override. Verify the rendered section names the drill phase and
  keeps the production gate-false rule.
- [x] 1.2 Rewrite the go-live sequence with the corrected order: (1) pre-drill
  baseline with the gate false and `live:preflight --pre-enable`; (2) drill
  phase and all 11 drills with evidence; (3) hard reset to a fresh production
  baseline with a reset record; (4) production owner, real credential, canary
  bot, and risk limits, then the authoritative `live:preflight --pre-enable` on
  the populated baseline; (5) named enablement decision, production enablement
  with sandbox false, default preflight, and canary. Update the numbered
  headings and the docs test's ordered assertions to match; do not preserve the
  old five headings if they no longer describe the sequence.
- [x] 1.3 Document the drill phase setup on the NAS stack: put
  `IMAGE_TAG=sha-<commit>` in the same `.env` because direct Compose commands do
  not inherit `deploy.sh`'s export, set `TRADING_LIVE_ENABLED=true` and
  `TRADING_EXCHANGE_SANDBOX=true`, use testnet-only credentials, point public
  market data at Binance testnet, create the primary drill user plus a second
  drill user and credential (one credential per user/exchange and one live bot
  per credential), funded testnet wallets, drill bots, and risk limits, and
  recreate the gate-reading services. Verify `credential.testnet = true`, no
  real exchange credential is present, free quote balance covers
  `capital_allocation`, and the app config and engine heartbeat both report live
  trading enabled. Verify sandbox three ways: `docker compose config` shows
  sandbox true for the engine, the app prints
  `config('trading.exchange.sandbox')` true, and
  `docker compose logs engine | grep exchange_sandbox` shows
  `exchange_sandbox=true`.
- [x] 1.4 Document the hard reset to the production baseline: stop the stack
  (`docker compose -f docker-compose.prod.yml down`), remove the PostgreSQL,
  Redis, and application-storage volumes and their database (`down -v` or
  explicit resolved volumes), remove the drill `.env` and any `.env.bak`, and
  write a **fresh production `.env` from the maintained NAS production
  template**, not a copy of the drill `.env`. If `.env.example` is used as the
  key list, replace every local default and do not treat it as the production
  baseline. Restore or omit every drill override: production market-data
  endpoints (`wss://stream.binance.com:9443/ws`,
  `https://api.binance.com`), `APP_ENV=production`, production `APP_URL`, and
  production mailer values. Set `IMAGE_TAG=sha-<commit>` in the fresh `.env` so
  direct Compose commands do not fall back to `latest`, and suspend the
  five-minute deploy poll with `.hold` cleared through the reset. Generate a new
  `APP_KEY` once with `printf 'base64:%s\n' "$(openssl rand -base64 32)"`
  (or a one-off `docker compose run --rm --no-deps app php artisan
  key:generate --show`), set the NAS `.env` to mode `600`, set
  `TRADING_LIVE_ENABLED=false` and `TRADING_EXCHANGE_SANDBOX=false`, and verify
  `docker compose config` shows the production endpoints, `APP_ENV`, `APP_URL`,
  gate, sandbox, and image tag before starting. Start fresh, verify no drill
  user, bot, order, credential, or portfolio row remains, and complete the reset
  fields. Keep evidence outside the reset path. Complete the separate
  authoritative-preflight record only after the bootstrap and mark it ready
  before enablement.
- [x] 1.5 Document the production bootstrap before the authoritative preflight:
  register the production owner account (registration or explicit first-account
  command), add the real Binance credential with `testnet = false`, fund it,
  create the canary bot in live mode with the chosen strategy and risk limits
  and the exact `<bot name> on <exchange>` creation confirmation, and do not
  start it. Record the non-secret credential label and bot name. Run
  `live:preflight --pre-enable` on this populated baseline and mark it
  authoritative. Complete the separate preflight record. Verify the first
  production account can log in, the credential is not testnet, the bot exists
  and is stopped, and starting it later requires the exact confirmation again.
- [x] 1.6 Update the enable-gate and canary sections to set
  `TRADING_LIVE_ENABLED=true` and `TRADING_EXCHANGE_SANDBOX=false`, recreate
  `app engine horizon scheduler`, and verify the application config, the engine
  startup log (`exchange_sandbox=false`), the canary credential
  (`testnet = false`), the engine public market-data endpoints, and the engine
  heartbeat before the default preflight. Verify the enabled-state commands
  print the expected gate and sandbox values and do not rely on the heartbeat
  for the sandbox. If the default preflight fails, set the gate false
  immediately and stop.
- [x] 1.7 Add a pre-drill checklist covering eligibility (no real-money
  credentials, account, or portfolio), canary image-tag match, testnet-only
  credentials, gate/sandbox values, sandbox verification, evidence path outside
  the reset path, free memory, NAS `.env` mode `600`, production-bootstrap plan,
  and the reset plan. Verify every checklist item has an observable command or
  UI check.

## 2. Drill induction recipes

- [x] 2.1 Add operator recipes for Start, Ladder placement, Fill, Partial fill,
  Cancel, Kill switch, Restart with resting orders, and Invalid credentials.
  Use a small second-account **limit IOC** counter-order at or through the bot's
  resting price for fill and partial fill; never use a market order. For Start,
  verify the gate/confirmation/funded-balance prerequisites and record the literal
  confirmation. Use a separate drill user for invalid credentials so the good
  credential is not replaced. Verify each recipe names its expected observation
  and artifact.
- [x] 2.2 Add the stale-feed recipe using closed public market-data endpoints
  (`wss://127.0.0.1:9/ws`, `https://127.0.0.1:9/api`), leaving the private order
  API reachable, and restoring the URLs afterwards. State the expected
  `tick_failure` pause after three consecutive failed ticks and the order
  cancellation. If a true `stale_tick` pause is required, document a
  scheduler-stall method or an exact tick interval where the 180s check fires
  before the third failure. Verify the recipe does not claim `stale_tick` under
  the default cadence, and resume the same bot or stop it before creating a
  replacement because a paused bot blocks a new live bot on that credential.
- [x] 2.3 Add the daily-loss recipe with stop-loss and take-profit unset, range
  guards outside the induced move, no unfilled lower grid buys, the smallest
  accepted daily-loss limit, one filled buy, and a second-account crossing
  **limit** order that moves the mark below average entry until the unrealized
  loss exceeds the limit. Use the second drill user's dedicated bot so a paused
  primary bot does not block creation. Verify the recipe expects `daily_loss` and
  `risk.daily_loss_limit`, not `protective_exit`, and verifies cancellation and
  inventory.
- [x] 2.4 Cross-check all 11 matrix rows against the induction recipes and the
  existing manual-flatten section. Verify no recipe uses a market order, blocks
  the private order API, or requires a real-money credential.
- [x] 2.5 Document how to recover a bot paused by the stale-feed or daily-loss
  drill: resume the same bot through the dashboard with the exact confirmation,
  or stop it before creating a replacement, because a paused bot blocks a new
  live bot on the same credential. Verify the runbook records the resume and does
  not imply safety pauses auto-resume.

## 3. Evidence identity

- [x] 3.1 Extend the evidence template with the drill name, UTC timestamp,
  operator, drill host and phase, image tag `sha-<commit>`, running image ID,
  exact confirmation text, live gate value, sandbox value, credential label(s)
  and testnet flag, induction method, expected and observed results, order and
  fill identifiers, artifact location, and pass or fail. Verify every field is
  present in the template.
- [x] 3.2 Add the exact-tag rule: evidence must come from the same
  `IMAGE_TAG=sha-<commit>` that will run the canary. Any new canary image tag
  requires **all 11 drills** to be repeated, and a change to the live-order path
  always produces a new canary tag. Verify the rule explains why the post-#58
  build cannot reuse the earlier `4b31e2f` evidence.
- [x] 3.3 Define the evidence bundle location outside the Compose project and
  its volumes, for example `/share/Docker/trading-bot-evidence/sha-<commit>/`,
  and the one-record-per-drill layout. Verify the location survives the hard
  reset, contains no secrets or production account data, and that
  `docker compose config` output is redacted in evidence.
- [x] 3.4 Add the hard-reset record: reset start and finish UTC, operator,
  resolved volumes removed, `APP_KEY` rotation yes/no (never the key),
  empty-state checks (no drill user, bot, order, credential, or portfolio),
  production `.env` values (gate false, sandbox false, production market data,
  `APP_ENV=production`, `APP_URL`, mailer, NAS mode `600`), `IMAGE_TAG` and
  running image, and deploy-poll state. Keep the authoritative preflight in a
  separate record completed after the bootstrap. Verify both records are complete
  before enablement.
- [x] 3.5 Record the production bootstrap evidence: non-secret credential label,
  canary bot name and stopped state, risk-limit values, the authoritative
  preflight command/exit/redacted output path, and population checked. Verify the
  evidence does not include account balances beyond the cap calculation or any
  secret.

## 4. Enforcement and deployment docs

- [x] 4.1 Extend `tests/Unit/LiveTradingDocsTest.php` with **section-scoped**
  assertions for the pre-live drill phase, the hard reset and its production
  `.env` values (production market data, `APP_ENV`, `APP_URL`, mailer, NAS
  `.env` mode `600`, `IMAGE_TAG=sha-<commit>`, removal of drill
  `.env`/`.env.bak`, deploy-poll suspension), the production bootstrap, the
  gate/sandbox sequence, each recipe's expected observation (`tick_failure`,
  `daily_loss`, `risk.daily_loss_limit`), the second drill user, the literal
  confirmation, the split reset and authoritative-preflight records, the running
  image, the one-time key rotation, and the exact-tag rule. Update the ordered
  headings to the new sequence. Verify the focused test passes.
- [x] 4.2 Update the live-trading section and verification checklist of
  `docs/deployment.md` to require the drill phase, the hard reset, the NAS
  `.env` mode `600`, `IMAGE_TAG` in both `.env` files, a suspended deploy poll,
  the pinned canary `sha-<commit>` tag, the production owner and canary
  credential/bot, the enabled engine with sandbox false, the production
  market-data endpoints, and the post-bootstrap preflight. State that
  `TRADING_LIVE_ENABLED=false` is required before deploy and after the hard
  reset, and is true only during the documented drill phase and after the named
  go-live decision. Verify the deployment docs still link to `live-trading.md`
  and keep the pre-enable/default preflight commands.
- [x] 4.3 Run the focused docs test with the project's test environment
  overrides and verify it passes:
  `docker compose exec -u www-data -e APP_ENV=testing -e DB_DATABASE=trading_bot_test -e CACHE_STORE=array -e QUEUE_CONNECTION=sync -e SESSION_DRIVER=array -e CONCURRENCY_DRIVER=sync app php artisan test --filter=LiveTradingDocsTest`.
- [x] 4.4 Run Pint on the changed PHP test file (or `--dirty` where Git is
  available) and verify it is formatted.

## 5. Validation and review

- [x] 5.1 Run `openspec validate clarify-live-drill-execution --strict` and
  verify it reports no errors or warnings.
- [x] 5.2 Review the full diff for gate-true values outside the intended
  runbook/design text, real credentials, account data, testnet market data left
  in production instructions, a `644` production `.env`, or changes outside
  docs/tests/specs/`AGENTS.md`. Verify the `AGENTS.md` exception is conditional
  and no application or engine code changed.
- [x] 5.3 Confirm the runbook sequence can be followed end to end on paper: the
  pre-live stack is eligible, the drill phase can start live testnet bots, the
  hard reset removes all drill state and testnet overrides, the production
  owner/credential/canary bot are created before the authoritative preflight,
  the enable step flips gate and sandbox together, and the canary evidence tag
  matches the production image.
- [x] 5.4 Send the revised bundle to the proposal reviewer and resolve any
  remaining findings before implementation.

## Workflow follow-up

- Update issue #57 with the corrected sequence, the pre-live drill/reset
  decision, and the production bootstrap step.
- After review and verification, merge the change and archive it with OpenSpec.
