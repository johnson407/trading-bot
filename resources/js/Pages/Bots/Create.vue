<script setup>
import AuthenticatedLayout from '@/Layouts/AuthenticatedLayout.vue';
import InputError from '@/Components/InputError.vue';
import InputLabel from '@/Components/InputLabel.vue';
import PlanPreview from '@/Components/PlanPreview.vue';
import PrimaryButton from '@/Components/PrimaryButton.vue';
import TextInput from '@/Components/TextInput.vue';
import {
    hiddenFields,
    marketAnchoringPending,
    marketNotice,
    mergeDerivedValues,
    previewPayload,
    reanchorForSymbol,
} from '@/Support/botSetup.js';
import {
    balanceContext,
    canApplyLiveCapitalPrefill,
    capturedAtLabel,
    isPositiveDecimal,
    liveCapitalPrefill,
    restorePaperCapital,
    snapshotMatchesCredential,
    snapshotState,
    symbolOptions,
    unavailableMessage,
} from '@/Support/accountSnapshot.js';
import { formatMoney, submittedMoney } from '@/Support/money.js';
import { capitalLevelsPerSide, setupCapitalPlan, transitionCapital } from '@/Support/setupCapital.js';
import { baseAsset, quoteAsset } from '@/Support/symbol.js';
import { strategyOptions } from '@/Support/strategies.js';
import { Head, Link, useForm } from '@inertiajs/vue3';
import axios from 'axios';
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';

const props = defineProps({
    strategies: { type: Array, default: () => [] },
    exchanges: { type: Array, default: () => [] },
    presets: { type: Object, default: () => ({}) },
    setupCapital: { type: Object, default: () => ({}) },
    feeRate: { type: String, default: '0' },
    sourceRun: { type: Object, default: null },
    initial: { type: Object, default: null },
    credentials: { type: Array, default: () => [] },
    snapshot: { type: Object, default: null },
    capitalReservePercent: { type: String, default: '2' },
    capitalReserveMinQuote: { type: String, default: '0' },
});

const presetChoices = computed(() => Object.entries(props.presets).map(([key, preset]) => ({ key, ...preset })));
const sourceMode = computed(() => props.sourceRun !== null);
const setupMode = ref(props.sourceRun ? 'advanced' : 'quick');
const presetKey = ref(presetChoices.value[0]?.key ?? '');
const preview = ref(null);
const previewLoading = ref(false);
const previewError = ref('');
const marketLoading = ref(false);
const marketAvailable = ref(true);
const marketAmountPrecision = ref(null);
const applyingValues = ref(false);
const symbolWatcherReady = ref(false);
const priceReady = computed(() => isPositiveDecimal(form.center_price));
const previewQuote = computed(() => quoteAsset(form.symbol));
const previewPricePrecision = computed(() => preview.value?.market?.price_precision ?? null);
const previewAmountPrecision = computed(() => preview.value?.market?.amount_precision ?? null);
const initial = props.initial ?? {};

const form = useForm({
    name: '',
    exchange: props.exchanges[0] ?? 'binance',
    symbol: 'BTC/USDT',
    strategy_key: props.strategies[0]?.key ?? 'simple-grid',
    mode: 'paper',
    exchange_credential_id: null,
    capital_allocation: '',
    fee_rate: props.feeRate ?? '0',
    center_price: '',
    level_count: 6,
    spacing_type: 'arithmetic',
    spacing_value: '',
    order_quantity: '',
    trailing_distance: '',
    size_multiplier: '2',
    max_order_quantity: '',
    max_increases: 3,
    min_spacing: '',
    max_spacing: '',
    initial_spacing: '',
    volatility_multiplier: '1',
    recalculation_interval_seconds: 60,
    spacing_hysteresis_percent: '20',
    ...initial,
    source_backtest_run_id: initial.source_backtest_run_id ?? null,
    stop_loss_percent: initial.stop_loss_percent ?? '',
    take_profit_percent: initial.take_profit_percent ?? '',
    range_low: initial.range_low ?? '',
    range_high: initial.range_high ?? '',
    live_confirmation: '',
});

// Symbol whose market geometry is currently anchored in the form. While this
// lags form.symbol, preview and save stay blocked so a slow or failed market
// fetch cannot submit the previous symbol's center, spacing, or order size.
const anchoredSymbol = ref(sourceMode.value ? form.symbol : null);
const marketPending = computed(() => marketAnchoringPending({
    loading: marketLoading.value,
    anchoredSymbol: anchoredSymbol.value,
    symbol: form.symbol,
}));

const accountSnapshot = ref(props.snapshot ?? null);
const snapshotLoading = ref(false);
const snapshotError = ref('');
const marketData = ref(null);
const capitalPrefill = ref(null);
const capitalMode = ref(sourceMode.value ? 'source' : 'auto');
const capitalUserInputRequired = ref(false);
const capitalAutoDerived = ref(false);
const capitalQuote = ref(quoteAsset(form.symbol));
const paperCapital = ref(
    sourceMode.value
        ? null
        : { quote: quoteAsset(form.symbol), amount: form.capital_allocation, mode: 'auto', autoDerived: false },
);
const livePrefillHint = ref('');
const setupProblems = ref([]);

const availableCredentials = computed(() =>
    props.credentials.filter((item) => item.exchange === form.exchange),
);
const credential = computed(() =>
    availableCredentials.value.find((item) => item.id === form.exchange_credential_id) ?? null,
);
const snapshotMarkets = computed(() => symbolOptions(accountSnapshot.value, { sourceMode: sourceMode.value }));
const snapshotBalances = computed(() => accountSnapshot.value?.snapshot?.balances ?? []);
const snapshotAvailable = computed(
    () => accountSnapshot.value?.available === true && accountSnapshot.value?.snapshot != null,
);
const snapshotStale = computed(() => snapshotState(accountSnapshot.value) === 'stale');
const snapshotPartial = computed(() => accountSnapshot.value?.snapshot?.balances_available === false);
const snapshotTruncated = computed(() => Boolean(accountSnapshot.value?.snapshot?.truncated));
const snapshotCapturedAt = computed(() => capturedAtLabel(accountSnapshot.value?.snapshot?.captured_at));
const snapshotLabels = computed(() => balanceContext(accountSnapshot.value, form.mode));
const snapshotUnavailable = computed(() => unavailableMessage(accountSnapshot.value, snapshotLoading.value));
const prefillQuote = computed(() => capitalPrefill.value?.quote ?? null);

