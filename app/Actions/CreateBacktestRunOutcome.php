<?php

namespace App\Actions;

enum CreateBacktestRunOutcome
{
    case Queued;
    case PublishFailed;
}
