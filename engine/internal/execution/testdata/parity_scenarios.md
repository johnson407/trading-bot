# Engine parity scenarios

These are the executable cases the execution-parity suite covers. Each row
names the shared input and the decision each mode must reach. The JSON fixtures
live beside the kernel tests and the DB-backed case runs under `make parity`.

Format: amounts are decimal strings; `Q` is the bot's free quote inventory and
`fee` is the bot fee rate. Live consumes venue fills, so live matching rows are
replaced by a venue-reported fill with the same price, quantity, and
quote-equivalent fee.

## Order admission

| Case | Inputs | Expected decision |
| --- | --- | --- |
| Inside every limit | `Q=1000`, open buys none, candidate buy `price=100, qty=1, fee=0.1`, position notional `100`, max `1000`, open orders `0/20` | Accept in live, paper, replay |
| Buy exceeds available capital | `Q=100`, open buys none, candidate buy `price=100, qty=1, fee=0.1` | Reject with `capital` in live, paper, replay |
| Resting buy fees are reserved | `Q=200`, resting buy `price=100, qty=1, fee=0.1`, candidate buy `price=100, qty=1, fee=0.1` | Reject with `capital` because `100 + 0.1 + 100 + 0.1 > 200` |
| Position notional exceeded | open position notional `950`, max `1000`, candidate buy adds `100` | Reject with `position_notional` in all modes |
| Open-order cap reached | `20` open orders, max `20`, candidate order | Reject with `open_order_cap` in all modes |

## Risk pause

| Case | Inputs | Expected decision |
| --- | --- | --- |
| Daily loss pauses rather than rejects | day-start realized `0`, current realized `-100`, limit `100`, one open order | Live/paper pause, cancel the order, write a risk event; replay ends in `risk_pause`, cancels simulated order, writes nothing |
| Account limit affects every bot | two running bots, account loss at limit | Both live/paper bots pause and cancel; replay has no account limit |
| Protective exit triggers | base inventory positive, stop-loss/take-profit/range rule fires | Live/paper pause and cancel; replay ends in the matching terminal exit outcome without persistence |

## Fill matching

| Case | Inputs | Expected decision |
| --- | --- | --- |
| Buy limit crossed | open buy `100 x 1`, observed `95` | Fill `1` at `95` in paper and replay; live uses the venue fill at `95` |
| Sell limit crossed | open sell `110 x 1`, observed `115` | Fill `1` at `115` in paper and replay; live uses the venue fill at `115` |
| Gap through a buy | open buy `100 x 1`, observed `80` | Fill `1` at `80`, not `100` |
| No cross | open buy `100`, open sell `110`, observed `105` | No fill in either simulator |
| Fee applied identically | fill `95 x 1`, fee rate `0.001` | Fee `0.095` in quote terms; same accounting result in paper and replay |

## Grid synchronization

| Case | Inputs | Expected decision |
| --- | --- | --- |
| Matching ladder | current grid center `100`, arithmetic spacing `10`, 2 levels per side, orders already at `90, 110` | No placement, no cancellation in any mode |
| Changed ladder | current grid as above, desired center `100`, spacing `20` | Cancel every open order from the replaced grid, then place the new armed levels |
| Shared level after replacement | open order at `90`; desired ladder still contains `90` | Cancel the old order with the replaced grid and place a new armed order at `90` |

## Portfolio accounting

| Case | Inputs | Expected decision |
| --- | --- | --- |
| Buy then sell | buy `100 x 1` fee `0.1`, sell `110 x 1` fee `0.11`, flat start `Q=1000` | Base `0`, quote `1009.79`, average entry `0` after flat, realized `9.79` in all modes |
| Paper and replay start flat | allocated capital `1000` | Base `0`, quote `1000`, average entry `0` |
| Live loaded inventory | bot row quote `1000`, base `0`; venue balance check | Start from the loaded inventory, not a separate venue snapshot; the free-quote check still runs |
| Fees reduce profit | same round trip with fee rate `0` and `0.001` | The fee-bearing run reports lower realized profit by the quote-equivalent fees |

## Strategy resolution

| Case | Inputs | Expected decision |
| --- | --- | --- |
| Known key | `strategy_key=simple-grid` | Runtime and replay both initialize the registered strategy |
| Unknown key | `strategy_key=not-a-strategy` | Runtime and replay both fail with the same unknown-strategy error |
