<?php

use App\Mail\AlertMail;
use App\Models\Alert;
use App\Models\Bot;
use App\Models\User;
use Illuminate\Foundation\Testing\DatabaseMigrations;
use Illuminate\Support\Facades\Mail;

uses(DatabaseMigrations::class);

it('renders the critical alert markers used by the log watcher', function () {
    $user = User::factory()->create();
    $bot = Bot::factory()->for($user)->create(['name' => 'Grid One']);
    $alert = Alert::factory()->for($user)->for($bot)->create([
        'type' => 'risk.engine_heartbeat_missing',
        'severity' => 'critical',
        'title' => 'Engine heartbeat missing',
        'message' => 'The trading engine heartbeat is missing or expired.',
        'context' => ['last_seen_at' => '2026-12-27T12:36:07Z'],
    ]);

    $mail = new AlertMail($alert);
    $html = $mail->render();
    $fixture = file_get_contents(base_path('deploy/qnap/fixtures/alert-mail.log'));

    expect($mail->envelope()->subject)->toBe('Engine heartbeat missing')
        ->and($html)->toContain('critical alert')
        ->toContain('Engine heartbeat missing')
        ->toContain('</html>')
        ->and(trim($html))->toEndWith('</html>')
        ->and($fixture)->toMatch('/^\[[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2}\] production\.DEBUG: From: .+$/m')
        ->toMatch('/^Subject: Engine heartbeat missing\r?$/m')
        ->toContain('Content-Type: text/html; charset=utf-8')
        ->toContain('critical alert')
        ->toContain('</html>');
});

it('writes an alert mail log record the watcher parser recognizes', function () {
    $user = User::factory()->create(['email' => 'owner@example.com']);
    $bot = Bot::factory()->for($user)->create(['name' => 'Grid One']);
    $alert = Alert::factory()->for($user)->for($bot)->create([
        'type' => 'risk.engine_heartbeat_missing',
        'severity' => 'critical',
        'title' => 'Engine heartbeat missing',
        'message' => 'The trading engine heartbeat is missing or expired.',
        'context' => ['last_seen_at' => '2026-12-27T12:36:07Z'],
    ]);
    $logPath = storage_path('logs/alert-watch-format-'.getmypid().'.log');
    @unlink($logPath);

    config([
        'logging.channels.alert_watch_test' => [
            'driver' => 'single',
            'name' => 'production',
            'path' => $logPath,
            'level' => 'debug',
            'replace_placeholders' => true,
        ],
        'mail.mailers.alert_watch_log' => [
            'transport' => 'log',
            'channel' => 'alert_watch_test',
        ],
    ]);

    try {
        Mail::mailer('alert_watch_log')->to($user->email)->send(new AlertMail($alert));
        $log = (string) file_get_contents($logPath);
    } finally {
        @unlink($logPath);
    }

    expect($log)->toMatch('/^\[[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2}\] production\.DEBUG: From: .+$/m')
        ->toMatch('/^To: owner@example\.com\r?$/m')
        ->toMatch('/^Subject: Engine heartbeat missing\r?$/m')
        ->toContain('Content-Type: text/html; charset=utf-8')
        ->toContain('critical alert')
        ->toContain('</html>');
});

it('does not use the critical alert marker for warning mail', function () {
    $alert = Alert::factory()->create([
        'type' => 'risk.stale_tick',
        'severity' => 'warning',
        'title' => 'Stale tick paused a bot',
        'message' => 'No tick was observed.',
        'context' => [],
    ]);

    $html = (new AlertMail($alert))->render();

    expect($html)->toContain('warning alert')
        ->not->toContain('critical alert')
        ->toContain('</html>');
});
