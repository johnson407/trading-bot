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
        $baseAsset = $pair->base;
        $quoteAsset = $pair->quote;
        $feeCurrency = trim((string) ($fill->fee_currency ?? ''));
        // Match execution.Portfolio.Apply in the Go engine: quote-asset fees
        // reduce quote inventory, base-asset fees reduce base inventory and P&L
        // (at fill-price value on buys and average-entry cost on sells), and a
        // third-asset or missing fee currency is recorded on the fill only.
        $baseFee = $feeCurrency !== '' && strcasecmp($feeCurrency, $baseAsset) === 0 ? $fee : Decimal::zero();
        $quoteFee = $feeCurrency !== '' && strcasecmp($feeCurrency, $quoteAsset) === 0 ? $fee : Decimal::zero();
        $baseFeeValue = $baseFee->mul($price);
        $feesPaid = $quoteFee->add($baseFeeValue);

        if ($fill->side === OrderSide::Buy) {
            $cost = $price->mul($quantity);
            $received = $quantity->sub($baseFee);
            if ($received->lessThanOrEqual(Decimal::zero())) {
                throw NegativeInventoryException::forBuyFee($quantity->toString(), $baseFee->toString(), $bot->id);
            }
            $newBase = $base->add($received);
            if ($newBase->lessThan(Decimal::zero())) {
                throw NegativeInventoryException::forBuy($newBase->toString(), $bot->id);
            }
            $newAverage = $newBase->isZero()
                ? Decimal::zero()
                : $base->mul($average)->add($price->mul($received))->div($newBase);
            $newQuote = $quote->sub($cost)->sub($quoteFee);
            $realized = $realized->sub($feesPaid);
            $baseDelta = $received;
            $quoteDelta = $cost->add($quoteFee)->negate();
        } else {
            $disposal = $quantity->add($baseFee);
            if ($disposal->greaterThan($base)) {
                throw NegativeInventoryException::forSale($base->toString(), $disposal->toString(), $bot->id);
            }

            $proceeds = $price->mul($quantity);
            $newBase = $base->sub($disposal);
            $newAverage = $newBase->isZero() ? Decimal::zero() : $average;
            $newQuote = $quote->add($proceeds)->sub($quoteFee);
            $realized = $realized
                ->add($price->sub($average)->mul($quantity))
                ->sub($quoteFee)
                ->sub($average->mul($baseFee));
            $baseDelta = $disposal->negate();
            $quoteDelta = $proceeds->sub($quoteFee);
        }

        $bot->forceFill([
            'base_inventory' => $newBase->toString(),
            'quote_inventory' => $newQuote->toString(),
            'average_entry_price' => $newAverage->toString(),
            'realized_pnl' => $realized->toString(),
            'fees_paid' => Decimal::of($bot->fees_paid)->add($feesPaid)->toString(),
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
