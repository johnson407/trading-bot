<?php

namespace App\Http\Requests\Concerns;

use App\Services\Backtest\BacktestBotSource;
use App\Services\Backtest\BacktestBotSourceReason;
use Illuminate\Validation\ValidationException;

trait PreparesSourceBacktestBot
{
    /**
     * Replace browser-supplied source fields with values derived from the
     * completed backtest. The name remains user-editable.
     */
    protected function prepareSourceBacktestBot(bool $preview = false): bool
    {
        if (! $this->filled('source_backtest_run_id')) {
            return false;
        }

        $user = $this->user();
        abort_unless($user !== null, 403);

        $source = app(BacktestBotSource::class);
        $run = $source->find($user, (int) $this->input('source_backtest_run_id'));

        if ($this->input('mode') === 'live') {
            throw ValidationException::withMessages([
                'mode' => 'Live trading is not available when creating a bot from a backtest.',
            ]);
        }

        $result = $source->evaluate($run, $user);

        if (! $result->usable) {
            $message = match ($result->reason) {
                BacktestBotSourceReason::NotCompleted => 'Only completed backtests can create a bot.',
                default => 'The backtest snapshot cannot be used to create a bot.',
            };

            throw ValidationException::withMessages([
                'source_backtest_run_id' => $message,
            ]);
        }

        $values = $result->values ?? [];

        $name = trim((string) $this->input('name'));

        if ($name !== '') {
            $values['name'] = $name;
        }

        if ($preview) {
            $values['bot_id'] = null;
        }

        $this->merge(array_merge($values, [
            'preset_key' => null,
            'live_confirmation' => null,
        ]));

        return true;
    }
}
