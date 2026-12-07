<?php

namespace App\Actions;

use App\Domain\Activity\ActivityRecorder;
use App\Domain\Bot\BotEditDiff;
use App\Domain\Bot\BotUpdateProposal;
use App\Domain\Bot\Enums\BotStatus;
use App\Domain\Risk\LiveCredentialPolicy;
use App\Models\Bot;
use App\Models\ExchangeCredential;
use App\Models\User;
use App\Services\Engine\CommandPublisher;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Validation\ValidationException;
use InvalidArgumentException;
use Throwable;

class UpdateBot
{
    public function __construct(
        private readonly ActivityRecorder $activity,
        private readonly CommandPublisher $commands,
        private readonly LiveCredentialPolicy $liveCredentials,
    ) {}

    public function handle(Bot $bot, User $actor, BotUpdateInput $input): BotUpdateOutcome
    {
        if ($input->tickIntervalProvided && $input->tickIntervalSeconds === null) {
            throw new InvalidArgumentException('A provided tick interval must not be null.');
        }

        $outcome = DB::transaction(function () use ($bot, $actor, $input): BotUpdateOutcome {
            // Lock order is users -> bots -> exchange_credentials everywhere.
            User::query()->whereKey($actor->id)->lockForUpdate()->first();

            /** @var Bot $locked */
            $locked = Bot::query()->lockForUpdate()->findOrFail($bot->getKey());

            abort_unless($actor->can('update', $locked), 403);

            $credentialChanged = $input->exchangeCredentialIdProvided
                && (int) ($input->exchangeCredentialId ?? 0) !== (int) ($locked->exchange_credential_id ?? 0);

            if ($credentialChanged) {
                $newCredential = $input->exchangeCredentialId !== null
                    ? ExchangeCredential::query()->whereKey($input->exchangeCredentialId)->lockForUpdate()->first()
                    : null;

                if ($locked->isLive()) {
                    $this->liveCredentials->assertCanBind($actor, $newCredential, $locked->exchange, $locked->mode->value);
                    $this->assertCredentialSwapAllowed($locked);
                } elseif ($newCredential instanceof ExchangeCredential && $newCredential->user_id !== $actor->id) {
                    throw ValidationException::withMessages([
                        'exchange_credential_id' => 'The selected credential belongs to another user.',
                    ]);
                }
            }

            $runningPaper = $locked->status === BotStatus::Running && ! $locked->isLive();

            if ($runningPaper && ! $input->confirmRunningEdit) {
                throw ValidationException::withMessages([
                    'confirm_running_edit' => 'Confirm the effect of saving changes to a running paper bot: structural or capital changes cancel open orders and rebuild the ladder.',
                ]);
            }

            $feeRate = $input->feeRateProvided
                ? ($input->feeRate ?? '0')
                : (string) $locked->fee_rate;

            $proposed = BotUpdateProposal::build(
                name: $input->name,
                capitalAllocation: $input->capitalAllocation,
                feeRate: $feeRate,
                tickIntervalSeconds: $input->tickIntervalProvided
                    ? (int) $input->tickIntervalSeconds
                    : (int) $locked->tick_interval_seconds,
                configuration: $input->configuration,
            );
            $proposed['exchange_credential_id'] = $input->exchangeCredentialIdProvided
                ? $input->exchangeCredentialId
                : $locked->exchange_credential_id;

            $config = $locked->strategyConfig()->first();
            $locked->setRelation('strategyConfig', $config);

            $currentConfiguration = data_get($config, 'configuration', []);
            if (! is_array($currentConfiguration)) {
                $currentConfiguration = [];
            }

            $configurationChanged = BotEditDiff::configurationsDiffer($currentConfiguration, $proposed['configuration']);

            $diff = BotEditDiff::between($locked, $proposed);

            $strategyStructural = $configurationChanged;
            $capitalChange = false;

            foreach ($diff as $change) {
                if ($change['key'] === 'capital_allocation') {
                    $capitalChange = true;
                }

                if (str_starts_with($change['key'], 'strategy.')) {
                    $strategyStructural = true;
                }
            }

            if ($diff === [] && ! $locked->reconcile_pending && ! $locked->strategy_reset_pending) {
                return BotUpdateOutcome::Noop;
            }

            if ($diff !== []) {
                $attributes = [
                    'name' => $proposed['name'],
                    'capital_allocation' => $proposed['capital_allocation'],
                ];

                if ($input->feeRateProvided) {
                    $attributes['fee_rate'] = $feeRate;
                }

                if ($input->tickIntervalProvided) {
                    $attributes['tick_interval_seconds'] = $proposed['tick_interval_seconds'];
                }

                if ($input->exchangeCredentialIdProvided) {
                    $attributes['exchange_credential_id'] = $input->exchangeCredentialId;
                }

                $locked->update($attributes);
            }

            if ($strategyStructural) {
                $config ??= $locked->strategyConfig()->firstOrCreate(
                    ['bot_id' => $locked->id],
                    ['strategy_key' => $locked->strategy_key, 'configuration' => [], 'state_version' => 1],
                );

                $config->configuration = $proposed['configuration'];
                $config->save();
            }

            $reconcile = false;
            $strategyReset = false;

            if ($runningPaper) {
                if ($strategyStructural || $capitalChange || $locked->reconcile_pending) {
                    $locked->forceFill(['reconcile_pending' => true])->save();
                    $reconcile = true;
                }
            } else {
                if ($strategyStructural) {
                    $locked->forceFill(['strategy_reset_pending' => true])->save();
                }

                $strategyReset = $strategyStructural || (bool) $locked->strategy_reset_pending;
            }

            if ($diff !== [] || $reconcile || $strategyReset) {
                $this->activity->recordUser('bot.updated', "Bot {$locked->name} updated", $locked, $actor, [
                    'strategy' => $locked->strategy_key,
                    'symbol' => $locked->symbol,
                    'diff' => $diff,
                    'strategy_reset' => $strategyReset || $reconcile,
                    'reconcile' => $reconcile,
                ]);
            }

            if ($reconcile) {
                return BotUpdateOutcome::Reconcile;
            }

            if ($strategyReset) {
                return BotUpdateOutcome::StrategyReset;
            }

            return BotUpdateOutcome::Updated;
        });

        if ($outcome === BotUpdateOutcome::Noop) {
            return $outcome;
        }

        if ($outcome === BotUpdateOutcome::Reconcile) {
            try {
                $this->commands->publish('bot.config', $actor->id, $bot->getKey(), [
                    'strategy_reset' => true,
                    'reconcile' => true,
                ]);
            } catch (Throwable $exception) {
                Log::warning('bot.config reconcile publish failed', [
                    'bot_id' => $bot->getKey(),
                    'error_type' => $exception::class,
                ]);

                return BotUpdateOutcome::ReconcilePublishFailed;
            }

            return $outcome;
        }

        if ($outcome === BotUpdateOutcome::StrategyReset) {
            try {
                $this->commands->publish('bot.config', $actor->id, $bot->getKey(), ['strategy_reset' => true]);
            } catch (Throwable $exception) {
                Bot::query()
                    ->whereKey($bot->getKey())
                    ->update(['strategy_reset_pending' => true]);

                Log::warning('bot.config command publish failed', [
                    'bot_id' => $bot->getKey(),
                    'error_type' => $exception::class,
                ]);

                return BotUpdateOutcome::StrategyResetPublishFailed;
            }
        }

        return $outcome;
    }

    private function assertCredentialSwapAllowed(Bot $bot): void
    {
        $openOrders = $bot->orders()
            ->whereIn('status', ['pending', 'open', 'partially_filled'])
            ->exists();

        if ($bot->status !== BotStatus::Stopped
            || $bot->desired_status !== BotStatus::Stopped
            || $openOrders) {
            throw ValidationException::withMessages([
                'exchange_credential_id' => 'Stop the live bot and cancel its open orders before changing its exchange credential.',
            ]);
        }

        $hasFills = $bot->orders()
            ->where('filled_quantity', '>', 0)
            ->exists();

        if ($hasFills) {
            throw ValidationException::withMessages([
                'exchange_credential_id' => 'This live bot has fills, so changing its credential could move inventory into a different account. Create a new bot for the replacement credential.',
            ]);
        }
    }
}
