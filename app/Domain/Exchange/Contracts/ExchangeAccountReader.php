<?php

namespace App\Domain\Exchange\Contracts;

use App\Domain\Exchange\ValueObjects\AccountSnapshot;
use App\Models\ExchangeCredential;

interface ExchangeAccountReader
{
    /**
     * Read active spot markets and balances for one credential.
     *
     * Implementations must not require a bot. A balance failure after markets
     * loaded is returned as a partial snapshot with balances unavailable.
     */
    public function snapshot(ExchangeCredential $credential): AccountSnapshot;
}
