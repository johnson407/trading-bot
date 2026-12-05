<?php

namespace App\Http\Middleware;

use Illuminate\Http\Request;
use Inertia\Middleware;

class HandleInertiaRequests extends Middleware
{
    /**
     * The root template that is loaded on the first page visit.
     *
     * @var string
     */
    protected $rootView = 'app';

    /**
     * Determine the current asset version.
     */
    public function version(Request $request): ?string
    {
        return parent::version($request);
    }

    /**
     * Define the props that are shared by default.
     *
     * @return array<string, mixed>
     */
    public function share(Request $request): array
    {
        return [
            ...parent::share($request),
            'auth' => [
                'user' => $request->user(),
                'unread_alerts' => fn () => $request->user()?->alerts()->whereNull('read_at')->count() ?? 0,
            ],
            'flash' => [
                'status' => fn () => $request->session()->get('status'),
            ],
            'money' => [
                'usd_like_quotes' => config('money.usd_like_quotes', []),
                'max_fraction_digits' => (int) config('money.max_fraction_digits', 16),
                'default_price_fraction_digits' => (int) config('money.default_price_fraction_digits', 8),
            ],
        ];
    }
}
