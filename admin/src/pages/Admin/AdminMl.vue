<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import axios from 'axios'
import { useI18n } from 'vue-i18n'
import { useToast } from 'vue-toastification'
import { useAdminContext } from '../../context/AdminContext'
import { translateMlArtifactText } from '../../i18n/mlArtifactText'

const { aToken, backendUrl } = useAdminContext()
const { t, te, locale } = useI18n()
const toast = useToast()

const data = ref(null)
const loading = ref(false)
const failed = ref(false)
const selectedSeries = ref('')
const jobs = ref([])
const tasks = ref([])
const startingTask = ref('')
const pollTimer = ref(null)
let disposed = false
let monitoredJobId = null
let jobsSeq = 0

const activeJob = computed(
    () => jobs.value.find((job) => job.status === 'running') ?? null,
)
const latestJob = computed(() => jobs.value[0] ?? null)
const downloadingCsv = ref(false)

const live = computed(() => data.value?.live ?? null)
const benchmark = computed(() => data.value?.benchmark ?? null)
const demand = computed(() => data.value?.demand ?? null)
const demandMetrics = computed(() => demand.value?.report?.metrics ?? [])
const benchmarkVersions = computed(() => benchmark.value?.versions ?? {})

const bestDemandModel = computed(() => {
    const rows = demandMetrics.value.filter((r) => typeof r.mae === 'number')
    if (!rows.length) return null
    return rows.reduce((best, r) => (r.mae < best.mae ? r : best)).model
})

const demandSeries = computed(() => demand.value?.series ?? null)
const demandSpecialities = computed(() => demandSeries.value?.specialities ?? [])
const seriesPoints = computed(() => {
    const slug = selectedSeries.value
    return (demandSeries.value?.points ?? []).map((point) => ({
        weekStart: point.weekStart,
        label: point.weekStart.slice(5),
        value: slug ? (point.bySpeciality?.[slug] ?? 0) : point.total,
    }))
})
const seriesMax = computed(() =>
    Math.max(1, ...seriesPoints.value.map((point) => point.value)),
)

const barHeight = (value, max, px = 96) => {
    if (!value) return '2px'
    return `${Math.max(Math.round(Math.min(value / max, 1) * px), 3)}px`
}

const int = (value) =>
    typeof value === 'number'
        ? new Intl.NumberFormat(locale.value).format(value)
        : '—'

const num = (value, digits = 3) =>
    typeof value === 'number' ? value.toFixed(digits) : '—'

const pct = (value) =>
    typeof value === 'number' ? `${(value * 100).toFixed(1)}%` : '—'

const shortHash = (value) =>
    typeof value === 'string' ? `${value.slice(0, 10)}…` : '—'

const modelLabel = (name) => String(name ?? '').replace(/_/g, ' ')

const aucWidth = (auc) => `${Math.max(0, Math.min(1, auc ?? 0)) * 100}%`

const gateClass = (status) => {
    if (status === 'PASA') return 'text-green-700 bg-green-100'
    if (status === 'NO PASA') return 'text-red-700 bg-red-100'
    return 'text-amber-700 bg-amber-100'
}

const gateCriterion = (gate) => {
    const key = `adminMl.gates.${gate.id}.criterion`
    return gate.params && te(key) ? t(key, gate.params) : gate.criterion
}

const gateEvidence = (gate) => {
    const key = `adminMl.gates.${gate.id}.evidence`
    return gate.params && te(key) ? t(key, gate.params) : gate.evidence
}

const statusLabel = (status) => {
    const key = `adminMl.gates.status.${status}`
    return te(key) ? t(key) : status
}

const artifactText = (text) => translateMlArtifactText(text, locale.value)

const dateLabel = (value) => {
    if (!value) return '—'
    const date = new Date(value)
    return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString(locale.value)
}

const jobClass = (status) => {
    if (status === 'succeeded') return 'text-green-700 bg-green-100'
    if (status === 'failed') return 'text-red-700 bg-red-100'
    if (status === 'blocked') return 'text-amber-700 bg-amber-100'
    if (status === 'cancelled') return 'text-slate-600 bg-slate-200'
    return 'text-indigo-700 bg-indigo-100'
}

