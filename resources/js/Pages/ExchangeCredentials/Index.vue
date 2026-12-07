<script setup>
import AuthenticatedLayout from '@/Layouts/AuthenticatedLayout.vue';
import { Head, Link, router } from '@inertiajs/vue3';

defineProps({
    credentials: { type: Array, default: () => [] },
});

const revoke = (credential) => {
    if (confirm(`Revoke the ${credential.label} credential? Its stored keys will be cleared.`)) {
        router.post(route('exchange-credentials.revoke', credential.id));
    }
};

const destroy = (credential) => {
    if (confirm(`Delete the ${credential.label} credential?`)) {
        router.delete(route('exchange-credentials.destroy', credential.id));
    }
};

const timestamp = (value) => (value ? new Date(value).toLocaleString() : '—');
</script>

<template>
    <Head title="Exchange credentials" />
    <AuthenticatedLayout>
        <template #header>
            <div class="flex items-center justify-between">
                <h2 class="text-xl font-semibold leading-tight text-slate-100">Exchange credentials</h2>
                <Link :href="route('exchange-credentials.create')"
                    class="rounded-md bg-blue-700 px-4 py-2 text-sm font-semibold text-white hover:bg-blue-800">
                    Add credential
                </Link>
            </div>
        </template>

        <div class="py-8">
            <div class="mx-auto max-w-5xl px-4 sm:px-6 lg:px-8">
                <p v-if="$page.props.errors?.credential" class="mb-4 rounded-md border border-rose-700 bg-rose-950 px-4 py-3 text-sm text-rose-200">
                    {{ $page.props.errors.credential }}
                </p>
                <div class="overflow-x-auto bg-slate-800 shadow sm:rounded-lg">
                    <table class="min-w-full divide-y divide-slate-700 text-sm">
                        <thead class="bg-slate-900 text-left text-xs uppercase text-slate-300">
                            <tr>
                                <th class="px-6 py-3">Label</th>
                                <th class="px-6 py-3">Exchange</th>
                                <th class="px-6 py-3">API key</th>
                                <th class="px-6 py-3">Mode</th>
                                <th class="px-6 py-3">Status</th>
                                <th class="px-6 py-3">Updated</th>
                                <th class="px-6 py-3"></th>
                            </tr>
                        </thead>
                        <tbody class="divide-y divide-slate-700">
                            <tr v-for="credential in credentials" :key="credential.id">
                                <td class="px-6 py-4 font-medium text-slate-100">{{ credential.label }}</td>
                                <td class="px-6 py-4 capitalize">{{ credential.exchange }}</td>
                                <td class="px-6 py-4 font-mono text-slate-300">{{ credential.masked_key }}</td>
                                <td class="px-6 py-4">{{ credential.testnet ? 'Testnet' : 'Real' }}</td>
                                <td class="px-6 py-4">
                                    <span v-if="credential.revoked_at" class="text-amber-300">Revoked</span>
                                    <span v-else class="text-emerald-300">Active</span>
                                </td>
                                <td class="px-6 py-4 text-slate-300">{{ timestamp(credential.updated_at) }}</td>
                                <td class="px-6 py-4 text-right">
                                    <Link v-if="!credential.revoked_at" :href="route('exchange-credentials.edit', credential.id)"
                                        class="text-blue-300 hover:text-blue-200">Edit</Link>
                                    <button v-if="!credential.revoked_at" type="button"
                                        class="ml-4 text-amber-300 hover:text-amber-200" @click="revoke(credential)">
                                        Revoke
                                    </button>
                                    <button type="button" class="ml-4 text-rose-300 hover:text-rose-200" @click="destroy(credential)">
                                        Delete
                                    </button>
                                </td>
                            </tr>
                            <tr v-if="credentials.length === 0">
                                <td colspan="7" class="px-6 py-8 text-center text-slate-300">No credentials stored.</td>
                            </tr>
                        </tbody>
                    </table>
                </div>
                <p class="mt-3 text-xs text-slate-300">
                    Secrets are encrypted at rest and never displayed after saving. A user may keep multiple labeled
                    credentials per exchange, for example real and testnet.
                </p>
            </div>
        </div>
    </AuthenticatedLayout>
</template>
