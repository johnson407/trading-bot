<?php

namespace App\Domain\Risk;

use App\Domain\Risk\Exceptions\LiveCredentialConflictException;
use App\Models\Bot;
use App\Models\ExchangeCredential;
use App\Models\User;
use Illuminate\Database\Eloquent\Builder;

class LiveCredentialPolicy
{
    public function assertCanBind(
        User $user,
        ?ExchangeCredential $credential,
        string $exchange,
        string $mode,
    ): void {
        if ($mode !== 'live') {
            return;
        }

        if (! $credential instanceof ExchangeCredential) {
            throw LiveCredentialConflictException::missingCredential();
        }

        if ($credential->user_id !== $user->id) {
            throw LiveCredentialConflictException::invalidSelection('The selected credential belongs to another user.');
        }

        if ($credential->exchange !== $exchange) {
            throw LiveCredentialConflictException::invalidSelection('The selected credential does not match the bot exchange.');
        }

        if ($credential->isRevoked() || $credential->api_key === '' || $credential->api_secret === '') {
            throw LiveCredentialConflictException::revoked();
        }
    }

    public function assertCanCreate(User $user, ?ExchangeCredential $credential, string $mode, ?string $exchange = null): void
    {
        if ($mode !== 'live') {
            return;
        }

        if (! $credential instanceof ExchangeCredential) {
            throw LiveCredentialConflictException::missingCredential();
        }

        $this->assertCanBind($user, $credential, $exchange ?? $credential->exchange, $mode);
        $this->assertNoOtherActiveLiveBot($user->id, (int) $credential->id);
        $this->assertSlotAvailable($user->id, $exchange ?? $credential->exchange, $credential);
    }

    public function assertCanStart(Bot $bot): void
    {
        if (! $bot->isLive()) {
            return;
        }

        if ($bot->exchange_credential_id === null) {
            throw LiveCredentialConflictException::missingCredential();
        }

        $credential = $bot->relationLoaded('credential')
            ? $bot->getRelation('credential')
            : $bot->credential()->first();

        if (! $credential instanceof ExchangeCredential) {
            throw LiveCredentialConflictException::missingCredential();
        }

        $this->assertCanBind($bot->user, $credential, $bot->exchange, $bot->mode->value);
        $this->assertNoOtherActiveLiveBot($bot->user_id, (int) $credential->id, (int) $bot->getKey());
        $this->assertSlotAvailable($bot->user_id, $bot->exchange, $credential, (int) $bot->getKey());
    }

    public function assertCanMutate(ExchangeCredential $credential): void
    {
        $active = $this->activeQuery()
            ->where('exchange_credential_id', $credential->id)
            ->where('mode', 'live')
            ->first();

        if ($active instanceof Bot) {
            throw LiveCredentialConflictException::inUse($active, $credential);
        }

        $openOrders = Bot::query()
            ->where('exchange_credential_id', $credential->id)
            ->where('mode', 'live')
            ->whereHas('orders', fn ($query) => $query->whereIn('status', ['pending', 'open', 'partially_filled']))
            ->first();

        if ($openOrders instanceof Bot) {
            throw LiveCredentialConflictException::openOrders($openOrders, $credential);
        }
    }

    /**
     * @return list<int>
     */
    public function conflictingCredentialIds(): array
    {
        return $this->activeQuery()
            ->whereNotNull('exchange_credential_id')
            ->where('mode', 'live')
            ->select('exchange_credential_id')
            ->groupBy('exchange_credential_id')
            ->havingRaw('COUNT(*) > 1')
            ->pluck('exchange_credential_id')
            ->map(fn ($id) => (int) $id)
            ->values()
            ->all();
    }

    /**
     * @return list<string>
     */
    public function conflictingLiveSlots(): array
    {
        $conflicts = [];

        $bots = $this->activeQuery()
            ->whereNotNull('exchange_credential_id')
            ->where('mode', 'live')
            ->with('credential')
            ->get();

        foreach ($bots->groupBy(fn (Bot $bot): string => implode('|', [
            $bot->user_id,
            $bot->exchange,
            $this->effectiveTestnet($bot->credential) ? 'testnet' : 'real',
        ])) as $group) {
            if ($group->count() < 2) {
                continue;
            }

            $labels = $group
                ->map(fn (Bot $bot): string => ($bot->credential->label ?? 'credential '.$bot->exchange_credential_id)
                    .' (#'.$bot->exchange_credential_id.')')
                ->unique()
                ->implode(', ');

            $first = $group->first();
            $conflicts[] = sprintf(
                'user %d %s %s (%s)',
                $first->user_id,
                $first->exchange,
                $this->effectiveTestnet($first->credential) ? 'testnet' : 'real',
                $labels,
            );
        }

        return $conflicts;
    }

    public function effectiveTestnet(?ExchangeCredential $credential): bool
    {
        return (bool) config('trading.exchange.sandbox', false)
            || (bool) $credential?->testnet;
    }

    private function assertSlotAvailable(
        int $userId,
        string $exchange,
        ExchangeCredential $credential,
        ?int $excludeBotId = null,
    ): void {
        $sandbox = (bool) config('trading.exchange.sandbox', false);

        $query = $this->activeQuery()
            ->where('user_id', $userId)
            ->where('exchange', $exchange)
            ->where('mode', 'live')
            ->when($excludeBotId !== null, fn ($builder) => $builder->whereKeyNot($excludeBotId));

        if (! $sandbox) {
            $query->whereHas('credential', fn ($builder) => $builder->where('testnet', (bool) $credential->testnet));
        }

        $conflict = $query->first();

        if ($conflict instanceof Bot) {
            throw LiveCredentialConflictException::slotConflict(
                $conflict,
                $sandbox ? 'testnet' : ($credential->testnet ? 'testnet' : 'real'),
            );
        }
    }

    private function assertNoOtherActiveLiveBot(int $userId, int $credentialId, ?int $excludeBotId = null): void
    {
        $active = $this->activeQuery()
            ->where('user_id', $userId)
            ->where('exchange_credential_id', $credentialId)
            ->where('mode', 'live')
            ->when($excludeBotId !== null, fn ($query) => $query->whereKeyNot($excludeBotId))
            ->first();

        if ($active instanceof Bot) {
            throw LiveCredentialConflictException::conflicting($active);
        }
    }

    /**
     * @return Builder<Bot>
     */
    private function activeQuery(): Builder
    {
        return Bot::query()->where(function ($query): void {
            $query->whereIn('status', ['running', 'paused'])
                ->orWhere('desired_status', 'running');
        });
    }
}