const roleClass = (role) => {
    if (role === 'serving') return 'text-indigo-700 bg-indigo-100'
    if (role === 'baseline') return 'text-slate-600 bg-slate-100'
    return 'text-amber-700 bg-amber-50'
}

const roleKey = (role) =>
    ({
        serving: 'roleServing',
        baseline: 'roleBaseline',
        challenger: 'roleChallenger',
    })[role] ?? 'roleChallenger'

const downloadDemandCsv = async () => {
    if (!aToken.value || downloadingCsv.value) return
    downloadingCsv.value = true
    try {
        const { data: csv } = await axios.get(
            `${backendUrl}/api/ml/demand/series.csv`,
            { headers: { atoken: aToken.value }, responseType: 'blob' },
        )
        const url = URL.createObjectURL(
            new Blob([csv], { type: 'text/csv;charset=utf-8' }),
        )
        const link = document.createElement('a')
        link.href = url
        link.download = 'demand-weekly-summary.csv'
        document.body.appendChild(link)
        link.click()
        link.remove()
        URL.revokeObjectURL(url)
    } catch (error) {
        console.error('[ml] demand CSV request failed', {
            status: error?.response?.status,
            message: error?.message,
        })
        toast.error(t('adminMl.downloadError'))
    } finally {
        downloadingCsv.value = false
    }
}

const load = async () => {
    if (!aToken.value || disposed) return
    loading.value = true
    failed.value = false
    try {
        const { data: payload } = await axios.get(
            `${backendUrl}/api/ml/overview`,
            { headers: { atoken: aToken.value } },
        )
        if (disposed) return
        data.value = payload
    } catch (error) {
        if (disposed) return
        console.error('[ml] overview request failed', {
            status: error?.response?.status,
            message: error?.message,
        })
        failed.value = true
        data.value = null
    } finally {
        loading.value = false
    }
}

const stopPolling = () => {
    if (!pollTimer.value) return
    clearInterval(pollTimer.value)
    pollTimer.value = null
}

const finishMonitoring = async (job) => {
    if (disposed || monitoredJobId !== job.id) return
    monitoredJobId = null
    stopPolling()
    if (job.status === 'succeeded') {
        toast.success(t('adminMl.jobs.finished.succeeded'))
    } else if (job.status === 'blocked') {
        toast.warning(t('adminMl.jobs.finished.blocked'))
    } else if (job.status === 'cancelled') {
        toast.info(t('adminMl.jobs.finished.cancelled'))
    } else {
        toast.error(t('adminMl.jobs.finished.failed'))
    }
    if (!disposed) await load()
}

const observeJobs = (list) => {
    if (disposed) return
    if (monitoredJobId) {
        const job = list.find((item) => item.id === monitoredJobId)
        if (!job) {
            monitoredJobId = null
            stopPolling()
            return
        }
        if (job.status !== 'running') void finishMonitoring(job)
        return
    }
    const running = list.find((job) => job.status === 'running')
    if (running) {
        monitoredJobId = running.id
        startPolling()
    }
}

const loadJobs = async () => {
    if (!aToken.value || disposed) return false
    const seq = ++jobsSeq
    try {
        const { data: payload } = await axios.get(
            `${backendUrl}/api/ml/jobs`,
            { headers: { atoken: aToken.value } },
        )
        if (disposed || seq !== jobsSeq) return false
        tasks.value = payload.tasks ?? []
        const nextJobs = payload.jobs ?? []
        jobs.value = nextJobs
        observeJobs(nextJobs)
        return true
    } catch (error) {
        if (disposed) return false
        console.error('[ml] jobs request failed', {
            status: error?.response?.status,
            message: error?.message,
        })
        return false
    }
}

const startPolling = () => {
    if (disposed || pollTimer.value || !monitoredJobId) return
    pollTimer.value = setInterval(async () => {
        if (disposed) return
        await loadJobs()
        if (disposed || !monitoredJobId) return
        const job = jobs.value.find((item) => item.id === monitoredJobId)
        if (!job) {
            monitoredJobId = null
            stopPolling()
            return
        }
        if (job.status !== 'running') await finishMonitoring(job)
    }, 2000)
}

