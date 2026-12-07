<script setup>
import AuthenticatedLayout from '@/Layouts/AuthenticatedLayout.vue';
import { formatPrice } from '@/Support/gridActivity.js';
import { formatMoney, formatQuantity, formatSignedMoney, submittedMoney } from '@/Support/money.js';
import { Head, Link, router, useForm, usePage } from '@inertiajs/vue3';
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';

const props = defineProps({
    bot: { type: Object, required: true },
    grid: { type: Object, default: null },
    openOrders: { type: Array, default: () => [] },
    recentFills: { type: Array, default: () => [] },
    inventory: { type: Object, required: true },
    pnl: { type: Object, required: true },
    riskLimits: { type: Array, default: () => [] },
    canArchive: { type: Boolean, default: false },
    backtestComparison: { type: Object, default: null },
});

let timer = null;

onMounted(() => {
    timer = setInterval(() => {
        router.reload({
            only: [
                'bot',
                'grid',
                'openOrders',
                'recentFills',
                'inventory',
                'pnl',
                'canArchive',
                ...(props.backtestComparison ? ['backtestComparison'] : []),
            ],
            preserveScroll: true,
            preserveState: true,
        });
    }, 5000);
});

onUnmounted(() => {
    if (timer) clearInterval(timer);
});

const timestamp = (value) => (value ? new Date(value).toLocaleString() : '—');
const quote = computed(() => props.bot.quote_asset ?? null);
const pricePrecision = computed(() => props.bot.price_precision ?? null);
const amountPrecision = computed(() => props.bot.amount_precision ?? null);
const money = (value, precisionType = 'amount') => {
    if (value === null || value === undefined || value === '') {
        return '—';
    }

    if (!quote.value) {
        return String(value);
    }

    return formatMoney(value, {
        quote: quote.value,
        precision: precisionType === 'price' ? pricePrecision.value : amountPrecision.value,
        precisionType,
    });
};
const signedMoney = (value) => {
    if (value === null || value === undefined || value === '') {
        return '—';
    }

    if (!quote.value) {
        return String(value);
    }

    return formatSignedMoney(value, {
        quote: quote.value,
        precision: amountPrecision.value,
    });
};
const feeMoney = (fill) => {
    const feeQuote = fill.fee_currency || quote.value;

    if (!feeQuote) {
        return String(fill.fee);
    }

    return formatMoney(fill.fee, {
        quote: feeQuote,
        precision: feeQuote === quote.value ? amountPrecision.value : null,
    });
};
const comparisonMoney = (value) => (value === null || value === undefined || value === '' ? '—' : money(value));
const comparisonSignedMoney = (value) => (value === null || value === undefined || value === '' ? '—' : signedMoney(value));
const comparisonPercent = (value) => (value === null || value === undefined || value === '' ? '—' : `${value}%`);
const comparisonSignedPercent = (value) => {
    if (value === null || value === undefined || value === '') return '—';

    return `${String(value).startsWith('-') ? '' : '+'}${value} pp`;
};
const comparisonCount = (value) => (value === null || value === undefined || value === '' ? '—' : value);

const ordersByGridLevel = computed(() => {
    const orders = {};
    for (const order of props.openOrders) {
        if (order.grid_level_id !== null && order.grid_level_id !== undefined) {
            orders[order.grid_level_id] = order;
        }
    }

    return orders;
});
const orderForLevel = (level) => ordersByGridLevel.value[level.id] ?? null;
const moneyClass = (value) => {
    const formatted = signedMoney(value);

    // Negative dust below a USD-like quote's two decimals renders as
    // `>-0.01`, so the leading sign is not always `-`.
    if (formatted.startsWith('-') || formatted.startsWith('>')) {
        return 'text-rose-300';
    }

    return formatted === '0.00' || formatted === '0' ? 'text-slate-100' : 'text-emerald-300';
};
const spacingLabel = computed(() => {
    const type = props.grid?.spacing_type;
    const spacing = props.grid?.spacing_value;

    if (!spacing) {
        return type === 'dynamic' ? 'Not computed yet' : '—';
    }

    if (type === 'geometric') {
        return `Geometric · ${(Number(spacing) * 100).toFixed(2)}%`;
    }

    if (type === 'dynamic') {
        return `Dynamic · ${formatPrice(spacing, { quote: quote.value, precision: pricePrecision.value })}`;
    }

    return `Arithmetic · ${formatPrice(spacing, { quote: quote.value, precision: pricePrecision.value })}`;
});