const strategyChoices = computed(() => strategyOptions(props.strategies.map((strategy) => strategy.key)));
const selectedPreset = computed(() => props.presets[presetKey.value] ?? null);
const quoteLabel = computed(() => previewQuote.value ?? 'quote');
const baseLabel = computed(() => baseAsset(form.symbol) ?? 'base');
const spacingValueLabel = computed(() => (
    form.spacing_type === 'geometric' ? 'Spacing value (fraction)' : `Spacing value (${quoteLabel.value})`
));
const hasSetupProblems = computed(() => setupProblems.value.length > 0);
const capitalPlan = computed(() => setupCapitalPlan({
    symbol: form.symbol,
    market: marketData.value,
    centerPrice: form.center_price,
    levelsPerSide: capitalLevelsPerSide({
        quick: setupMode.value === 'quick',
        presetLevels: selectedPreset.value?.levels_per_side,
        formLevels: form.level_count,
    }),
    orderQuantity: form.order_quantity,
    quick: setupMode.value === 'quick',
    presetUtilization: selectedPreset.value?.utilization ?? props.setupCapital?.default_utilization ?? '0.8',
    config: props.setupCapital ?? {},
}));
const selectedStrategy = computed(() => strategyChoices.value.find((strategy) => strategy.key === form.strategy_key));
const isTrailing = computed(() => form.strategy_key === 'trailing-grid');
const isMartingale = computed(() => form.strategy_key === 'martingale-grid');
const isDynamic = computed(() => form.strategy_key === 'dynamic-grid');
const hideSharedSpacing = computed(() => hiddenFields(form.strategy_key).length > 0);
const expectedConfirmation = computed(() => `${form.name} on ${form.exchange}`);
const unavailableNotice = computed(() => marketNotice(marketAvailable.value));

let previewTimer = null;
let previewRequest = 0;

function schedulePreview() {
    clearTimeout(previewTimer);
    previewTimer = setTimeout(fetchPreview, 250);
}

function resetPreview() {
    clearTimeout(previewTimer);
    previewRequest++;
    preview.value = null;
    previewError.value = '';
    previewLoading.value = false;
}

async function fetchPreview() {
    if (!priceReady.value || marketPending.value || hasSetupProblems.value) {
        return;
    }

    const requestId = ++previewRequest;
    const requestSymbol = form.symbol;
    previewLoading.value = true;

    try {
        const { data } = await axios.post(
            route('bots.preview'),
            previewPayload({ setupMode: setupMode.value, form, presetKey: presetKey.value }),
        );

        if (requestId !== previewRequest || requestSymbol !== form.symbol) {
            return;
        }

        preview.value = data;
        previewError.value = '';
        marketAvailable.value = data.market != null;

        if (setupMode.value === 'quick' && data.values) {
            applyValues(data.values);
        }

        // The server policy is authoritative; consume its default when the
        // field is still empty. If this changes the amount, evaluate again so
        // the displayed plan matches the capital that will be submitted.
        const previousCapital = form.capital_allocation;
        applyCapitalPlan(data.capital ?? capitalPlan.value);

        if (form.capital_allocation !== previousCapital
            && !hasSetupProblems.value
            && priceReady.value
            && !marketPending.value) {
            schedulePreview();
        }
    } catch (error) {
        if (requestId !== previewRequest || requestSymbol !== form.symbol) {
            return;
        }

        preview.value = null;
        previewError.value = error?.response?.data?.message ?? 'Preview is unavailable right now.';
    } finally {
        if (requestId === previewRequest) {
            previewLoading.value = false;
        }
    }
}

function applyValues(values) {
    const merged = mergeDerivedValues({
        strategy_key: form.strategy_key,
        level_count: form.level_count,
        spacing_type: form.spacing_type,
        spacing_value: form.spacing_value,
        order_quantity: form.order_quantity,
        trailing_distance: form.trailing_distance,
    }, values);

    applyingValues.value = true;
    Object.assign(form, merged);
    nextTick(() => {
        applyingValues.value = false;
    });
}

let marketRequest = 0;

async function fetchMarketForSymbol(symbol, { previousSymbol = null, force = false, centerOnly = false } = {}) {
    const requestId = ++marketRequest;
    marketLoading.value = true;

    try {
        const { data } = await axios.get(route('bots.market-data'), {
            params: { exchange: form.exchange, symbol },
        });

        if (requestId !== marketRequest) {
            return;
        }

        marketAvailable.value = data.available;
        marketData.value = data.available ? data.market : null;
        marketAmountPrecision.value = data.available ? (data.market?.amount_precision ?? null) : null;
        anchoredSymbol.value = symbol;
        applyLiveCapitalPrefill();

        applyMarketAnchoring({
            previousSymbol,
            force,
            centerOnly,
            market: data.available ? data.market : null,
        });
        applyCapitalPlan();
    } catch {
        if (requestId !== marketRequest) {
            return;
        }

        marketAvailable.value = false;
        marketData.value = null;
        marketAmountPrecision.value = null;
        anchoredSymbol.value = symbol;
        applyLiveCapitalPrefill();
        applyMarketAnchoring({ previousSymbol, force, centerOnly, market: null });
        applyCapitalPlan();
    } finally {
        if (requestId === marketRequest) {
            marketLoading.value = false;
        }
    }
}

function applyMarketAnchoring({ previousSymbol, force, centerOnly = false, market }) {
    const { values, problems } = reanchorForSymbol({
        previousSymbol,
        nextSymbol: form.symbol,
        form,
        market,
        spacingType: form.spacing_type,
        utilization: selectedPreset.value?.utilization ?? props.setupCapital?.default_utilization ?? '0.8',
        force,
        centerOnly,
    });

    setupProblems.value = problems;
    applyingValues.value = true;
    Object.assign(form, values);

    nextTick(() => {
        applyingValues.value = false;

        if (priceReady.value && !hasSetupProblems.value) {
            schedulePreview();
        }
    });
}

async function useMarketPrice() {
    await fetchMarketForSymbol(form.symbol, { previousSymbol: form.symbol, force: true, centerOnly: true });
}

