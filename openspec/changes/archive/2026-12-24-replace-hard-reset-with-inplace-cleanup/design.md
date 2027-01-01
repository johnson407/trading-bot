# Design

## Context

Production deployments use a single NAS stack with persistent PostgreSQL, Redis, and application-storage volumes. Drill phases may use a dedicated non-production stack when the production stack holds real credentials. The prior runbook mandated a destructive `down -v` reset and `rm .env` after drills, which unnecessarily wiped preserved credentials and forced re-entry of real API keys.

## Goals / Non-Goals

- Goals: preserve production credentials, database volumes, `APP_KEY`, owner account, and risk limits; remove only drill/testnet state; keep the gate-closed safety boundary and authoritative preflight; keep dedicated drill-stack cleanup isolated.
- Non-Goals: weaken gate/sandbox/preflight/confirmation checks; preserve drill/testnet credentials or bot state; alter trading behavior, APIs, schema, or Compose topology.

## Decisions

- **In-place cleanup is the default after shared-stack drills:** edit `.env` in place, keep existing DB/Redis/internal-token/`APP_KEY` values, restore production URLs/`APP_ENV`/`APP_URL`, gate=false, sandbox=false, and recreate `app engine horizon scheduler nginx`.
- **Production volumes and `.env` are never removed:** only a dedicated drill-only stack may be torn down with `down -v` after evidence is copied. Production credentials/owner/risk limits are confirmed or preserved rather than recreated.
- **Baseline verification records actual counts:** brand-new baselines must be all zero; preserved production baselines record actual counts and verify zero running/paused bots, zero open local/exchange orders, zero testnet credentials, expected real credentials, and inventory reconciled/dust below `MIN_NOTIONAL`. Do not delete production data to force zeros.
- **Cleanup record replaces reset record:** `baseline-cleanup-record.md` captures cleanup method, preserved credentials/`APP_KEY`, production volume state (`none` removed), any dedicated drill-stack volumes removed, counts, config, image tag, watcher, and poll state.
- **Safety gate unchanged:** gate stays false until named go-live decision; authoritative `live:preflight --pre-enable` still runs on populated production baseline before enablement.

## Risks / Trade-offs

- Preserved database can retain production history, so cleanup must explicitly confirm no drill/testnet credentials, bots, orders, or stale inventory remain and that open orders are zero.
- An in-place production upgrade after an aborted canary relies on explicit cleanup verification instead of an empty database; the verification record must show actual counts and reconciliation.
- Dedicated drill stacks remain recommended whenever real credentials exist on production.

## Migration Plan

- Update `AGENTS.md`, runbook, deployment docs, deployment spec, and docs tests in one change.
- Archive the OpenSpec change after docs tests pass.
- Existing production stacks require no schema/data migration; run the documented in-place cleanup verification before any go-live decision.
