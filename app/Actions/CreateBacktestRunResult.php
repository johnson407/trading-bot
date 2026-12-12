<?php

namespace App\Actions;

use App\Models\BacktestRun;

final readonly class CreateBacktestRunResult
{
    public function __construct(
        public BacktestRun $run,
        public CreateBacktestRunOutcome $outcome,
    ) {}
}