async function loadAccountSnapshot() {
    if (sourceMode.value || credential.value === null) {
        accountSnapshot.value = null;
        snapshotError.value = '';
        applyLiveCapitalPrefill();

        return;
    }

    if (accountSnapshot.value !== null
        && !snapshotMatchesCredential(accountSnapshot.value, credential.value.id)) {
        accountSnapshot.value = null;
    }

    if (props.snapshot !== null && accountSnapshot.value !== null) {
        applyLiveCapitalPrefill();

        return;
    }

    const requestedId = credential.value.id;
    let staleResponse = false;
    snapshotLoading.value = true;

    try {
        const { data } = await axios.get(
            route('exchange-credentials.account-snapshot', requestedId),
        );

        if (credential.value?.id !== requestedId
            || (data?.snapshot != null && !snapshotMatchesCredential(data, requestedId))) {
            staleResponse = true;

            return;
        }

        accountSnapshot.value = data;
        snapshotError.value = '';
    } catch {
        accountSnapshot.value = null;
        snapshotError.value = 'The account snapshot is unavailable. Enter the symbol and capital manually.';
    } finally {
        snapshotLoading.value = false;

        if (!staleResponse) {
            applyLiveCapitalPrefill();
        }
    }
}

async function refreshAccountSnapshot() {
    if (credential.value === null) {
        return;
    }

    const requestedId = credential.value.id;
    let staleResponse = false;
    snapshotLoading.value = true;

    try {
        const { data } = await axios.post(
            route('exchange-credentials.account-snapshot.refresh', requestedId),
        );

        if (credential.value?.id !== requestedId
            || (data?.snapshot != null && !snapshotMatchesCredential(data, requestedId))) {
            staleResponse = true;

            return;
        }

        accountSnapshot.value = data;
        snapshotError.value = '';
    } catch {
        snapshotError.value = 'The account snapshot is unavailable right now. Enter the symbol and capital manually.';
    } finally {
        snapshotLoading.value = false;

        if (!staleResponse) {
            applyLiveCapitalPrefill();
        }
    }
}

function applyLiveCapitalPrefill() {
    if (form.mode !== 'live' || sourceMode.value) {
        livePrefillHint.value = '';

        return;
    }

    if (! canApplyLiveCapitalPrefill({
        mode: form.mode,
        sourceMode: sourceMode.value,
        capitalMode: capitalMode.value,
        capitalUserInputRequired: capitalUserInputRequired.value,
    })) {
        return;
    }

    const next = liveCapitalPrefill({
        result: accountSnapshot.value,
        symbol: form.symbol,
        reservePercent: props.capitalReservePercent,
        reserveMinQuote: props.capitalReserveMinQuote,
        amountPrecision: marketAmountPrecision.value,
    });

    if (next === null) {
        capitalPrefill.value = null;
        livePrefillHint.value =
            accountSnapshot.value === null || snapshotLoading.value
                ? ''
                : 'No usable free quote balance is available for this symbol. Capital stays unchanged.';

        return;
    }

    if (previewQuote.value !== null && next.quote !== previewQuote.value) {
        return;
    }

    livePrefillHint.value = '';
    capitalPrefill.value = next;
    form.capital_allocation = next.display;
    capitalQuote.value = next.quote;
    capitalAutoDerived.value = false;
    capitalUserInputRequired.value = false;

    if (capitalMode.value === 'required') {
        capitalMode.value = 'auto';
    }
}

function applyCapitalPlan(plan = capitalPlan.value, { rederiveAutoDerived = false } = {}) {
    if (sourceMode.value || capitalMode.value === 'typed' || capitalUserInputRequired.value) {
        return;
    }

    if (form.mode === 'live' && capitalPrefill.value !== null && capitalPrefill.value.quote === plan.quote) {
        return;
    }

    const next = transitionCapital(
        {
            mode: capitalMode.value,
            quote: capitalQuote.value,
            amount: form.capital_allocation,
            paper: paperCapital.value,
            autoDerived: capitalAutoDerived.value,
        },
        {
            type: 'market',
            plan,
            hasPrefill: form.mode === 'live' && capitalPrefill.value !== null,
            rederiveAutoDerived,
        },
    );

    capitalMode.value = next.mode;
    capitalQuote.value = next.quote;
    capitalAutoDerived.value = next.autoDerived;
    form.capital_allocation = next.amount;
}

function handleCapitalQuoteChange(symbol) {
    const nextQuote = quoteAsset(symbol);

    if (nextQuote === null) {
        return;
    }

    const wasTyped = capitalMode.value === 'typed';
    const quoteChanged = nextQuote !== capitalQuote.value;
    const next = transitionCapital(
        {
            mode: capitalMode.value,
            quote: capitalQuote.value,
            amount: form.capital_allocation,
            paper: paperCapital.value,
            autoDerived: capitalAutoDerived.value,
        },
        { type: 'quote-change', quote: nextQuote },
    );

    capitalMode.value = next.mode;
    capitalQuote.value = next.quote;
    capitalAutoDerived.value = next.autoDerived;
    form.capital_allocation = next.amount;

    if (quoteChanged) {
        capitalUserInputRequired.value = wasTyped && next.mode === 'required';
        capitalPrefill.value = null;
        livePrefillHint.value = '';
    }
}

function markCapitalTyped() {
    capitalMode.value = 'typed';
    capitalUserInputRequired.value = false;
    capitalAutoDerived.value = false;
    capitalPrefill.value = null;
}

function formatCapital(value) {
    if (value === null || value === undefined || previewQuote.value === null) {
        return '';
    }

    return formatMoney(value, {
        quote: previewQuote.value,
        precision: marketAmountPrecision.value,
    });
}

function clearSetupProblem(field) {
    setupProblems.value = setupProblems.value.filter((problem) => problem.field !== field);
}

function activeStrategyKey() {
    return setupMode.value === 'quick'
        ? (selectedPreset.value?.strategy ?? form.strategy_key)
        : form.strategy_key;
}

function clearInactiveDistanceFields() {
    const strategy = activeStrategyKey();

    if (strategy !== 'trailing-grid') {
        form.trailing_distance = '';
    }

    if (strategy !== 'dynamic-grid') {
        form.min_spacing = '';
        form.max_spacing = '';
        form.initial_spacing = '';
    } else {
        form.spacing_value = '';
    }

    setupProblems.value = [];
}

function selectSetupMode(mode) {
    setupMode.value = mode;
    clearInactiveDistanceFields();
}