const page = usePage();
const confirmation = ref('');
const rangeLowRaw = ref(props.bot.range_low ?? '');
const rangeHighRaw = ref(props.bot.range_high ?? '');
const displayMoney = (value) => (value === null || value === undefined || value === '' ? '' : money(value, 'price'));
const exitForm = useForm({
    stop_loss_percent: props.bot.stop_loss_percent ?? '',
    take_profit_percent: props.bot.take_profit_percent ?? '',
    range_low: displayMoney(rangeLowRaw.value),
    range_high: displayMoney(rangeHighRaw.value),
});
const saveExitGuard = () => {
    const submitted = {
        stop_loss_percent: exitForm.stop_loss_percent,
        take_profit_percent: exitForm.take_profit_percent,
        range_low: submittedMoney(exitForm.range_low, displayMoney(rangeLowRaw.value), rangeLowRaw.value),
        range_high: submittedMoney(exitForm.range_high, displayMoney(rangeHighRaw.value), rangeHighRaw.value),
    };

    exitForm.transform(() => submitted).patch(route('bots.exit-guard.update', props.bot.id), {
        preserveScroll: true,
        onSuccess: () => {
            rangeLowRaw.value = submitted.range_low;
            rangeHighRaw.value = submitted.range_high;
            exitForm.range_low = displayMoney(submitted.range_low);
            exitForm.range_high = displayMoney(submitted.range_high);
            exitForm.defaults();
        },
    });
};

watch(
    () => [props.bot.stop_loss_percent, props.bot.take_profit_percent, props.bot.range_low, props.bot.range_high],
    ([stopLoss, takeProfit, rangeLow, rangeHigh]) => {
        if (exitForm.processing || exitForm.isDirty) return;

        rangeLowRaw.value = rangeLow ?? '';
        rangeHighRaw.value = rangeHigh ?? '';

        exitForm.stop_loss_percent = stopLoss ?? '';
        exitForm.take_profit_percent = takeProfit ?? '';
        exitForm.range_low = displayMoney(rangeLow);
        exitForm.range_high = displayMoney(rangeHigh);
        exitForm.defaults();
    },
);

const start = () => router.post(route('bots.start', props.bot.id), { confirmation: confirmation.value }, { preserveScroll: true });
const pause = () => router.post(route('bots.pause', props.bot.id), {}, { preserveScroll: true });
const stop = () => router.post(route('bots.stop', props.bot.id), {}, { preserveScroll: true });
const archive = () => {
    if (confirm(`Archive ${props.bot.name}? It will disappear from the active list. Residual inventory is not sold.`)) {
        router.delete(route('bots.destroy', props.bot.id), { preserveScroll: true });
    }
};
const cancelOrder = (order) => router.post(route('bots.orders.cancel', [props.bot.id, order.id]), {}, { preserveScroll: true });
const levelState = (state) => ({
    idle: 'bg-slate-700 text-slate-300',
    open: 'bg-blue-950 text-blue-200',
    filled: 'bg-emerald-950 text-emerald-300',
    canceled: 'bg-rose-950 text-rose-200',
}[state] ?? 'bg-slate-700 text-slate-300');
</script>