const startJob = async (taskId) => {
    if (!aToken.value || disposed || startingTask.value || activeJob.value) return
    const task = tasks.value.find((t) => t.id === taskId)
    if (taskId === 'seed' || task?.writesArtifacts) {
        const label = t('adminMl.jobs.tasks.' + taskId)
        if (!window.confirm(t('adminMl.jobs.confirm', { task: label }))) return
    }
    startingTask.value = taskId
    try {
        const { data: started } = await axios.post(
            `${backendUrl}/api/ml/jobs`,
            { task: taskId },
            { headers: { atoken: aToken.value } },
        )
        if (disposed) return
        monitoredJobId = started?.id ?? monitoredJobId
        await loadJobs()
        if (disposed) return
        if (monitoredJobId) startPolling()
    } catch (error) {
        if (disposed) return
        console.error('[ml] job start failed', {
            status: error?.response?.status,
            message: error?.message,
        })
        toast.error(error?.response?.data?.message || t('adminMl.jobs.startError'))
    } finally {
        startingTask.value = ''
    }
}

const cancelJob = async (id) => {
    if (!aToken.value || disposed) return
    try {
        await axios.delete(`${backendUrl}/api/ml/jobs/${id}`, {
            headers: { atoken: aToken.value },
        })
        if (disposed) return
        await loadJobs()
        if (disposed) return
        if (monitoredJobId) startPolling()
    } catch (error) {
        if (disposed) return
        console.error('[ml] job cancel failed', {
            status: error?.response?.status,
            message: error?.message,
        })
        toast.error(error?.response?.data?.message || t('adminMl.jobs.cancelError'))
    }
}

onMounted(() => {
    void load()
    void loadJobs()
})
onBeforeUnmount(() => {
    disposed = true
    monitoredJobId = null
    stopPolling()
})
</script>

