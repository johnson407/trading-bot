<?php

namespace App\Domain\Portfolio;

use App\Domain\Order\Enums\OrderSide;
use App\Domain\Portfolio\Exceptions\NegativeInventoryException;
use App\Domain\Support\Decimal;
use App\Domain\Support\Symbol;
use App\Models\Bot;
use App\Models\Fill;
use App\Models\InventoryLedgerEntry;

class InventoryLedger
{
    /**
     * Apply one fill to the bot's average-cost inventory and P&L.
     * The caller is responsible for locking the bot row.
     */
    public function apply(Bot $bot, Fill $fill): InventoryLedgerEntry
    {
        $existing = InventoryLedgerEntry::query()->where('fill_id', $fill->id)->first();

        if ($existing instanceof InventoryLedgerEntry) {
            return $existing;
        }

        $price = Decimal::of($fill->price);
        $quantity = Decimal::of($fill->quantity);
        $fee = Decimal::of($fill->fee);
        $base = Decimal::of($bot->base_inventory);
        $quote = Decimal::of($bot->quote_inventory);
        $average = Decimal::of($bot->average_entry_price);
        $realized = Decimal::of($bot->realized_pnl);

        $pair = Symbol::parse($bot->symbol);
        $quoteAsset = $pair->quote;
        $feeCurrency = $fill->fee_currency ?: $quoteAsset;
        // Match execution.Apply in the Go engine: only a quote-asset fee
        // changes quote inventory, realized P&L, and fees paid. A base-asset
        // or third-asset (for example BNB) fee is recorded on the fill but is
        // not converted into base or quote value at an invented price.
        $quoteFee = strcasecmp(trim($feeCurrency), $quoteAsset) === 0 ? $fee : Decimal::zero();

        if ($fill->side === OrderSide::Buy) {
            $cost = $price->mul($quantity);
            $newBase = $base->add($quantity);
            $newAverage = $newBase->isZero()
                ? Decimal::zero()
                : $base->mul($average)->add($cost)->div($newBase);
            $newQuote = $quote->sub($cost)->sub($quoteFee);
            $realized = $realized->sub($quoteFee);
            $baseDelta = $quantity;
            $quoteDelta = $cost->add($quoteFee)->negate();
        } else {
            if ($quantity->greaterThan($base)) {
                throw NegativeInventoryException::forSale($base->toString(), $quantity->toString(), $bot->id);
            }

            $proceeds = $price->mul($quantity);
            $newBase = $base->sub($quantity);
            $newAverage = $newBase->isZero() ? Decimal::zero() : $average;
            $newQuote = $quote->add($proceeds)->sub($quoteFee);
            $realized = $realized->add($price->sub($average)->mul($quantity))->sub($quoteFee);
            $baseDelta = $quantity->negate();
            $quoteDelta = $proceeds->sub($quoteFee);
        }

        $bot->forceFill([
            'base_inventory' => $newBase->toString(),
            'quote_inventory' => $newQuote->toString(),
            'average_entry_price' => $newAverage->toString(),
            'realized_pnl' => $realized->toString(),
            'fees_paid' => Decimal::of($bot->fees_paid)->add($quoteFee)->toString(),
        ])->save();

        return InventoryLedgerEntry::create([
            'bot_id' => $bot->id,
            'fill_id' => $fill->id,
            'side' => $fill->side,
            'quantity' => $quantity->toString(),
            'price' => $price->toString(),
            'base_delta' => $baseDelta->toString(),
            'quote_delta' => $quoteDelta->toString(),
            'base_balance' => $newBase->toString(),
            'quote_balance' => $newQuote->toString(),
            'average_entry_price' => $newAverage->toString(),
            'realized_pnl' => $realized->toString(),
            'created_at' => now(),
        ]);
    }

    public function unrealizedPnl(Bot $bot, Decimal|string $markPrice): Decimal
    {
        $base = Decimal::of($bot->base_inventory);

        if ($base->isZero()) {
            return Decimal::zero();
        }

        return Decimal::of($markPrice)->sub($bot->average_entry_price)->mul($base);
    }
}