watch(
    () => form.mode,
    (mode, previous) => {
        if (mode === 'live' && previous !== 'live') {
            paperCapital.value = {
                quote: capitalQuote.value ?? quoteAsset(form.symbol),
                amount: form.capital_allocation,
                mode: capitalMode.value,
                autoDerived: capitalAutoDerived.value,
            };
            capitalPrefill.value = null;
            applyLiveCapitalPrefill();

            return;
        }

        if (mode !== 'live' && previous === 'live') {
            const quote = quoteAsset(form.symbol);
            const restored = restorePaperCapital({
                paperCapital: paperCapital.value,
                quote,
            });

            capitalPrefill.value = null;
            livePrefillHint.value = '';

            if (restored !== null) {
                form.capital_allocation = restored;
                capitalMode.value = paperCapital.value?.mode ?? 'auto';
                capitalQuote.value = quote;
                capitalAutoDerived.value = Boolean(paperCapital.value?.autoDerived);
            } else {
                capitalMode.value = 'auto';
                capitalQuote.value = quote;
                capitalAutoDerived.value = false;
                applyCapitalPlan();
            }
        }
    },
);

watch(
    () => form.exchange,
    () => {
        if (sourceMode.value) {
            return;
        }

        if (! availableCredentials.value.some((item) => item.id === form.exchange_credential_id)) {
            form.exchange_credential_id = null;
        }

        const hadLivePrefill = capitalPrefill.value !== null;

        accountSnapshot.value = null;
        snapshotError.value = '';
        marketData.value = null;
        capitalPrefill.value = null;
        setupProblems.value = [];
        resetPreview();

        // Switching live exchanges invalidates a prefill from the old account.
        // Keep policy or user-retained capital when there was no live prefill.
        if (form.mode === 'live'
            && hadLivePrefill
            && capitalMode.value !== 'typed'
            && !capitalUserInputRequired.value) {
            const quote = quoteAsset(form.symbol);
            const restored = restorePaperCapital({
                paperCapital: paperCapital.value,
                quote,
            });

            if (restored !== null) {
                form.capital_allocation = restored;
                capitalMode.value = paperCapital.value?.mode ?? 'auto';
                capitalQuote.value = quote;
                capitalAutoDerived.value = Boolean(paperCapital.value?.autoDerived);
            }
        }

        void loadAccountSnapshot();
        void fetchMarketForSymbol(form.symbol, { previousSymbol: form.symbol, force: true });
    },
);

watch(
    () => form.exchange_credential_id,
    () => {
        accountSnapshot.value = null;
        snapshotError.value = '';
        void loadAccountSnapshot();
    },
);

watch(
    () => form.symbol,
    (next, previous) => {
        if (!symbolWatcherReady.value || sourceMode.value) {
            return;
        }

        if (quoteAsset(next) === null) {
            marketData.value = null;
            setupProblems.value = [];
            resetPreview();

            return;
        }

        handleCapitalQuoteChange(next);
        marketData.value = null;
        setupProblems.value = [];
        resetPreview();
        void fetchMarketForSymbol(next, { previousSymbol: previous, force: false });
    },
);

onMounted(() => {
    symbolWatcherReady.value = true;

    if (!sourceMode.value) {
        void fetchMarketForSymbol(form.symbol, { previousSymbol: '', force: true });
    }
});

void loadAccountSnapshot();

watch(
    [() => form.capital_allocation, capitalMode, capitalQuote, capitalAutoDerived],
    () => {
        if (form.mode !== 'paper' || sourceMode.value) {
            return;
        }

        paperCapital.value = {
            quote: capitalQuote.value,
            amount: form.capital_allocation,
            mode: capitalMode.value,
            autoDerived: capitalAutoDerived.value,
        };
    },
);

// Re-derive only when a default input actually changes. A same-quote symbol
// or exchange change keeps the amount because the market response never asks
// for re-derivation by itself.
watch(
    () => [presetKey.value, form.level_count, form.order_quantity, form.center_price],
    () => {
        if (!applyingValues.value && !sourceMode.value && capitalAutoDerived.value) {
            applyCapitalPlan(undefined, { rederiveAutoDerived: true });
        }
    },
    { flush: 'sync' },
);

for (const field of [
    'spacing_value',
    'trailing_distance',
    'min_spacing',
    'max_spacing',
    'initial_spacing',
    'max_order_quantity',
]) {
    watch(
        () => form[field],
        () => {
            if (!applyingValues.value) {
                clearSetupProblem(field);
            }
        },
    );
}

watch(
    () => [
        setupMode.value,
        presetKey.value,
        form.exchange,
        form.symbol,
        form.capital_allocation,
        form.center_price,
        form.strategy_key,
        form.level_count,
        form.spacing_type,
        form.spacing_value,
        form.order_quantity,
        form.trailing_distance,
        form.max_order_quantity,
        form.min_spacing,
        form.max_spacing,
        form.initial_spacing,
        form.spacing_hysteresis_percent,
    ],
    () => {
        if (!applyingValues.value && !hasSetupProblems.value && priceReady.value && !marketPending.value) {
            schedulePreview();
        }
    },
    { immediate: true, flush: 'sync' },
);

onBeforeUnmount(() => clearTimeout(previewTimer));

const submit = () => {
    if (!priceReady.value || marketPending.value || hasSetupProblems.value) {
        return;
    }

    form.transform((data) => {
        const payload = { ...data };

        if (
            !sourceMode.value &&
            form.mode === 'live' &&
            capitalPrefill.value !== null &&
            capitalPrefill.value.quote === previewQuote.value &&
            capitalMode.value !== 'typed'
        ) {
            // The untouched field shows the two-decimal presentation, but the
            // server stores the exact raw reserve result.
            payload.capital_allocation = submittedMoney(
                data.capital_allocation,
                capitalPrefill.value.display,
                capitalPrefill.value.raw,
            );
        }

        if (setupMode.value === 'quick') {
            // The server re-derives from the preset, so a slow preview cannot make
            // the stored grid disagree with what the user selected.
            payload.preset_key = presetKey.value;
        }

        return payload;
    }).post(route('bots.store'));
};
</script>

