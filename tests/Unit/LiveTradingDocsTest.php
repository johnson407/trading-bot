<?php

function liveTradingSection(string $docs, string $heading): string
{
    $start = strpos($docs, $heading);

    if ($start === false) {
        throw new RuntimeException("Missing runbook section: {$heading}");
    }

    $next = strpos($docs, "\n## ", $start + strlen($heading));

    return $next === false
        ? substr($docs, $start)
        : substr($docs, $start, $next - $start);
}

function liveTradingRecipe(string $docs, string $heading): string
{
    $marker = "#### {$heading}";
    $start = strpos($docs, $marker);

    if ($start === false) {
        throw new RuntimeException("Missing runbook recipe: {$heading}");
    }

    $next = strpos($docs, "\n#### ", $start + strlen($marker));
    $section = strpos($docs, "\n## ", $start + strlen($marker));

    if ($next === false || ($section !== false && $section < $next)) {
        $next = $section;
    }

    return $next === false
        ? substr($docs, $start)
        : substr($docs, $start, $next - $start);
}

it('documents the live-trading runbook in go-live order', function () {
    $path = base_path('docs/live-trading.md');

    expect(file_exists($path))->toBeTrue();

    $docs = file_get_contents($path);

    $orderedHeadings = [
        '## 1. Pre-enablement preflight',
        '## 2. Pre-live testnet drill phase',
        '## 3. In-place cleanup and production baseline',
        '## 4. Enable the gate (named decision)',
        '## 5. Default `php artisan live:preflight`',
        '## 6. Canary',
    ];

    $previous = -1;

    foreach ($orderedHeadings as $heading) {
        $position = strpos($docs, $heading);

        expect($position)->not->toBeFalse()
            ->and($position)->toBeGreaterThan($previous);

        $previous = $position;
    }

    expect($docs)
        ->toContain('live:preflight --pre-enable')
        ->toContain('Start the canary')
        ->toContain('`php artisan live:preflight`')
        ->toContain('authoritative');
});

it('documents the fail-safe, canary limits, and preflight modes', function () {
    $docs = file_get_contents(base_path('docs/live-trading.md'));
    $sequence = liveTradingSection($docs, '## Go-live sequence');
    $preflight = liveTradingSection($docs, '## 1. Pre-enablement preflight');
    $canary = liveTradingSection($docs, '## 6. Canary');

    expect($sequence)
        ->toContain('final default `live:preflight` fails')
        ->toContain('`TRADING_LIVE_ENABLED=false` immediately and stop');

    expect($preflight)
        ->toContain('--pre-enable')
        ->toContain('| Pre-enablement |')
        ->toContain('| Default |')
        ->toContain('Transport security')
        ->toContain('private/loopback LAN address');

    expect($canary)
        ->toContain('lesser of 1% of account equity and a USD 250 absolute cap')
        ->toContain('60 minutes from the first live fill')
        ->toContain('20 completed ticks')
        ->toContain('0.5% of account equity')
        ->toContain('canary allocation');
});