<template>
    <Head :title="`Bot ${bot.name}`" />

    <AuthenticatedLayout>
        <div class="mx-auto max-w-7xl px-4 pb-10 pt-5 sm:px-6 sm:pt-6 lg:px-8">
            <Link :href="route('bots.index')" class="text-xs text-blue-300 hover:text-blue-200 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-300">
                Back to bots
            </Link>

            <header class="mt-1 flex flex-wrap items-start justify-between gap-4">
                <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-2">
                        <h1 class="text-xl font-semibold leading-tight text-slate-100">{{ bot.name }}</h1>
                        <span class="rounded-full bg-slate-700 px-2 py-0.5 text-xs font-medium capitalize text-slate-200">{{ bot.mode }}</span>
                        <span
                            class="rounded-full px-2 py-0.5 text-xs font-medium capitalize"
                            :class="bot.status === 'running' ? 'bg-emerald-950 text-emerald-200' : bot.status === 'paused' ? 'bg-amber-950 text-amber-200' : 'bg-slate-700 text-slate-200'"
                        >{{ bot.status }}</span>
                        <span class="rounded-full bg-slate-700 px-2 py-0.5 text-xs font-medium capitalize text-slate-300">
                            Desired: {{ bot.desired_status }}
                        </span>
                    </div>
                    <p class="mt-1 text-sm text-slate-400">
                        {{ bot.symbol }} · {{ bot.strategy_key }} · {{ bot.exchange }}
                        <span v-if="bot.credential_label">
                            · {{ bot.credential_label }} ({{ bot.credential_testnet ? 'testnet' : 'real' }})
                        </span>
                    </p>
                </div>

                <div class="flex flex-col items-end gap-2">
                    <div class="flex flex-wrap justify-end gap-2">
                        <button v-if="bot.status !== 'running'" type="button" class="rounded-md bg-emerald-700 px-3 py-1.5 text-xs font-semibold uppercase tracking-widest text-white hover:bg-emerald-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-300" @click="start">Start</button>
                        <button v-if="bot.status === 'running'" type="button" class="rounded-md bg-amber-700 px-3 py-1.5 text-xs font-semibold uppercase tracking-widest text-white hover:bg-amber-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-amber-300" @click="pause">Pause</button>
                        <button v-if="bot.status !== 'stopped'" type="button" class="rounded-md bg-rose-700 px-3 py-1.5 text-xs font-semibold uppercase tracking-widest text-white hover:bg-rose-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-rose-300" @click="stop">Stop</button>
                        <button v-if="canArchive" type="button" class="rounded-md border border-rose-400 px-3 py-1.5 text-xs font-semibold uppercase tracking-widest text-rose-200 hover:bg-rose-950 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-rose-300" @click="archive">Archive</button>
                    </div>
                    <div class="flex flex-wrap justify-end gap-3 text-xs">
                        <Link
                            v-if="['idle', 'stopped'].includes(bot.status) || (bot.status === 'running' && bot.mode === 'paper')"
                            :href="route('bots.edit', bot.id)"
                            class="text-blue-300 hover:text-blue-200 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-300"
                        >
                            Edit
                        </Link>
                        <Link :href="route('bots.grid-activity', bot.id)" class="text-blue-300 hover:text-blue-200 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-300">Grid activity</Link>
                        <Link :href="route('bots.activity', bot.id)" class="text-blue-300 hover:text-blue-200 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-300">Activity log</Link>
                    </div>
                </div>
            </header>

            <div v-if="bot.mode === 'live' && bot.status !== 'running'" class="mt-4 rounded-lg border border-slate-700 bg-slate-800 p-4">
                <label class="block text-sm font-medium text-slate-200" :for="`confirmation-${bot.id}`">Type "{{ bot.name }} on {{ bot.exchange }}" to confirm live trading</label>
                <input :id="`confirmation-${bot.id}`" v-model="confirmation" class="mt-1 w-full rounded border-slate-500 shadow-sm" :placeholder="`${bot.name} on ${bot.exchange}`" />
            </div>
            <p v-if="page.props.errors?.confirmation" class="mt-3 text-sm text-rose-300">{{ page.props.errors.confirmation }}</p>
            <p v-if="page.props.errors?.action" class="mt-3 text-sm text-rose-300">{{ page.props.errors.action }}</p>
            <p v-if="page.props.errors?.engine" class="mt-3 text-sm text-rose-300">{{ page.props.errors.engine }}</p>

            <div class="mt-4 rounded-lg border border-slate-700 bg-slate-800 p-4 sm:p-5 lg:mt-5">
                <dl class="grid grid-cols-2 gap-4 sm:grid-cols-4 [&>div]:min-w-0 [&>div>dd]:break-words">
                    <div>
                        <dt class="text-xs uppercase tracking-wide text-slate-400">Realized P&amp;L</dt>
                        <dd class="mt-1 text-lg font-semibold tabular-nums" :class="moneyClass(pnl.realized)">
                            {{ signedMoney(pnl.realized) }} <span class="text-xs font-normal text-slate-400">{{ quote }}</span>
                        </dd>
                    </div>
                    <div>
                        <dt class="text-xs uppercase tracking-wide text-slate-400">Unrealized P&amp;L</dt>
                        <dd class="mt-1 text-lg font-semibold tabular-nums" :class="moneyClass(pnl.unrealized)">
                            {{ signedMoney(pnl.unrealized) }} <span class="text-xs font-normal text-slate-400">{{ quote }}</span>
                        </dd>
                    </div>
                    <div>
                        <dt class="text-xs uppercase tracking-wide text-slate-400">Fees paid</dt>
                        <dd class="mt-1 text-lg font-semibold tabular-nums text-slate-100">
                            {{ money(pnl.fees_paid) }} <span class="text-xs font-normal text-slate-400">{{ quote }}</span>
                        </dd>
                    </div>
                    <div>
                        <dt class="text-xs uppercase tracking-wide text-slate-400">Base inventory</dt>
                        <dd class="mt-1 text-lg font-semibold tabular-nums text-slate-100">{{ formatQuantity(inventory.base) }}</dd>
                    </div>
                </dl>
            </div>

            <div class="mt-4 grid grid-cols-1 gap-4 lg:mt-5 lg:grid-cols-12 lg:gap-5">
                <section class="rounded-lg border border-slate-700 bg-slate-800 p-4 sm:p-5 lg:col-span-8" aria-labelledby="open-orders-heading">
                    <div class="flex items-center justify-between gap-3">
                        <h2 id="open-orders-heading" class="text-sm font-semibold text-slate-100">Open orders</h2>
                        <span class="rounded-full bg-slate-700 px-2 py-0.5 text-xs font-semibold tabular-nums text-slate-200">{{ openOrders.length }}</span>
                    </div>
                    <div v-if="openOrders.length === 0" class="mt-3 text-sm text-slate-300">No open orders.</div>
                    <div v-else class="mt-3 overflow-x-auto">
                        <table class="min-w-full text-sm">
                            <thead class="text-left text-xs uppercase tracking-wide text-slate-400">
                                <tr>
                                    <th scope="col" class="py-2 pr-4 font-medium">Side</th>
                                    <th scope="col" class="py-2 pr-4 font-medium">Price</th>
                                    <th scope="col" class="py-2 pr-4 font-medium">Quantity</th>
                                    <th scope="col" class="py-2 pr-4 font-medium">Status</th>
                                    <th scope="col" class="py-2 text-right"><span class="sr-only">Actions</span></th>
                                </tr>
                            </thead>
                            <tbody class="divide-y divide-slate-700">
                                <tr v-for="order in openOrders" :key="order.id">
                                    <td class="py-2 pr-4 capitalize" :class="order.side === 'buy' ? 'text-emerald-300' : 'text-rose-300'">{{ order.side }}</td>
                                    <td class="py-2 pr-4 font-mono tabular-nums">{{ money(order.price, 'price') }}</td>
                                    <td class="py-2 pr-4 font-mono tabular-nums">{{ formatQuantity(order.quantity) }}</td>
                                    <td class="py-2 pr-4 capitalize text-slate-300">{{ order.status }}</td>
                                    <td class="py-2 text-right">
                                        <button type="button" class="rounded bg-rose-700 px-2.5 py-1 text-xs font-semibold text-white hover:bg-rose-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-rose-300" @click="cancelOrder(order)">Cancel</button>
                                    </td>
                                </tr>
                            </tbody>
                        </table>
                    </div>
                </section>

                <aside class="rounded-lg border border-slate-700 bg-slate-800 p-4 sm:p-5 lg:col-span-4" aria-labelledby="inventory-heading">
                    <h2 id="inventory-heading" class="text-sm font-semibold text-slate-100">Inventory</h2>
                    <dl class="mt-3 space-y-2 text-sm">
                        <div class="flex justify-between gap-3">
                            <dt class="text-slate-400">Quote inventory</dt>
                            <dd class="font-mono tabular-nums">
                                {{ money(inventory.quote) }} <span class="text-xs text-slate-400">{{ quote }}</span>
                            </dd>
                        </div>
                        <div class="flex justify-between gap-3"><dt class="text-slate-400">Average entry</dt><dd class="font-mono tabular-nums">{{ money(inventory.average_entry_price, 'price') }}</dd></div>
                        <div class="flex justify-between gap-3"><dt class="text-slate-400">Reference price</dt><dd class="font-mono tabular-nums">{{ money(inventory.reference_price, 'price') }}</dd></div>
                    </dl>
                </aside>
            </div>

            <div class="mt-4 grid grid-cols-1 gap-4 lg:mt-5 lg:grid-cols-12 lg:gap-5">
                <section class="rounded-lg border border-slate-700 bg-slate-800 p-4 sm:p-5 lg:col-span-8" aria-labelledby="recent-fills-heading">
                    <div class="flex items-center justify-between gap-3">
                        <h2 id="recent-fills-heading" class="text-sm font-semibold text-slate-100">Recent fills</h2>
                        <span class="text-xs text-slate-400">{{ recentFills.length }} shown</span>
                    </div>
                    <div v-if="recentFills.length === 0" class="mt-3 text-sm text-slate-300">No fills yet.</div>
                    <div v-else class="mt-3 overflow-x-auto">
                        <table class="min-w-full text-sm">
                            <thead class="text-left text-xs uppercase tracking-wide text-slate-400">
                                <tr>
                                    <th scope="col" class="py-2 pr-4 font-medium">Side</th>
                                    <th scope="col" class="py-2 pr-4 font-medium">Price</th>
                                    <th scope="col" class="py-2 pr-4 font-medium">Quantity</th>
                                    <th scope="col" class="py-2 pr-4 font-medium">Fee</th>
                                    <th scope="col" class="py-2 font-medium">Time</th>
                                </tr>
                            </thead>
                            <tbody class="divide-y divide-slate-700">
                                <tr v-for="fill in recentFills" :key="fill.id">
                                    <td class="py-2 pr-4 capitalize" :class="fill.side === 'buy' ? 'text-emerald-300' : 'text-rose-300'">{{ fill.side }}</td>
                                    <td class="py-2 pr-4 font-mono tabular-nums">{{ money(fill.price, 'price') }}</td>
                                    <td class="py-2 pr-4 font-mono tabular-nums">{{ formatQuantity(fill.quantity) }}</td>
                                    <td class="py-2 pr-4 font-mono tabular-nums">{{ feeMoney(fill) }} <span class="text-xs text-slate-400">{{ fill.fee_currency || quote }}</span></td>
                                    <td class="py-2 text-xs text-slate-400">{{ timestamp(fill.filled_at) }}</td>
                                </tr>
                            </tbody>
                        </table>
                    </div>
                </section>

                <aside class="rounded-lg border border-slate-700 bg-slate-800 p-4 sm:p-5 lg:col-span-4" aria-labelledby="grid-ladder-heading">
                    <h2 id="grid-ladder-heading" class="text-sm font-semibold text-slate-100">Grid ladder</h2>
                    <p v-if="grid" class="mt-1 text-xs text-slate-400">
                        Center {{ money(grid.center_price, 'price') }} · {{ grid.levels.length }} {{ grid.levels.length === 1 ? 'level' : 'levels' }} · {{ spacingLabel }}
                    </p>
                    <div v-if="!grid" class="mt-3 text-sm text-slate-300">No active grid yet.</div>
                    <ul
                        v-else
                        class="mt-3 max-h-64 space-y-2 overflow-y-auto pr-1 focus:outline-none focus-visible:ring-2 focus-visible:ring-blue-300"
                        tabindex="0"
                        aria-label="Grid ladder levels"
                    >
                        <li v-for="level in [...grid.levels].reverse()" :key="level.id" class="flex items-start justify-between gap-3 rounded border border-slate-700 px-3 py-2">
                            <div class="min-w-0">
                                <div class="flex flex-wrap items-center gap-2">
                                    <span class="text-xs font-medium uppercase" :class="level.side === 'buy' ? 'text-emerald-300' : 'text-rose-300'">{{ level.side }}</span>
                                    <span v-if="orderForLevel(level) && orderForLevel(level).side !== level.side" class="rounded px-1.5 py-0.5 text-xs uppercase" :class="orderForLevel(level).side === 'buy' ? 'bg-emerald-950 text-emerald-300' : 'bg-rose-950 text-rose-300'">order {{ orderForLevel(level).side }}</span>
                                </div>
                                <p class="mt-0.5 text-xs text-slate-400">Level {{ level.sequence }}</p>
                            </div>
                            <div class="shrink-0 text-right">
                                <p class="font-mono text-sm tabular-nums">{{ money(level.price, 'price') }}</p>
                                <span class="mt-0.5 inline-block rounded px-1.5 py-0.5 text-xs" :class="levelState(level.state)">{{ level.state }}</span>
                            </div>
                        </li>
                    </ul>
                </aside>
            </div>

            <div class="mt-4 grid grid-cols-1 gap-4 lg:mt-5 lg:grid-cols-2 lg:gap-5">
                <section class="rounded-lg border border-slate-700 bg-slate-800 p-4 sm:p-5" aria-labelledby="protective-exits-heading">
                    <h2 id="protective-exits-heading" class="text-sm font-semibold text-slate-100">Protective exits</h2>
                    <p class="mt-1 text-sm text-slate-400">Optional. A trigger pauses this bot and cancels its open orders; it does not sell inventory. Leave a field blank to disable that rule.</p>
                    <form class="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2" @submit.prevent="saveExitGuard">
                        <div>
                            <label class="block text-sm font-medium text-slate-200" :for="`stop-loss-${bot.id}`">Stop-loss percent</label>
                            <input :id="`stop-loss-${bot.id}`" v-model="exitForm.stop_loss_percent" type="number" min="0.0001" max="99.9999" step="0.0001" placeholder="Off" class="mt-1 w-full rounded border-slate-500 shadow-sm" />
                            <p v-if="exitForm.errors.stop_loss_percent" class="mt-1 text-sm text-rose-300">{{ exitForm.errors.stop_loss_percent }}</p>
                        </div>
                        <div>
                            <label class="block text-sm font-medium text-slate-200" :for="`take-profit-${bot.id}`">Take-profit percent</label>
                            <input :id="`take-profit-${bot.id}`" v-model="exitForm.take_profit_percent" type="number" min="0.0001" max="99.9999" step="0.0001" placeholder="Off" class="mt-1 w-full rounded border-slate-500 shadow-sm" />
                            <p v-if="exitForm.errors.take_profit_percent" class="mt-1 text-sm text-rose-300">{{ exitForm.errors.take_profit_percent }}</p>
                        </div>
                        <div>
                            <label class="block text-sm font-medium text-slate-200" :for="`range-low-${bot.id}`">Range low</label>
                            <input :id="`range-low-${bot.id}`" v-model="exitForm.range_low" type="number" min="0.00000001" max="99999999.99999999" step="0.00000001" placeholder="Off" class="mt-1 w-full rounded border-slate-500 shadow-sm" />
                            <p v-if="exitForm.errors.range_low" class="mt-1 text-sm text-rose-300">{{ exitForm.errors.range_low }}</p>
                        </div>
                        <div>
                            <label class="block text-sm font-medium text-slate-200" :for="`range-high-${bot.id}`">Range high</label>
                            <input :id="`range-high-${bot.id}`" v-model="exitForm.range_high" type="number" min="0.00000001" max="99999999.99999999" step="0.00000001" placeholder="Off" class="mt-1 w-full rounded border-slate-500 shadow-sm" />
                            <p v-if="exitForm.errors.range_high" class="mt-1 text-sm text-rose-300">{{ exitForm.errors.range_high }}</p>
                        </div>
                        <div class="sm:col-span-2">
                            <button type="submit" :disabled="exitForm.processing" class="rounded bg-blue-600 px-4 py-2 text-sm font-medium text-white hover:bg-blue-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-300 disabled:opacity-50">Save protective exits</button>
                        </div>
                    </form>
                </section>

                <section class="rounded-lg border border-slate-700 bg-slate-800 p-4 sm:p-5" aria-labelledby="risk-limits-heading">
                    <h2 id="risk-limits-heading" class="text-sm font-semibold text-slate-100">Risk limits</h2>
                    <div v-if="riskLimits.length === 0" class="mt-3 text-sm text-slate-300">No risk limits configured.</div>
                    <div v-else class="mt-3 space-y-2">
                        <div v-for="limit in riskLimits" :key="limit.scope" class="rounded border border-slate-700 p-3 text-sm">
                            <p class="font-medium capitalize">{{ limit.scope }} scope</p>
                            <p class="mt-1 text-slate-300">Max position {{ money(limit.max_position_notional) }} {{ quote }} · Max orders {{ limit.max_open_orders }} · Daily loss {{ money(limit.daily_loss_limit) }} {{ quote }}</p>
                        </div>
                    </div>
                </section>
            </div>

            <details v-if="backtestComparison" class="mt-4 rounded-lg border border-slate-700 bg-slate-800 lg:mt-5">
                <summary class="flex cursor-pointer flex-wrap items-center justify-between gap-3 px-4 py-3 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-300 sm:px-5">
                    <h2 class="text-sm font-semibold text-slate-100">Backtest comparison</h2>
                    <span v-if="backtestComparison.modified" class="rounded bg-amber-900 px-3 py-1 text-xs font-semibold uppercase tracking-wide text-amber-200">
                        Modified since creation
                    </span>
                </summary>
                <div class="border-t border-slate-700 px-4 pb-4 pt-3 sm:px-5">
                    <p class="text-sm text-slate-300">
                        <Link v-if="backtestComparison.source.id" :href="route('backtests.show', backtestComparison.source.id)" class="rounded text-blue-300 underline focus:outline-none focus-visible:ring-2 focus-visible:ring-blue-300">
                            {{ backtestComparison.source.name }}
                        </Link>
                        <span v-else>{{ backtestComparison.source.name }}</span>
                        <span v-if="backtestComparison.source.symbol"> · {{ backtestComparison.source.symbol }}</span>
                        <span v-if="backtestComparison.source.timeframe"> · {{ backtestComparison.source.timeframe }}</span>
                    </p>
                    <p class="mt-1 text-xs text-slate-400">
                        {{ timestamp(backtestComparison.source.start_at) }} to {{ timestamp(backtestComparison.source.end_at) }}
                        <span v-if="backtestComparison.source.status"> · {{ backtestComparison.source.status }}</span>
                    </p>

                    <div class="mt-3 grid grid-cols-1 gap-3 md:grid-cols-2">
                        <div class="rounded border border-slate-700 p-3">
                            <h3 class="text-sm font-semibold text-slate-100">Source backtest</h3>
                            <p v-if="!backtestComparison.source.metrics_available" class="mt-1 text-xs text-amber-300">Metrics unavailable for this run.</p>
                            <dl class="mt-2 space-y-1.5 text-sm">
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Capital</dt><dd class="font-mono tabular-nums">{{ comparisonMoney(backtestComparison.source.capital_allocation) }}</dd></div>
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Net P&amp;L</dt><dd class="font-mono tabular-nums">{{ comparisonSignedMoney(backtestComparison.source.net_pnl) }}</dd></div>
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Return</dt><dd class="font-mono tabular-nums">{{ comparisonPercent(backtestComparison.source.return_percent) }}</dd></div>
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Fees</dt><dd class="font-mono tabular-nums">{{ comparisonMoney(backtestComparison.source.fees) }}</dd></div>
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Fills</dt><dd class="font-mono tabular-nums">{{ comparisonCount(backtestComparison.source.fill_count) }}</dd></div>
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Max drawdown</dt><dd class="font-mono tabular-nums">{{ comparisonMoney(backtestComparison.source.max_drawdown) }} <span v-if="backtestComparison.source.max_drawdown_percent !== null" class="text-slate-400">({{ comparisonPercent(backtestComparison.source.max_drawdown_percent) }})</span></dd></div>
                            </dl>
                        </div>

                        <div class="rounded border border-slate-700 p-3">
                            <h3 class="text-sm font-semibold text-slate-100">Paper bot</h3>
                            <dl class="mt-2 space-y-1.5 text-sm">
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Capital</dt><dd class="font-mono tabular-nums">{{ comparisonMoney(backtestComparison.paper.capital_allocation) }}</dd></div>
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Net P&amp;L</dt><dd class="font-mono tabular-nums">{{ comparisonSignedMoney(backtestComparison.paper.net_pnl) }}</dd></div>
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Return</dt><dd class="font-mono tabular-nums">{{ comparisonPercent(backtestComparison.paper.return_percent) }}</dd></div>
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Fees</dt><dd class="font-mono tabular-nums">{{ comparisonMoney(backtestComparison.paper.fees) }}</dd></div>
                                <div class="flex justify-between gap-4"><dt class="text-slate-400">Fills</dt><dd class="font-mono tabular-nums">{{ comparisonCount(backtestComparison.paper.fill_count) }}</dd></div>
                            </dl>
                        </div>
                    </div>

                    <div class="mt-3 grid grid-cols-2 gap-2 text-sm md:grid-cols-4">
                        <div class="rounded bg-slate-900 p-2.5">
                            <p class="text-xs uppercase text-slate-400">Net P&amp;L delta</p>
                            <p class="mt-1 font-mono tabular-nums">{{ comparisonSignedMoney(backtestComparison.deltas.net_pnl) }}</p>
                        </div>
                        <div class="rounded bg-slate-900 p-2.5">
                            <p class="text-xs uppercase text-slate-400">Return delta</p>
                            <p class="mt-1 font-mono tabular-nums">{{ comparisonSignedPercent(backtestComparison.deltas.return_percent_points) }}</p>
                        </div>
                        <div class="rounded bg-slate-900 p-2.5">
                            <p class="text-xs uppercase text-slate-400">Fees delta</p>
                            <p class="mt-1 font-mono tabular-nums">{{ comparisonSignedMoney(backtestComparison.deltas.fees) }}</p>
                        </div>
                        <div class="rounded bg-slate-900 p-2.5">
                            <p class="text-xs uppercase text-slate-400">Fills delta</p>
                            <p class="mt-1 font-mono tabular-nums">{{ comparisonCount(backtestComparison.deltas.fill_count) }}</p>
                        </div>
                    </div>

                    <p class="mt-3 text-xs text-slate-400">{{ backtestComparison.caveat }}</p>
                </div>
            </details>
        </div>
    </AuthenticatedLayout>
</template>
