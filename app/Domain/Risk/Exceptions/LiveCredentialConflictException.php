<?php

namespace App\Domain\Risk\Exceptions;

use App\Models\Bot;
use App\Models\ExchangeCredential;
use InvalidArgumentException;

class LiveCredentialConflictException extends InvalidArgumentException
{
    public static function conflicting(Bot $bot): self
    {
        return new self(
            "Another live bot, {$bot->name}, is already active for this exchange credential. Stop it before creating or starting another live bot.",
        );
    }

    public static function slotConflict(Bot $bot, string $mode): self
    {
        return new self(
            "Another live bot, {$bot->name}, is already active for {$bot->exchange} in the {$mode} slot. Stop it before creating or starting another live bot in the same user, exchange, and testnet mode.",
        );
    }

    public static function missingCredential(): self
    {
        return new self('A live bot requires an exchange credential.');
    }

    public static function invalidSelection(string $message): self
    {
        return new self($message);
    }

    public static function revoked(): self
    {
        return new self('The selected exchange credential is revoked or has no usable keys. Save a new credential before binding it.');
    }

    public static function inUse(Bot $bot, ExchangeCredential $credential): self
    {
        return new self(
            "Credential {$credential->label} is used by the live bot {$bot->name}. Stop the bot before replacing keys, changing its testnet flag, or revoking the credential.",
        );
    }

    public static function openOrders(Bot $bot, ExchangeCredential $credential): self
    {
        return new self(
            "Credential {$credential->label} is used by the live bot {$bot->name}, which still has pending, open, or partially filled orders. Wait for the engine to cancel them before replacing keys, changing its testnet flag, or revoking the credential.",
        );
    }

    public static function revokedMutation(): self
    {
        return new self('A revoked credential cannot be updated. Save a new credential instead.');
    }

    public static function changedDuringStart(): self
    {
        return new self('The exchange credential changed while the bot was starting. Review the credential and start the bot again.');
    }
}