<template>
    <div class="m-5 w-full max-w-6xl">
        <div class="flex items-start justify-between gap-3 mb-6">
            <div>
                <p class="text-lg font-medium text-gray-700">{{ t('adminMl.title') }}</p>
                <p class="text-xs text-slate-400">{{ t('adminMl.subtitle') }}</p>
            </div>
            <button @click="load" :disabled="loading"
                class="text-xs text-indigo-500 hover:underline disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer">
                {{ t('adminMl.refresh') }}
            </button>
        </div>

        <div class="bg-white rounded-lg border p-4 mb-6">
            <div class="flex items-start justify-between gap-3 mb-1">
                <div>
                    <p class="text-sm font-medium text-slate-600">{{ t('adminMl.jobs.title') }}</p>
                    <p class="text-xs text-slate-400">{{ t('adminMl.jobs.hint') }}</p>
                </div>
                <button @click="loadJobs"
                    class="text-xs text-indigo-500 hover:underline cursor-pointer">
                    {{ t('adminMl.jobs.refresh') }}
                </button>
            </div>

            <div class="flex flex-wrap gap-2 my-3">
                <button v-for="task in tasks" :key="task.id" @click="startJob(task.id)"
                    :disabled="!task.enabled || !!activeJob || startingTask === task.id"
                    :title="task.enabled
                        ? t('adminMl.jobs.tasks.' + task.id + 'Hint')
                        : t('adminMl.jobs.requires', { flag: task.reason })"
                    class="px-3 py-1.5 rounded border text-xs font-medium transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
                    :class="task.writesArtifacts
                        ? 'border-amber-200 text-amber-700 bg-amber-50 hover:bg-amber-100'
                        : 'border-indigo-200 text-indigo-600 bg-white hover:bg-indigo-50'">
                    {{ startingTask === task.id
                        ? t('adminMl.jobs.starting')
                        : t('adminMl.jobs.tasks.' + task.id) }}
                </button>
            </div>

            <p v-if="activeJob" class="text-xs text-slate-500 mb-2">
                {{ t('adminMl.jobs.running') }}:
                <span class="font-medium">{{ t('adminMl.jobs.tasks.' + activeJob.task) }}</span>
                <button @click="cancelJob(activeJob.id)"
                    class="ml-2 text-red-500 underline cursor-pointer">
                    {{ t('adminMl.jobs.cancel') }}
                </button>
            </p>
            <p v-else-if="!latestJob" class="text-xs text-slate-400">{{ t('adminMl.jobs.empty') }}</p>

            <div v-if="latestJob" class="rounded border bg-slate-50 p-3 mb-2">
                <div class="flex flex-wrap items-center gap-2 text-xs text-slate-500 mb-2">
                    <span class="font-medium text-slate-700">{{ t('adminMl.jobs.tasks.' + latestJob.task) }}</span>
                    <span class="px-2 py-0.5 rounded font-medium" :class="jobClass(latestJob.status)">
                        {{ t('adminMl.jobs.status.' + latestJob.status) }}
                    </span>
                    <span>{{ t('adminMl.jobs.exitCode') }}: {{ latestJob.exitCode ?? '—' }}</span>
                    <span>{{ t('adminMl.jobs.startedAt') }}: {{ dateLabel(latestJob.startedAt) }}</span>
                </div>
                <pre class="bg-slate-900 text-slate-100 rounded p-3 text-[11px] leading-4 max-h-64 overflow-auto whitespace-pre-wrap">{{ latestJob.lines.join('\n') || '—' }}</pre>
            </div>

            <table v-if="jobs.length > 1" class="w-full text-xs text-gray-600">
                <thead>
                    <tr class="border-b text-[10px] uppercase bg-slate-100">
                        <th class="py-1.5 px-2 text-left">{{ t('adminMl.jobs.task') }}</th>
                        <th class="py-1.5 px-2 text-left">{{ t('adminMl.jobs.statusLabel') }}</th>
                        <th class="py-1.5 px-2 text-left">{{ t('adminMl.jobs.startedAt') }}</th>
                        <th class="py-1.5 px-2 text-right">{{ t('adminMl.jobs.exitCode') }}</th>
                    </tr>
                </thead>
                <tbody>
                    <tr v-for="job in jobs.slice(1, 6)" :key="job.id" class="border-b">
                        <td class="py-1.5 px-2">{{ t('adminMl.jobs.tasks.' + job.task) }}</td>
                        <td class="py-1.5 px-2">{{ t('adminMl.jobs.status.' + job.status) }}</td>
                        <td class="py-1.5 px-2">{{ dateLabel(job.startedAt) }}</td>
                        <td class="py-1.5 px-2 text-right">{{ job.exitCode ?? '—' }}</td>
                    </tr>
                </tbody>
            </table>
        </div>

        <div v-if="loading && !data" class="py-10 text-center text-sm text-slate-400 animate-pulse">
            {{ t('adminMl.loading') }}
        </div>
        <div v-else-if="failed" class="bg-red-50 border border-red-200 text-red-600 rounded-lg px-4 py-3 mb-6 text-sm">
            {{ t('adminMl.loadError') }}
            <button @click="load" class="ml-2 underline cursor-pointer">{{ t('adminMl.refresh') }}</button>
        </div>

        <template v-else-if="data">
            <div class="bg-white rounded-lg border p-4 mb-6">
                <p class="text-sm font-medium text-slate-600">{{ t('adminMl.liveTitle') }}</p>
                <p class="text-xs text-slate-400 mb-4">
                    {{ t('adminMl.liveHint') }}
                    <span v-if="live" class="block mt-1">
                        {{ t('adminMl.database') }}:
                        <span class="font-medium text-slate-500">{{ live.database ?? '—' }}</span>
                    </span>
                </p>

                <template v-if="live">
                    <div class="grid grid-cols-2 sm:grid-cols-4 gap-3 mb-4">
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.totalAppointments') }}</p>
                            <p class="text-xl font-semibold text-slate-700 mt-1">{{ int(live.appointments.total) }}</p>
                        </div>
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.real') }}</p>
                            <p class="text-xl font-semibold text-indigo-600 mt-1">{{ int(live.appointments.real) }}</p>
                        </div>
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.synthetic') }}</p>
                            <p class="text-xl font-semibold text-slate-500 mt-1">{{ int(live.appointments.synthetic) }}</p>
                        </div>
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.cancelled') }}</p>
                            <p class="text-xl font-semibold text-red-500 mt-1">{{ int(live.appointments.cancelled) }}</p>
                        </div>
                    </div>

                    <p class="text-xs text-slate-500 mb-4">
                        {{ t('adminMl.decidable') }}:
                        <span class="font-medium">{{ int(live.labels.decidable) }}</span>
                        · {{ t('adminMl.positiveRate') }}:
                        <span class="font-medium">{{ pct(live.labels.labelRate) }}</span>
                        · {{ t('adminMl.realConsent') }}:
                        <span class="font-medium">{{ pct(live.consent.coverage) }}</span>
                        ({{ int(live.consent.consented) }}/{{ int(live.consent.realPatients) }} {{ t('adminMl.patients') }})
                        · {{ t('adminMl.syntheticConsent') }}:
                        <span class="font-medium">{{ pct(live.consent.syntheticCoverage) }}</span>
                        ({{ int(live.consent.syntheticConsented) }}/{{ int(live.consent.syntheticPatients) }} {{ t('adminMl.patients') }})
                    </p>

                    <div class="border rounded-lg px-4 py-2 mb-3 text-sm"
                        :class="live.blocked
                            ? 'bg-amber-50 border-amber-200 text-amber-700'
                            : 'bg-emerald-50 border-emerald-200 text-emerald-700'">
                        {{ live.blocked ? t('adminMl.verdictBlocked') : t('adminMl.verdictPassed') }}
                    </div>

                    <div class="rounded-lg border overflow-hidden">
                        <table class="w-full text-sm text-gray-600">
                            <thead>
                                <tr class="border-b text-xs uppercase bg-slate-200">
                                    <th class="py-2 px-3 text-left">{{ t('adminMl.gate') }}</th>
                                    <th class="py-2 px-3 text-left">{{ t('adminMl.criterion') }}</th>
                                    <th class="py-2 px-3 text-left">{{ t('adminMl.status') }}</th>
                                    <th class="py-2 px-3 text-left">{{ t('adminMl.evidence') }}</th>
                                </tr>
                            </thead>
                            <tbody>
                                <tr v-for="gate in live.gates" :key="gate.id"
                                    class="border-b hover:bg-indigo-50 transition-colors">
                                    <td class="py-2 px-3 font-medium text-slate-700">{{ gate.id }}</td>
                                    <td class="py-2 px-3">
                                        {{ gateCriterion(gate) }}
                                        <span v-if="gate.required === false"
                                            class="ml-1 text-[10px] text-slate-400 uppercase">
                                            {{ t('adminMl.informative') }}
                                        </span>
                                    </td>
                                    <td class="py-2 px-3">
                                        <span class="px-2 py-0.5 rounded text-xs font-medium"
                                            :class="gateClass(gate.status)">
                                            {{ statusLabel(gate.status) }}
                                        </span>
                                    </td>
                                    <td class="py-2 px-3 text-xs text-slate-500">{{ gateEvidence(gate) }}</td>
                                </tr>
                            </tbody>
                        </table>
                    </div>
                </template>
                <p v-else class="text-sm text-slate-400">{{ t('adminMl.notAvailable') }}</p>
            </div>

            <div class="bg-white rounded-lg border p-4 mb-6">
                <p class="text-sm font-medium text-slate-600">{{ t('adminMl.benchmarkTitle') }}</p>
                <p class="text-xs text-slate-400 mb-4">{{ t('adminMl.benchmarkHint') }}</p>

                <template v-if="benchmark">
                    <div class="grid grid-cols-2 sm:grid-cols-4 gap-3 mb-4">
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.datasetLabel') }}</p>
                            <p class="text-sm font-semibold text-slate-700 mt-1">
                                {{ benchmark.dataset.version ?? '—' }}
                            </p>
                            <p class="text-[10px] text-slate-400" :title="benchmark.dataset.sha256 ?? ''">
                                {{ shortHash(benchmark.dataset.sha256) }}
                            </p>
                        </div>
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.rows') }}</p>
                            <p class="text-xl font-semibold text-slate-700 mt-1">{{ int(benchmark.dataset.nRows) }}</p>
                        </div>
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.labelRate') }}</p>
                            <p class="text-xl font-semibold text-indigo-600 mt-1">{{ pct(benchmark.dataset.labelRate) }}</p>
                        </div>
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.consentCoverage') }}</p>
                            <p class="text-xl font-semibold text-emerald-600 mt-1">{{ pct(benchmark.dataset.consentCoverage) }}</p>
                        </div>
                    </div>

                    <p class="text-xs text-slate-500 mb-4">
                        {{ t('adminMl.source') }}:
                        <span class="font-medium">{{ benchmark.dataset.source ?? '—' }}</span>
                        · {{ t('adminMl.split') }}:
                        {{ int(benchmark.split.train) }} / {{ int(benchmark.split.validation) }} / {{ int(benchmark.split.holdout) }}
                        · {{ t('adminMl.cvLabel') }}: {{ benchmark.cvFolds ?? '—' }}
                        · {{ t('adminMl.conclusive') }}:
                        <span class="font-medium"
                            :class="benchmark.conclusive ? 'text-emerald-600' : 'text-amber-600'">
                            {{ benchmark.conclusive ? t('adminMl.yes') : t('adminMl.no') }}
                        </span>
                    </p>

                    <div class="rounded-lg border overflow-hidden mb-4">
                        <table class="w-full text-sm text-gray-600">
                            <thead>
                                <tr class="border-b text-xs uppercase bg-slate-200">
                                    <th class="py-2 px-3 text-left">{{ t('adminMl.model') }}</th>
                                    <th class="py-2 px-3 text-left">{{ t('adminMl.role') }}</th>
                                    <th class="py-2 px-3 text-left w-40">{{ t('adminMl.auc') }}</th>
                                    <th class="py-2 px-3 text-right">{{ t('adminMl.precision') }}</th>
                                    <th class="py-2 px-3 text-right">{{ t('adminMl.recall') }}</th>
                                    <th class="py-2 px-3 text-right">{{ t('adminMl.f1') }}</th>
                                    <th class="py-2 px-3 text-right">{{ t('adminMl.brier') }}</th>
                                    <th class="py-2 px-3 text-right">{{ t('adminMl.cvAuc') }}</th>
                                </tr>
                            </thead>
                            <tbody>
                                <tr v-for="model in benchmark.models" :key="model.name"
                                    class="border-b hover:bg-indigo-50 transition-colors"
                                    :class="{ 'bg-indigo-50/40': model.role === 'serving' }">
                                    <td class="py-2 px-3 font-medium text-slate-700">
                                        {{ modelLabel(model.name) }}
                                    </td>
                                    <td class="py-2 px-3">
                                        <span class="px-2 py-0.5 rounded text-[10px] uppercase font-medium"
                                            :class="roleClass(model.role)">
                                            {{ t('adminMl.' + roleKey(model.role)) }}
                                        </span>
                                    </td>
                                    <td class="py-2 px-3">
                                        <div class="flex items-center gap-2">
                                            <span class="w-10 text-right tabular-nums">{{ num(model.auc) }}</span>
                                            <div class="flex-1 h-1.5 bg-slate-200 rounded overflow-hidden">
                                                <div class="h-1.5 rounded"
                                                    :class="model.role === 'serving' ? 'bg-indigo-500' : 'bg-indigo-300'"
                                                    :style="{ width: aucWidth(model.auc) }" />
                                            </div>
                                        </div>
                                    </td>
                                    <td class="py-2 px-3 text-right tabular-nums">{{ pct(model.precision) }}</td>
                                    <td class="py-2 px-3 text-right tabular-nums">{{ pct(model.recall) }}</td>
                                    <td class="py-2 px-3 text-right tabular-nums">{{ pct(model.f1) }}</td>
                                    <td class="py-2 px-3 text-right tabular-nums">{{ num(model.brier) }}</td>
                                    <td class="py-2 px-3 text-right tabular-nums">
                                        {{ num(model.cvAucMean) }} ± {{ num(model.cvAucStd) }}
                                    </td>
                                </tr>
                            </tbody>
                        </table>
                    </div>

                    <div class="rounded border bg-slate-50 p-3 text-xs text-slate-600 mb-4">
                        <span class="font-medium">{{ t('adminMl.decision') }}:</span>
                        <span class="font-medium"
                            :class="benchmark.decision.keepLogistic ? 'text-emerald-600' : 'text-amber-600'">
                            {{ benchmark.decision.keepLogistic
                                ? t('adminMl.keepLogistic')
                                : (benchmark.decision.challenger ?? '—') }}
                        </span>
                        <span class="block text-slate-400 mt-1">
                            {{ t('adminMl.rule') }}: {{ artifactText(benchmark.decision.rule ?? '-') }}
                        </span>
                    </div>

                    <div v-if="benchmark.limitations.length" class="mb-2">
                        <p class="text-xs font-medium text-slate-500 mb-1">{{ t('adminMl.limitations') }}</p>
                        <ul class="list-disc pl-5 text-xs text-slate-500 space-y-1">
                            <li v-for="(item, i) in benchmark.limitations" :key="i">{{ artifactText(item) }}</li>
                        </ul>
                    </div>

                    <p class="text-[10px] text-slate-400">
                        {{ t('adminMl.versions') }}: Python {{ benchmarkVersions.python ?? '—' }}
                        · scikit-learn {{ benchmarkVersions['scikit-learn'] ?? '—' }}
                        · numpy {{ benchmarkVersions.numpy ?? '—' }}
                        · pandas {{ benchmarkVersions.pandas ?? '—' }}
                    </p>
                </template>
                <p v-else class="text-sm text-slate-400">{{ t('adminMl.notAvailable') }}</p>
            </div>

            <div class="bg-white rounded-lg border p-4 mb-6">
                <p class="text-sm font-medium text-slate-600">{{ t('adminMl.demandTitle') }}</p>
                <p class="text-xs text-slate-400 mb-4">{{ t('adminMl.demandHint') }}</p>

                <template v-if="demand">
                    <div class="grid grid-cols-2 sm:grid-cols-4 gap-3 mb-4">
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.evaluatedRows') }}</p>
                            <p class="text-xl font-semibold text-slate-700 mt-1">
                                {{ int(demand.report?.rows ?? demand.manifest?.nRows) }}
                            </p>
                        </div>
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.weeks') }}</p>
                            <p class="text-xl font-semibold text-slate-700 mt-1">
                                {{ int(demand.report?.weeks ?? demand.manifest?.nWeeks) }}
                            </p>
                        </div>
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.specialities') }}</p>
                            <p class="text-xl font-semibold text-slate-700 mt-1">
                                {{ int(demand.report?.specialities ?? demand.manifest?.nSpecialities) }}
                            </p>
                        </div>
                        <div class="rounded border bg-slate-50 p-3">
                            <p class="text-xs text-slate-400 uppercase">{{ t('adminMl.source') }}</p>
                            <p class="text-sm font-semibold text-slate-700 mt-1">
                                {{ demand.manifest?.source ?? '—' }}
                            </p>
                            <p class="text-[10px] text-slate-400" :title="demand.manifest?.sha256 ?? ''">
                                {{ shortHash(demand.manifest?.sha256) }}
                            </p>
                        </div>
                    </div>

                    <p class="text-xs text-slate-500 mb-4">
                        {{ t('adminMl.train') }}: {{ int(demand.report?.trainRows) }}
                        · {{ t('adminMl.test') }}: {{ int(demand.report?.testRows) }}
                    </p>
                    <p v-if="demand.report?.stale"
                        class="rounded border border-amber-200 bg-amber-50 text-amber-700 text-xs px-3 py-2 mb-4">
                        {{ t('adminMl.staleReport') }}
                    </p>

                    <div v-if="seriesPoints.length" class="rounded-lg border bg-slate-50 p-4 mb-4">
                        <div class="flex flex-wrap items-start justify-between gap-3 mb-3">
                            <div>
                                <p class="text-xs font-medium text-slate-600">{{ t('adminMl.seriesTitle') }}</p>
                                <p class="text-[10px] text-slate-400">{{ t('adminMl.seriesHint') }}</p>
                            </div>
                            <div class="flex items-center gap-2">
                                <select v-model="selectedSeries"
                                    class="border rounded px-2 py-1 text-xs text-slate-600 bg-white focus:outline-indigo-400">
                                    <option value="">{{ t('adminMl.allSpecialities') }}</option>
                                    <option v-for="slug in demandSpecialities" :key="slug" :value="slug">
                                        {{ modelLabel(slug) }}
                                    </option>
                                </select>
                                <button @click="downloadDemandCsv" :disabled="downloadingCsv"
                                    :title="t('adminMl.downloadCsvHint')"
                                    class="text-xs font-medium text-indigo-600 border border-indigo-200 bg-white hover:bg-indigo-50 rounded px-3 py-1.5 disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer transition-colors">
                                    {{ downloadingCsv ? t('adminMl.downloading') : t('adminMl.downloadCsv') }}
                                </button>
                            </div>
                        </div>
                        <div class="flex items-end h-32" :class="seriesPoints.length > 12 ? 'gap-px' : 'gap-1'">
                            <div v-for="(point, i) in seriesPoints" :key="point.weekStart"
                                class="flex-1 min-w-0 flex flex-col items-center gap-1">
                                <div class="w-full rounded-t-sm bg-indigo-400 hover:bg-indigo-500 transition-all duration-500"
                                    :style="{ height: barHeight(point.value, seriesMax) }"
                                    :title="`${point.weekStart}: ${point.value}`" />
                                <p class="text-[9px] text-slate-400 rotate-45 origin-left whitespace-nowrap"
                                    :class="{ invisible: i % 3 }">
                                    {{ point.label }}
                                </p>
                            </div>
                        </div>
                    </div>

                    <div v-if="demandMetrics.length" class="rounded-lg border overflow-hidden mb-4">
                        <table class="w-full text-sm text-gray-600">
                            <thead>
                                <tr class="border-b text-xs uppercase bg-slate-200">
                                    <th class="py-2 px-3 text-left">{{ t('adminMl.model') }}</th>
                                    <th class="py-2 px-3 text-right">{{ t('adminMl.mae') }}</th>
                                    <th class="py-2 px-3 text-right">{{ t('adminMl.rmse') }}</th>
                                    <th class="py-2 px-3 text-right">{{ t('adminMl.r2') }}</th>
                                </tr>
                            </thead>
                            <tbody>
                                <tr v-for="row in demandMetrics" :key="row.model"
                                    class="border-b hover:bg-indigo-50 transition-colors"
                                    :class="{ 'bg-indigo-50/40': row.model === bestDemandModel }">
                                    <td class="py-2 px-3 font-medium text-slate-700">
                                        {{ modelLabel(row.model) }}
                                        <span v-if="row.model === bestDemandModel"
                                            class="ml-1 px-1.5 py-0.5 rounded bg-emerald-100 text-emerald-700 text-[10px] uppercase">
                                            {{ t('adminMl.best') }}
                                        </span>
                                    </td>
                                    <td class="py-2 px-3 text-right tabular-nums">{{ num(row.mae, 4) }}</td>
                                    <td class="py-2 px-3 text-right tabular-nums">{{ num(row.rmse, 4) }}</td>
                                    <td class="py-2 px-3 text-right tabular-nums">{{ num(row.r2, 4) }}</td>
                                </tr>
                            </tbody>
                        </table>
                    </div>
                    <p v-else class="text-sm text-slate-400 mb-4">{{ t('adminMl.notAvailable') }}</p>

                    <div v-if="demand.report?.limitations?.length">
                        <p class="text-xs font-medium text-slate-500 mb-1">{{ t('adminMl.limitations') }}</p>
                        <ul class="list-disc pl-5 text-xs text-slate-500 space-y-1">
                            <li v-for="(item, i) in demand.report.limitations" :key="i">{{ artifactText(item) }}</li>
                        </ul>
                    </div>
                </template>
                <p v-else class="text-sm text-slate-400">{{ t('adminMl.notAvailable') }}</p>
            </div>
        </template>
    </div>
</template>