it('documents the testnet drill phase, in-place cleanup, and production bootstrap', function () {
    $docs = file_get_contents(base_path('docs/live-trading.md'));
    $drill = liveTradingSection($docs, '## 2. Pre-live testnet drill phase');
    $cleanup = liveTradingSection($docs, '## 3. In-place cleanup and production baseline');

    expect($drill)
        ->toContain('no real-money exchange credentials')
        ->toContain('no real exchange account')
        ->toContain('no real-money portfolio')
        ->toContain('.desired-tag')
        ->toContain('sudo ./deploy.sh sha-<commit>')
        ->toContain('sudo cat .desired-tag')
        ->toContain('.deploy.lockfile')
        ->toContain('IMAGE_TAG=sha-<commit>')
        ->toContain('deploy.sh` poll')
        ->toContain('TRADING_LIVE_ENABLED=true')
        ->toContain('TRADING_EXCHANGE_SANDBOX=true')
        ->toContain('testnet = true')
        ->toContain('testnet = false')
        ->toContain('second drill user')
        ->toContain('exact `<bot name> on Binance` confirmation')
        ->toContain('mode `600`')
        ->toContain('free -m')
        ->toContain('df -h')
        ->toContain('/tmp/cron/crontabs/admin')
        ->toContain("! grep -q '^[^#].*deploy\\.sh'")
        ->toContain('rm -f .hold')
        ->toContain('chown johnson-admin .env')
        ->toContain('ls -ln .env')
        ->toContain('app engine horizon scheduler nginx');

    $tagPosition = strpos($drill, 'IMAGE_TAG=sha-<commit>');
    $checkPosition = strpos($drill, 'docker compose -f docker-compose.prod.yml config');
    $suspensionPosition = strpos($drill, "! grep -q '^[^#].*deploy\\.sh'");
    $gatePosition = strpos($drill, 'TRADING_LIVE_ENABLED=true');
    $ownerPosition = strpos($drill, 'sudo chown johnson-admin .env');
    $modePosition = strpos($drill, 'chmod 600 .env');

    expect($tagPosition)->not->toBeFalse()
        ->and($checkPosition)->not->toBeFalse()
        ->and($checkPosition)->toBeGreaterThan($tagPosition)
        ->and($suspensionPosition)->not->toBeFalse()
        ->and($gatePosition)->not->toBeFalse()
        ->and($suspensionPosition)->toBeLessThan($gatePosition)
        ->and($ownerPosition)->not->toBeFalse()
        ->and($modePosition)->not->toBeFalse()
        ->and($ownerPosition)->toBeLessThan($modePosition);

    expect($cleanup)
        ->toContain('destructive volume reset is **not required**')
        ->toContain('in-place')
        ->toContain('down -v')
        ->toContain("Do **not** remove the production stack's volumes")
        ->toContain('baseline-cleanup-record.md')
        ->toContain('Production credentials preserved')
        ->toContain('APP_KEY')
        ->toContain('Volumes removed')
        ->toContain('NAS `.env` mode')
        ->toContain('Deploy poll suspended')
        ->toContain('Baseline counts')
        ->toContain('Testnet credentials remaining')
        ->toContain('Real credentials')
        ->toContain('all zeroes')
        ->toContain('IMAGE_TAG=sha-<commit>')
        ->toContain('image:')
        ->toContain('up -d --wait')
        ->toContain('chown johnson-admin .env')
        ->toContain('ls -ln .env')
        ->toContain('/tmp/cron/crontabs/admin')
        ->toContain("grep -q '^[^#].*deploy\\.sh'")
        ->toContain('Re-enable the deploy poll')
        ->toContain('wss://stream.binance.com:9443/ws')
        ->toContain('https://api.binance.com')
        ->toContain('APP_ENV=production')
        ->toContain('APP_URL=http://<lan-host>:8000')
        ->toContain('Alert watcher')
        ->toContain('production owner account')
        ->toContain('testnet = false')
        ->toContain('canary bot')
        ->toContain('risk limits')
        ->toContain('live:preflight --pre-enable')
        ->toContain('Authoritative preflight record')
        ->toContain('Population checked')
        ->toContain('Running image');
});

it('documents the production enablement checks', function () {
    $docs = file_get_contents(base_path('docs/live-trading.md'));
    $enable = liveTradingSection($docs, '## 4. Enable the gate (named decision)');

    expect($enable)
        ->toContain('TRADING_LIVE_ENABLED=true')
        ->toContain('TRADING_EXCHANGE_SANDBOX=false')
        ->toContain('image:')
        ->toContain('exchange_sandbox=false')
        ->toContain('canary credential must not be testnet')
        ->toContain('`latest` image blocks')
        ->toContain('wss://stream.binance.com:9443/ws')
        ->toContain('https://api.binance.com')
        ->toContain('app engine horizon scheduler nginx')
        ->toContain('authoritative preflight record');
});

it('documents recipe-specific expected observations', function () {
    $docs = file_get_contents(base_path('docs/live-trading.md'));

    $start = liveTradingRecipe($docs, 'Start');
    $ladder = liveTradingRecipe($docs, 'Ladder placement');
    $fill = liveTradingRecipe($docs, 'Fill');
    $partial = liveTradingRecipe($docs, 'Partial fill');
    $cancel = liveTradingRecipe($docs, 'Cancel');
    $kill = liveTradingRecipe($docs, 'Kill switch');
    $restart = liveTradingRecipe($docs, 'Restart with resting orders');
    $stale = liveTradingRecipe($docs, 'Stale feed');
    $dailyLoss = liveTradingRecipe($docs, 'Daily-loss pause');
    $invalid = liveTradingRecipe($docs, 'Invalid credentials');
    $flatten = liveTradingRecipe($docs, 'Manual flatten');

    expect($start)
        ->toContain('literal confirmation text');

    expect($ladder)
        ->toContain('limit order');

    expect($fill)
        ->toContain('limit IOC')
        ->toContain('market order');

    expect($partial)
        ->toContain('partially_filled');

    expect($cancel)
        ->toContain('no replacement order');

    expect($kill)
        ->toContain('no market or')
        ->toContain('liquidation order may appear');

    expect($restart)
        ->toContain('no matching')
        ->toContain('local record');

    expect($stale)
        ->toContain('tick_failure')
        ->toContain('never `stale_tick`');

    expect($dailyLoss)
        ->toContain('daily_loss')
        ->toContain('risk.daily_loss_limit');

    expect($invalid)
        ->toContain('separate drill user');

    expect($flatten)
        ->toContain('Spot limit order with IOC time-in-force')
        ->toContain('exchange free balance')
        ->toContain('never use a market order');
});

