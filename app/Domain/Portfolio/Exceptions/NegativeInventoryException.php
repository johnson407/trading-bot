<?php

namespace App\Domain\Portfolio\Exceptions;

use RuntimeException;

class NegativeInventoryException extends RuntimeException
{
    public static function forSale(string $available, string $requested, int $botId): self
    {
        return new self("Bot [{$botId}] cannot sell {$requested} base units; only {$available} available.");
    }

    public static function forBuyFee(string $quantity, string $fee, int $botId): self
    {
        return new self("Bot [{$botId}] cannot apply a buy of {$quantity} base units with a {$fee} base fee.");
    }

    public static function forBuy(string $resultingBase, int $botId): self
    {
        return new self("Bot [{$botId}] cannot apply a buy: base inventory would become {$resultingBase}.");
    }
}
