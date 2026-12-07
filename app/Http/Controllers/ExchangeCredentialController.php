<?php

namespace App\Http\Controllers;

use App\Actions\DeleteExchangeCredential;
use App\Actions\RevokeExchangeCredential;
use App\Actions\SaveExchangeCredential;
use App\Domain\Risk\Exceptions\LiveCredentialConflictException;
use App\Models\ExchangeCredential;
use Illuminate\Foundation\Auth\Access\AuthorizesRequests;
use Illuminate\Http\RedirectResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;
use Illuminate\Validation\ValidationException;
use Inertia\Inertia;
use Inertia\Response;

class ExchangeCredentialController extends Controller
{
    use AuthorizesRequests;

    public function index(Request $request): Response
    {
        $credentials = $request->user()->exchangeCredentials()
            ->latest()
            ->get()
            ->map(fn (ExchangeCredential $credential) => $credential->toMaskedArray())
            ->values();

        return Inertia::render('ExchangeCredentials/Index', [
            'credentials' => $credentials,
        ]);
    }

    public function create(): Response
    {
        return Inertia::render('ExchangeCredentials/Create', [
            'exchanges' => ['binance'],
        ]);
    }

    public function store(Request $request, SaveExchangeCredential $save): RedirectResponse
    {
        $validated = $this->validated($request);

        $save->handle(
            $request->user(),
            $validated['exchange'],
            $validated['label'],
            $validated['api_key'],
            $validated['api_secret'],
            $validated['passphrase'] ?? null,
            (bool) ($validated['testnet'] ?? true),
        );

        return redirect()->route('exchange-credentials.index')->with('status', 'Exchange credentials saved.');
    }

    public function edit(ExchangeCredential $exchangeCredential): Response|RedirectResponse
    {
        $this->authorize('update', $exchangeCredential);

        if ($exchangeCredential->isRevoked()) {
            return redirect()
                ->route('exchange-credentials.index')
                ->with('status', 'A revoked credential cannot be edited. Save a new credential instead.');
        }

        return Inertia::render('ExchangeCredentials/Edit', [
            'credential' => $exchangeCredential->toMaskedArray(),
            'exchanges' => ['binance'],
        ]);
    }

    public function update(
        Request $request,
        ExchangeCredential $exchangeCredential,
        SaveExchangeCredential $save,
    ): RedirectResponse {
        $this->authorize('update', $exchangeCredential);
        $validated = $this->validated($request, $exchangeCredential);

        try {
            $save->handle(
                $request->user(),
                $exchangeCredential->exchange,
                $validated['label'],
                $validated['api_key'] ?? null,
                $validated['api_secret'] ?? null,
                $validated['passphrase'] ?? null,
                (bool) ($validated['testnet'] ?? $exchangeCredential->testnet),
                $exchangeCredential,
            );
        } catch (LiveCredentialConflictException $exception) {
            throw ValidationException::withMessages(['credential' => $exception->getMessage()]);
        }

        return redirect()->route('exchange-credentials.index')->with('status', 'Exchange credentials updated.');
    }

    public function revoke(
        ExchangeCredential $exchangeCredential,
        RevokeExchangeCredential $revoke,
    ): RedirectResponse {
        $this->authorize('update', $exchangeCredential);

        try {
            $revoke->handle($exchangeCredential);
        } catch (LiveCredentialConflictException $exception) {
            throw ValidationException::withMessages(['credential' => $exception->getMessage()]);
        }

        return redirect()->route('exchange-credentials.index')->with('status', 'Exchange credential revoked.');
    }

    public function destroy(
        ExchangeCredential $exchangeCredential,
        DeleteExchangeCredential $delete,
    ): RedirectResponse {
        $this->authorize('delete', $exchangeCredential);

        try {
            $delete->handle($exchangeCredential);
        } catch (LiveCredentialConflictException $exception) {
            throw ValidationException::withMessages(['credential' => $exception->getMessage()]);
        }

        return redirect()->route('exchange-credentials.index')->with('status', 'Exchange credentials deleted.');
    }

    /** @return array<string, mixed> */
    private function validated(Request $request, ?ExchangeCredential $credential = null): array
    {
        $user = $request->user();
        $creating = $credential === null;

        $label = Rule::unique('exchange_credentials', 'label')
            ->where(fn ($query) => $query->where('user_id', $user?->id));

        if (! $creating) {
            $label->ignore($credential->id);
        }

        return $request->validate([
            'exchange' => ['sometimes', 'required', 'string', Rule::in(['binance'])],
            'label' => ['required', 'string', 'max:64', $label],
            'api_key' => [$creating ? 'required' : 'nullable', 'string', 'max:512'],
            'api_secret' => [$creating ? 'required' : 'nullable', 'string', 'max:1024'],
            'passphrase' => ['nullable', 'string', 'max:512'],
            'testnet' => ['sometimes', 'boolean'],
        ]);
    }
}
