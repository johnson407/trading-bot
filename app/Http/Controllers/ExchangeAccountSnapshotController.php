<?php

namespace App\Http\Controllers;

use App\Domain\Exchange\ValueObjects\AccountSnapshotResult;
use App\Models\ExchangeCredential;
use App\Services\Exchange\ExchangeAccountSnapshotService;
use Illuminate\Foundation\Auth\Access\AuthorizesRequests;
use Illuminate\Http\JsonResponse;

class ExchangeAccountSnapshotController extends Controller
{
    use AuthorizesRequests;

    public function show(
        ExchangeCredential $credential,
        ExchangeAccountSnapshotService $snapshots,
    ): JsonResponse {
        $this->authorize('view', $credential);
        abort_if($credential->isRevoked(), 404);

        return $this->response($snapshots->read($credential));
    }

    public function refresh(
        ExchangeCredential $credential,
        ExchangeAccountSnapshotService $snapshots,
    ): JsonResponse {
        $this->authorize('view', $credential);
        abort_if($credential->isRevoked(), 404);

        return $this->response($snapshots->refresh($credential));
    }

    private function response(AccountSnapshotResult $result): JsonResponse
    {
        return response()
            ->json($result->toArray())
            ->header('Cache-Control', 'no-store');
    }
}
