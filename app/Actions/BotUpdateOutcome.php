<?php

namespace App\Actions;

enum BotUpdateOutcome
{
    case Noop;
    case Updated;
    case Reconcile;
    case StrategyReset;
    case ReconcilePublishFailed;
    case StrategyResetPublishFailed;
}