it('documents every required testnet drill and its expected observation', function () {
    $docs = file_get_contents(base_path('docs/live-trading.md'));
    $drill = liveTradingSection($docs, '## 2. Pre-live testnet drill phase');

    foreach ([
        'Start',
        'Ladder placement',
        'Fill',
        'Partial fill',
        'Cancel',
        'Kill switch',
        'Restart with resting orders',
        'Invalid credentials',
        'Stale feed',
        'Daily-loss pause',
        'Manual flatten',
    ] as $name) {
        expect($drill)->toContain($name);
    }

    expect($drill)
        ->toContain('tick_failure')
        ->toContain('daily_loss')
        ->toContain('risk.daily_loss_limit')
        ->toContain('never resumes automatically')
        ->toContain('resume the same bot')
        ->toContain('second drill user')
        ->toContain('limit IOC')
        ->toContain('not use market orders');
});

it('pins drill evidence to the canary image', function () {
    $docs = file_get_contents(base_path('docs/live-trading.md'));
    $drill = liveTradingSection($docs, '## 2. Pre-live testnet drill phase');

    expect($drill)
        ->toContain('NAS pre-live')
        ->toContain('Running image ID')
        ->toContain('Exact confirmation text')
        ->toContain('all 11 drills')
        ->toContain('4b31e2f')
        ->toContain('0bebdf3')
        ->toContain('/share/Docker/trading-bot-evidence/sha-<commit>/');
});

it('documents manual flatten, restart reconciliation, rollback, and escalation', function () {
    $docs = file_get_contents(base_path('docs/live-trading.md'));

    expect($docs)
        ->toContain('Spot limit order with IOC time-in-force')
        ->toContain('exchange free balance')
        ->toContain('Never use a market order')
        ->toContain('0.5% below the')
        ->toContain('Cancel only orders with no matching local record')
        ->toContain('## Rollback')
        ->toContain('`TRADING_LIVE_ENABLED=false`')
        ->toContain('`sudo ./deploy.sh --rollback`')
        ->toContain('IMAGE_TAG=$(sudo cat .desired-tag)')
        ->toContain('IMAGE_TAG=${IMAGE_TAG}')
        ->toContain('## Escalation')
        ->toContain('The named escalation owner is')
        ->toContain('@johnson407')
        ->toContain('### Evidence to preserve');

    $rollback = liveTradingSection($docs, '## Rollback');

    expect($rollback)->toContain('app engine horizon scheduler nginx');
});

it('links the runbook from the deployment and security docs', function () {
    $deployment = file_get_contents(base_path('docs/deployment.md'));
    $security = file_get_contents(base_path('docs/security.md'));

    expect($deployment)
        ->toContain('## Live-trading preflight')
        ->toContain('(live-trading.md)')
        ->toContain('live:preflight --pre-enable')
        ->toContain('php artisan live:preflight')
        ->toContain('pre-live testnet drill phase')
        ->toContain('in-place cleanup')
        ->toContain('mode `600`')
        ->toContain('IMAGE_TAG=sha-<commit>')
        ->toContain('`IMAGE_TAG` must match `.desired-tag`')
        ->toContain('deploy.sh` poll')
        ->toContain('sudo ./deploy.sh sha-<commit>')
        ->toContain('sudo ./deploy.sh --clear-hold')
        ->toContain('sudo ./deploy.sh --rollback')
        ->toContain('.deploy.lockfile')
        ->toContain('sha-<commit>')
        ->toContain('testnet = false')
        ->toContain('TRADING_EXCHANGE_SANDBOX=false')
        ->toContain('scheduler`, and `nginx`');

    $liveSection = liveTradingSection($deployment, '## Live-trading preflight');

    expect($liveSection)
        ->toContain('canary `sha-<commit>` image tag, never `latest`')
        ->toContain('owned by the SSH operator `johnson-admin`')
        ->toContain('the QTS `admin` poll must also be able to read it');

    expect($security)->toContain('(live-trading.md)');
});