<template>
    <Head title="Create bot" />

    <AuthenticatedLayout>
        <template #header>
            <div class="flex items-center justify-between">
                <h2 class="text-xl font-semibold leading-tight text-slate-100">Create bot</h2>
                <Link :href="route('bots.index')" class="text-sm text-slate-300 underline">Back to bots</Link>
            </div>
        </template>

        <div class="py-12">
            <div class="mx-auto max-w-3xl space-y-6 sm:px-6 lg:px-8">
                <div v-if="!sourceMode" class="flex items-center gap-2">
                    <button
                        type="button"
                        class="rounded-md px-4 py-2 text-sm font-medium"
                        :class="setupMode === 'quick' ? 'bg-emerald-600 text-white' : 'bg-slate-800 text-slate-300'"
                        @click="selectSetupMode('quick')"
                    >
                        Quick setup
                    </button>
                    <button
                        type="button"
                        class="rounded-md px-4 py-2 text-sm font-medium"
                        :class="setupMode === 'advanced' ? 'bg-emerald-600 text-white' : 'bg-slate-800 text-slate-300'"
                        @click="selectSetupMode('advanced')"
                    >
                        Advanced
                    </button>
                    <span class="ml-2 text-xs text-slate-400">
                        Quick setup picks a preset and derives the order size for you.
                    </span>
                </div>

                <div
                    v-if="sourceMode"
                    class="rounded-md border border-emerald-700 bg-emerald-950 p-4 text-sm text-emerald-100"
                >
                    <div class="flex flex-wrap items-center gap-2">
                        <span class="rounded bg-emerald-700 px-2 py-1 text-xs font-semibold uppercase tracking-wide text-white">
                            Paper only
                        </span>
                        <span class="font-semibold">Creating from {{ sourceRun.name }}</span>
                    </div>
                    <p class="mt-2 text-emerald-200">
                        {{ sourceRun.symbol }} · {{ sourceRun.strategy_key }} · {{ sourceRun.timeframe }}
                        <span v-if="sourceRun.start_at">
                            · {{ sourceRun.start_at.slice(0, 10) }} to {{ sourceRun.end_at?.slice(0, 10) }}
                        </span>
                    </p>
                    <p class="mt-2 text-emerald-200">
                        Settings are copied from the backtest. This bot is created idle with your current risk limits;
                        it will not start automatically. Live trading is not available from a backtest.
                    </p>
                    <dl
                        v-if="form.stop_loss_percent || form.take_profit_percent || form.range_low || form.range_high"
                        class="mt-3 grid grid-cols-2 gap-2 text-xs text-emerald-200 sm:grid-cols-4"
                    >
                        <div v-if="form.stop_loss_percent">
                            <dt class="uppercase tracking-wide text-emerald-300">Stop loss</dt>
                            <dd class="font-mono">{{ form.stop_loss_percent }}%</dd>
                        </div>
                        <div v-if="form.take_profit_percent">
                            <dt class="uppercase tracking-wide text-emerald-300">Take profit</dt>
                            <dd class="font-mono">{{ form.take_profit_percent }}%</dd>
                        </div>
                        <div v-if="form.range_low">
                            <dt class="uppercase tracking-wide text-emerald-300">Range low</dt>
                            <dd class="font-mono">{{ form.range_low }} {{ quoteLabel }}</dd>
                        </div>
                        <div v-if="form.range_high">
                            <dt class="uppercase tracking-wide text-emerald-300">Range high</dt>
                            <dd class="font-mono">{{ form.range_high }} {{ quoteLabel }}</dd>
                        </div>
                    </dl>
                </div>

                <form class="space-y-6 bg-slate-800 p-6 shadow sm:rounded-lg" @submit.prevent="submit">
                    <input type="hidden" name="source_backtest_run_id" :value="form.source_backtest_run_id ?? ''" />
                    <div class="grid gap-6 md:grid-cols-2">
                        <div>
                            <InputLabel for="name" value="Name" />
                            <TextInput id="name" v-model="form.name" class="mt-1 block w-full" required />
                            <InputError class="mt-2" :message="form.errors.name" />
                        </div>

                        <div>
                            <InputLabel for="symbol" value="Symbol" />
                            <TextInput
                                id="symbol"
                                v-model="form.symbol"
                                class="mt-1 block w-full"
                                placeholder="BTC/USDT"
                                required
                                :readonly="sourceMode"
                                @blur="form.symbol = form.symbol.trim().toUpperCase()"
                                :list="!sourceMode && snapshotMarkets.length ? 'snapshot-symbols' : undefined"
                            />
                            <datalist v-if="!sourceMode && snapshotMarkets.length" id="snapshot-symbols">
                                <option v-for="symbol in snapshotMarkets" :key="symbol" :value="symbol" />
                            </datalist>
                            <p class="mt-1 text-xs text-slate-400">
                                Type any BASE/QUOTE symbol. Snapshot symbols are suggestions only.
                            </p>
                            <InputError class="mt-2" :message="form.errors.symbol" />
                        </div>

                        <div>
                            <InputLabel for="exchange" value="Exchange" />
                            <div
                                v-if="sourceMode"
                                id="exchange"
                                class="mt-1 rounded-md border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-slate-200"
                                aria-readonly="true"
                            >
                                {{ form.exchange }}
                            </div>
                            <select v-else id="exchange" v-model="form.exchange" class="mt-1 block w-full rounded-md border-slate-500">
                                <option v-for="exchange in exchanges" :key="exchange" :value="exchange">{{ exchange }}</option>
                            </select>
                            <InputError class="mt-2" :message="form.errors.exchange" />
                        </div>

                        <div v-if="!sourceMode">
                            <InputLabel for="exchange_credential_id" value="Exchange credential" />
                            <select id="exchange_credential_id" v-model="form.exchange_credential_id"
                                class="mt-1 block w-full rounded-md border-slate-500">
                                <option :value="null">No credential (paper only)</option>
                                <option v-for="item in availableCredentials" :key="item.id" :value="item.id">
                                    {{ item.label }} · {{ item.testnet ? 'testnet' : 'real' }}
                                </option>
                            </select>
                            <p v-if="form.mode === 'live'" class="mt-2 text-xs text-slate-400">
                                Live mode requires a credential. Testnet and real credentials are separate; the selected
                                credential decides where orders go unless the global sandbox switch forces testnet.
                                <Link v-if="availableCredentials.length === 0" :href="route('exchange-credentials.index')"
                                    class="ml-1 text-blue-300 underline hover:text-blue-200">
                                    Add an exchange credential
                                </Link>
                            </p>
                            <p v-else class="mt-2 text-xs text-slate-400">
                                Optional for paper bots; it only scopes the read-only account snapshot.
                            </p>
                            <InputError class="mt-2" :message="form.errors.exchange_credential_id" />
                        </div>

                        <div v-if="sourceMode">
                            <InputLabel value="Mode" />
                            <p class="mt-1 rounded-md border border-emerald-700 bg-emerald-950 px-3 py-2 text-sm text-emerald-200">
                                Paper only
                            </p>
                        </div>

                        <div v-if="!sourceMode">
                            <InputLabel for="mode" value="Mode" />
                            <select id="mode" v-model="form.mode" class="mt-1 block w-full rounded-md border-slate-500">
                                <option value="paper">Paper (default)</option>
                                <option value="live">Live</option>
                            </select>
                            <p class="mt-2 text-xs text-slate-400">
                                Live can send real orders only when the engine live gate is enabled. Use testnet first
                                (<code>TRADING_EXCHANGE_SANDBOX=true</code> or a testnet credential); testnet and
                                real-money live are different. Paper bots never promote to live automatically.
                            </p>
                            <InputError class="mt-2" :message="form.errors.mode" />
                        </div>

                        <div v-if="form.mode === 'live'" class="md:col-span-2">
                            <InputLabel for="live_confirmation" :value="`Type &quot;${expectedConfirmation}&quot; to confirm live trading`" />
                            <TextInput id="live_confirmation" v-model="form.live_confirmation" class="mt-1 block w-full" :placeholder="expectedConfirmation" />
                            <InputError class="mt-2" :message="form.errors.live_confirmation" />
                        </div>
                    </div>

                    <div v-if="!sourceMode" class="rounded-md border border-slate-700 bg-slate-900 p-4 text-sm text-slate-300">
                        <div class="flex flex-wrap items-center justify-between gap-2">
                            <span class="font-semibold text-slate-100">Account snapshot</span>
                            <div class="flex items-center gap-2 text-xs">
                                <span v-if="snapshotLoading">Loading...</span>
                                <span v-else-if="snapshotStale" class="text-amber-300">Stale</span>
                                <button
                                    v-if="credential"
                                    type="button"
                                    class="rounded bg-slate-700 px-2 py-1 text-slate-100"
                                    :disabled="snapshotLoading"
                                    @click="refreshAccountSnapshot"
                                >
                                    Refresh
                                </button>
                            </div>
                        </div>

                        <p v-if="!credential" class="mt-2 text-amber-300">
                            No exchange credential for {{ form.exchange }}. Enter BASE/QUOTE and capital manually;
                            paper bots can still be created.
                        </p>
                        <template v-else-if="snapshotAvailable">
                            <p class="mt-2">
                                Captured {{ snapshotCapturedAt }}
                                <span v-if="snapshotStale"> · stale, refresh for current balances</span>
                                <span v-if="snapshotPartial"> · balances unavailable</span>
                                <span v-if="snapshotTruncated"> · showing the first {{ snapshotMarkets.length }} markets</span>
                            </p>
                            <p class="mt-1 text-xs">{{ snapshotLabels.scope }} {{ snapshotLabels.liveLimit }}</p>
                            <p
                                class="mt-1 text-xs"
                                :class="accountSnapshot?.snapshot?.testnet ? 'text-amber-300' : 'text-slate-400'"
                            >
                                {{ snapshotLabels.funds }}
                            </p>
                            <p v-if="snapshotLabels.paper" class="mt-1 text-xs text-slate-400">
                                {{ snapshotLabels.paper }}
                            </p>
                            <ul v-if="snapshotBalances.length" class="mt-2 grid gap-1 text-xs sm:grid-cols-2">
                                <li v-for="balance in snapshotBalances" :key="balance.asset" class="font-mono">
                                    {{ balance.asset }} free {{ formatMoney(balance.free, { quote: balance.asset }) }} · used
                                    {{ formatMoney(balance.used, { quote: balance.asset }) }} · total {{ formatMoney(balance.total, { quote: balance.asset }) }}
                                </li>
                            </ul>
                            <p v-else-if="snapshotPartial" class="mt-2 text-xs text-amber-300">
                                Balances are explicitly unavailable, not zero.
                            </p>
                        </template>
                        <p v-else class="mt-2 text-amber-300">{{ snapshotError || snapshotUnavailable }}</p>
                    </div>

                    <div
                        v-if="Object.keys(form.errors).length"
                        class="rounded-md border border-rose-700 bg-rose-950 p-4 text-sm text-rose-200"
                    >
                        <p class="font-semibold">This setup was not saved:</p>
                        <ul class="mt-2 list-disc space-y-1 pl-5">
                            <li v-for="(message, field) in form.errors" :key="field">
                                {{ field.replaceAll('_', ' ') }}: {{ message }}
                            </li>
                        </ul>
                    </div>

                    <div
                        v-if="setupProblems.length"
                        class="rounded-md border border-amber-700 bg-amber-950 p-4 text-sm text-amber-100"
                    >
                        <p class="font-semibold">Fix these setup values before preview or save:</p>
                        <ul class="mt-2 list-disc space-y-1 pl-5">
                            <li v-for="problem in setupProblems" :key="problem.field">
                                {{ problem.message }}
                            </li>
                        </ul>
                    </div>

                    <template v-if="setupMode === 'quick'">
                        <div class="space-y-4 border-t border-slate-700 pt-6">
                            <div>
                                <InputLabel for="preset_key" value="Setup preset" />
                                <select id="preset_key" v-model="presetKey" class="mt-1 block w-full rounded-md border-slate-500" @change="clearInactiveDistanceFields">
                                    <option v-for="preset in presetChoices" :key="preset.key" :value="preset.key">
                                        {{ preset.label }}
                                    </option>
                                </select>
                                <p v-if="selectedPreset" class="mt-2 text-sm text-slate-300">
                                    {{ selectedPreset.description }}
                                </p>
                                <InputError class="mt-2" :message="form.errors.strategy_key" />
                            </div>

                            <div class="grid gap-6 md:grid-cols-2">
                                <div>
                                    <InputLabel for="capital_allocation" :value="`Capital allocation (${quoteLabel})`" />
                                    <TextInput
                                        id="capital_allocation"
                                        v-model="form.capital_allocation"
                                        class="mt-1 block w-full"
                                        required
                                        :readonly="sourceMode"
                                        @input="markCapitalTyped"
                                    />
                                    <p v-if="capitalPlan.minimum || capitalPlan.default" class="mt-1 text-xs text-slate-400">
                                        <span v-if="capitalPlan.minimum">
                                            Minimum <span class="font-mono">{{ formatCapital(capitalPlan.minimum) }}</span>
                                        </span>
                                        <span v-if="capitalPlan.default">
                                            <span v-if="capitalPlan.minimum">· </span>Default <span class="font-mono">{{ formatCapital(capitalPlan.default) }}</span>
                                        </span>
                                    </p>
                                    <p v-if="capitalMode === 'required'" class="mt-1 text-xs text-amber-300">
                                        Enter a capital amount in {{ quoteLabel }}.
                                    </p>
                                    <p class="mt-1 text-xs text-slate-400">
                                        Seeded into the bot's quote balance and spread across the ladder.
                                    </p>
                                    <p v-if="form.mode === 'live' && !sourceMode" class="mt-1 text-xs text-slate-400">
                                        <template v-if="prefillQuote">
                                            Prefilled from the free {{ prefillQuote }} balance minus
                                            {{ capitalReservePercent }}% reserve and
                                            {{ capitalReserveMinQuote }} minimum.
                                        </template>
                                        <span v-if="livePrefillHint" class="text-amber-300">{{ livePrefillHint }}</span>
                                        <span v-else>
                                            Balances are whole-account and shared; only one active live bot may use
                                            this credential.
                                        </span>
                                    </p>
                                    <InputError class="mt-2" :message="form.errors.capital_allocation" />
                                </div>

                                <div>
                                    <InputLabel for="center_price" :value="`Center price (${quoteLabel})`" />
                                    <div class="mt-1 flex gap-2">
                                        <TextInput id="center_price" v-model="form.center_price" class="block w-full" placeholder="50000" required :readonly="sourceMode" />
                                        <button
                                            v-if="!sourceMode"
                                            type="button"
                                            class="whitespace-nowrap rounded-md bg-slate-700 px-3 py-2 text-sm text-slate-100"
                                            :disabled="marketLoading"
                                            @click="useMarketPrice"
                                        >
                                            {{ marketLoading ? 'Checking...' : 'Use current price' }}
                                        </button>
                                    </div>
                                    <p v-if="unavailableNotice && !sourceMode" class="mt-2 text-sm text-amber-300">{{ unavailableNotice }}</p>
                                    <InputError class="mt-2" :message="form.errors.center_price" />
                                </div>
                            </div>
                        </div>
                    </template>

                    <template v-else>
                        <div class="space-y-4 border-t border-slate-700 pt-6">
                            <div>
                                <InputLabel for="strategy_key" value="Strategy" />
                                <div
                                    v-if="sourceMode"
                                    id="strategy_key"
                                    class="mt-1 rounded-md border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-slate-200"
                                    aria-readonly="true"
                                >
                                    {{ selectedStrategy?.label ?? form.strategy_key }}
                                </div>
                                <select v-else id="strategy_key" v-model="form.strategy_key" class="mt-1 block w-full rounded-md border-slate-500" @change="clearInactiveDistanceFields">
                                    <option v-for="strategy in strategyChoices" :key="strategy.key" :value="strategy.key">
                                        {{ strategy.label }}
                                    </option>
                                </select>
                                <p v-if="selectedStrategy" class="mt-2 text-sm text-slate-300">
                                    {{ selectedStrategy.description }}
                                </p>
                                <InputError class="mt-2" :message="form.errors.strategy_key" />
                            </div>

                            <div class="grid gap-6 md:grid-cols-2">
                                <div>
                                    <InputLabel for="capital_allocation" :value="`Capital allocation (${quoteLabel})`" />
                                    <TextInput
                                        id="capital_allocation"
                                        v-model="form.capital_allocation"
                                        class="mt-1 block w-full"
                                        required
                                        :readonly="sourceMode"
                                        @input="markCapitalTyped"
                                    />
                                    <p v-if="capitalPlan.minimum || capitalPlan.default" class="mt-1 text-xs text-slate-400">
                                        <span v-if="capitalPlan.minimum">
                                            Minimum <span class="font-mono">{{ formatCapital(capitalPlan.minimum) }}</span>
                                        </span>
                                        <span v-if="capitalPlan.default">
                                            <span v-if="capitalPlan.minimum">· </span>Default <span class="font-mono">{{ formatCapital(capitalPlan.default) }}</span>
                                        </span>
                                    </p>
                                    <p v-if="capitalMode === 'required'" class="mt-1 text-xs text-amber-300">
                                        Enter a capital amount in {{ quoteLabel }}.
                                    </p>
                                    <p v-if="form.mode === 'live' && !sourceMode" class="mt-1 text-xs text-slate-400">
                                        <template v-if="prefillQuote">
                                            Prefilled from the free {{ prefillQuote }} balance minus
                                            {{ capitalReservePercent }}% reserve and
                                            {{ capitalReserveMinQuote }} minimum.
                                        </template>
                                        <span v-if="livePrefillHint" class="text-amber-300">{{ livePrefillHint }}</span>
                                    </p>
                                    <InputError class="mt-2" :message="form.errors.capital_allocation" />
                                </div>

                                <div>
                                    <InputLabel for="fee_rate" value="Fee rate" />
                                    <TextInput id="fee_rate" v-model="form.fee_rate" class="mt-1 block w-full" :readonly="sourceMode" />
                                    <InputError class="mt-2" :message="form.errors.fee_rate" />
                                </div>

                                <div>
                                    <InputLabel for="center_price" :value="`Center price (${quoteLabel})`" />
                                    <div class="mt-1 flex gap-2">
                                        <TextInput id="center_price" v-model="form.center_price" class="block w-full" placeholder="50000" required :readonly="sourceMode" />
                                        <button
                                            v-if="!sourceMode"
                                            type="button"
                                            class="whitespace-nowrap rounded-md bg-slate-700 px-3 py-2 text-sm text-slate-100"
                                            :disabled="marketLoading"
                                            @click="useMarketPrice"
                                        >
                                            {{ marketLoading ? 'Checking...' : 'Use current price' }}
                                        </button>
                                    </div>
                                    <p v-if="unavailableNotice && !sourceMode" class="mt-2 text-sm text-amber-300">{{ unavailableNotice }}</p>
                                    <InputError class="mt-2" :message="form.errors.center_price" />
                                </div>

                                <div>
                                    <InputLabel for="level_count" value="Levels per side" />
                                    <TextInput id="level_count" v-model="form.level_count" type="number" min="1" max="50" class="mt-1 block w-full" required :readonly="sourceMode" />
                                    <p class="mt-1 text-xs text-slate-400">Each side places one order per level.</p>
                                    <InputError class="mt-2" :message="form.errors.level_count" />
                                </div>

                                <template v-if="!hideSharedSpacing">
                                    <div>
                                        <InputLabel for="spacing_type" value="Spacing type" />
                                        <div
                                            v-if="sourceMode"
                                            id="spacing_type"
                                            class="mt-1 rounded-md border border-slate-700 bg-slate-900 px-3 py-2 text-sm capitalize text-slate-200"
                                            aria-readonly="true"
                                        >
                                            {{ form.spacing_type }}
                                        </div>
                                        <select v-else id="spacing_type" v-model="form.spacing_type" class="mt-1 block w-full rounded-md border-slate-500">
                                            <option value="arithmetic">Arithmetic</option>
                                            <option value="geometric">Geometric</option>
                                        </select>
                                        <p class="mt-1 text-xs text-slate-400">
                                            Arithmetic is a fixed price gap. Geometric is a fixed percentage gap below 1.
                                        </p>
                                        <InputError class="mt-2" :message="form.errors.spacing_type" />
                                    </div>

                                    <div>
                                        <InputLabel for="spacing_value" :value="spacingValueLabel" />
                                        <TextInput id="spacing_value" v-model="form.spacing_value" class="mt-1 block w-full" placeholder="100" required :readonly="sourceMode" />
                                        <InputError class="mt-2" :message="form.errors.spacing_value" />
                                    </div>
                                </template>

                                <div>
                                    <InputLabel for="order_quantity" :value="`Order quantity (${baseLabel})`" />
                                    <TextInput id="order_quantity" v-model="form.order_quantity" class="mt-1 block w-full" required :readonly="sourceMode" />
                                    <p class="mt-1 text-xs text-slate-400">
                                        Base-asset amount for each level. The preview shows the resulting notional.
                                    </p>
                                    <InputError class="mt-2" :message="form.errors.order_quantity" />
                                </div>

                                <div v-if="isTrailing">
                                    <InputLabel for="trailing_distance" :value="`Trailing distance (${quoteLabel})`" />
                                    <TextInput id="trailing_distance" v-model="form.trailing_distance" class="mt-1 block w-full" :readonly="sourceMode" />
                                    <InputError class="mt-2" :message="form.errors.trailing_distance" />
                                </div>

                                <template v-if="isMartingale">
                                    <div>
                                        <InputLabel for="size_multiplier" value="Size multiplier" />
                                        <TextInput id="size_multiplier" v-model="form.size_multiplier" class="mt-1 block w-full" :readonly="sourceMode" />
                                        <InputError class="mt-2" :message="form.errors.size_multiplier" />
                                    </div>
                                    <div>
                                        <InputLabel for="max_order_quantity" :value="`Max order quantity (${baseLabel})`" />
                                        <TextInput id="max_order_quantity" v-model="form.max_order_quantity" class="mt-1 block w-full" :readonly="sourceMode" />
                                        <InputError class="mt-2" :message="form.errors.max_order_quantity" />
                                    </div>
                                    <div>
                                        <InputLabel for="max_increases" value="Max increases" />
                                        <TextInput id="max_increases" v-model="form.max_increases" type="number" min="0" class="mt-1 block w-full" :readonly="sourceMode" />
                                        <InputError class="mt-2" :message="form.errors.max_increases" />
                                    </div>
                                </template>

                                <template v-if="isDynamic">
                                    <div>
                                        <InputLabel for="min_spacing" :value="`Minimum spacing (${quoteLabel})`" />
                                        <TextInput id="min_spacing" v-model="form.min_spacing" class="mt-1 block w-full" :readonly="sourceMode" />
                                        <InputError class="mt-2" :message="form.errors.min_spacing" />
                                    </div>
                                    <div>
                                        <InputLabel for="max_spacing" :value="`Maximum spacing (${quoteLabel})`" />
                                        <TextInput id="max_spacing" v-model="form.max_spacing" class="mt-1 block w-full" :readonly="sourceMode" />
                                        <InputError class="mt-2" :message="form.errors.max_spacing" />
                                    </div>
                                    <div>
                                        <InputLabel for="initial_spacing" :value="`Initial spacing (${quoteLabel}, optional)`" />
                                        <TextInput id="initial_spacing" v-model="form.initial_spacing" class="mt-1 block w-full" :readonly="sourceMode" />
                                        <InputError class="mt-2" :message="form.errors.initial_spacing" />
                                    </div>
                                    <div>
                                        <InputLabel for="volatility_multiplier" value="Volatility multiplier" />
                                        <TextInput id="volatility_multiplier" v-model="form.volatility_multiplier" class="mt-1 block w-full" :readonly="sourceMode" />
                                        <InputError class="mt-2" :message="form.errors.volatility_multiplier" />
                                    </div>
                                    <div>
                                        <InputLabel for="recalculation_interval_seconds" value="Recalculation interval (seconds)" />
                                        <TextInput id="recalculation_interval_seconds" v-model="form.recalculation_interval_seconds" type="number" min="1" class="mt-1 block w-full" :readonly="sourceMode" />
                                        <InputError class="mt-2" :message="form.errors.recalculation_interval_seconds" />
                                    </div>
                                    <div>
                                        <InputLabel for="spacing_hysteresis_percent" value="Spacing hysteresis (%)" />
                                        <TextInput id="spacing_hysteresis_percent" v-model="form.spacing_hysteresis_percent" type="number" min="0" max="90" step="0.1" class="mt-1 block w-full" />
                                        <InputError class="mt-2" :message="form.errors.spacing_hysteresis_percent" />
                                    </div>
                                </template>
                            </div>
                        </div>
                    </template>

                    <div v-if="previewError" class="rounded border border-rose-800 bg-rose-950 p-3 text-sm text-rose-200">
                        {{ previewError }}
                    </div>

                    <PlanPreview
                        :plan="preview?.plan"
                        :limits="preview?.limits"
                        :market="preview?.market"
                        :quote="previewQuote"
                        :price-precision="previewPricePrecision"
                        :amount-precision="previewAmountPrecision"
                        :loading="previewLoading"
                    />

                    <p class="text-xs text-slate-400">
                        Not sure about a value? See
                        <a
                            class="underline"
                            href="https://github.com/johnson407/trading-bot/blob/main/docs/bot-parameters.md"
                            target="_blank"
                            rel="noreferrer"
                        >the bot parameter guide</a>.
                    </p>

                    <div class="flex items-center justify-end gap-4">
                        <Link :href="route('bots.index')" class="text-sm text-slate-300 underline">Cancel</Link>
                        <PrimaryButton :disabled="form.processing || !priceReady || marketPending || hasSetupProblems">Create bot</PrimaryButton>
                    </div>
                </form>
            </div>
        </div>
    </AuthenticatedLayout>
</template>
