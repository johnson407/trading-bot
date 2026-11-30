<?php

namespace App\Services\Backtest;

enum BacktestBotSourceReason: string
{
    case Guest = 'guest';
    case NotOwner = 'not_owner';
    case NotCompleted = 'not_completed';
    case UnsupportedSnapshot = 'unsupported_snapshot';
    case None = 'none';
}
