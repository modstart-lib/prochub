<script lang="ts" setup>
import { Button, InputSearch, Modal, Switch, Tooltip } from 'ant-design-vue';
import { ArrowDown, Download, Filter, History, RefreshCw, Terminal } from 'lucide-vue-next';
import { computed, nextTick, onUnmounted, ref, watch } from 'vue';
import { trackVisit } from '../../services/analytics';
import { useAppStore, type ProcessLogCursor, type ProcessLogEntry } from '../../stores/app';
import { testActionSet } from '../../utils/test';
import AppEmptyState from '@/components/AppEmptyState.vue';

const props = defineProps<{ 
  visible: boolean
  processId: string
  processName: string
}>()

const emit = defineEmits<{ 'update:visible': [boolean] }>()
const appStore = useAppStore()

const entries = ref<ProcessLogEntry[]>([])
const historyStart = ref<ProcessLogCursor>({ file: '', offset: 0 })
const historyEnd = ref<ProcessLogCursor>({ file: '', offset: 0 })
const hasMore = ref(false)
const loadingEarlier = ref(false)
const saving = ref(false)
const rotated = ref(false)
const autoScroll = ref(true)
const logContainer = ref<HTMLElement | null>(null)
const searchQuery = ref('')
const showOnlyErrors = ref(false)

// ── 展示与过滤 ───────────────────────────────────────────────────────────
const formatEntry = (entry: ProcessLogEntry) => {
  // Raw lines (an old or hand-edited file) are shown as-is; inventing a date
  // for them would be misleading.
  if (entry.raw || !entry.timestamp) return entry.line
  const date = new Date(entry.timestamp)
  const timestamp = date.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false
  })
  return `[${timestamp}] ${entry.stream}: ${entry.line}`
}

const rows = computed(() =>
  entries.value.map((entry) => ({
    key: `${entry.file}:${entry.offset}`,
    text: formatEntry(entry),
  }))
)

const filteredLogs = computed(() => {
  let result = rows.value

  if (showOnlyErrors.value) {
    result = result.filter((row) =>
      row.text.toLowerCase().includes('error') ||
      row.text.toLowerCase().includes('stderr') ||
      row.text.toLowerCase().includes('failed')
    )
  }

  if (searchQuery.value.trim()) {
    const query = searchQuery.value.toLowerCase()
    result = result.filter((row) => row.text.toLowerCase().includes(query))
  }

  return result
})

// ── 加载与轮询 ───────────────────────────────────────────────────────────
// generation invalidates responses that belong to a previous open, reload or
// history page, so a slow poll can never append lines twice.
let generation = 0
let pollTimer: ReturnType<typeof setTimeout> | null = null
let pollInFlight = false

const clearPollTimer = () => {
  if (pollTimer !== null) {
    clearTimeout(pollTimer)
    pollTimer = null
  }
}

const schedulePoll = () => {
  clearPollTimer()
  if (!props.visible) return
  pollTimer = setTimeout(poll, 2000)
}

const scrollToBottomIfEnabled = async () => {
  if (!autoScroll.value || !logContainer.value) return
  await nextTick()
  logContainer.value.scrollTop = logContainer.value.scrollHeight
}

const loadInitial = async () => {
  const gen = ++generation
  try {
    const page = await appStore.loadProcessLogs(props.processId, 1000)
    if (gen !== generation || !props.visible) return
    entries.value = page.entries ?? []
    historyStart.value = page.start
    historyEnd.value = page.end
    hasMore.value = page.hasMore
    await scrollToBottomIfEnabled()
  } catch (error) {
    console.error('Failed to load logs:', error)
  }
}

const loadEarlier = async () => {
  if (!hasMore.value || loadingEarlier.value || !historyStart.value.file) return
  const gen = ++generation
  loadingEarlier.value = true
  const container = logContainer.value
  // Older lines are prepended, which would jump the reader to the top. Keep
  // the line the user was looking at in place.
  const previousHeight = container ? container.scrollHeight : 0
  try {
    const page = await appStore.loadEarlierProcessLogs(
      props.processId,
      historyStart.value.file,
      historyStart.value.offset,
      1000
    )
    if (gen !== generation) return
    entries.value = [...(page.entries ?? []), ...entries.value]
    historyStart.value = page.start
    hasMore.value = page.hasMore
    await nextTick()
    if (container) {
      container.scrollTop += container.scrollHeight - previousHeight
    }
  } catch (error) {
    console.error('Failed to load earlier logs:', error)
  } finally {
    loadingEarlier.value = false
    if (props.visible) schedulePoll()
  }
}

const poll = async () => {
  if (!props.visible) return
  if (pollInFlight) {
    schedulePoll()
    return
  }
  const gen = generation
  pollInFlight = true
  try {
    const delta = await appStore.pollProcessLogs(
      props.processId,
      historyEnd.value.file,
      historyEnd.value.offset
    )
    if (gen !== generation || !props.visible) return
    if (delta.stale) {
      rotated.value = true
      await loadInitial()
      return
    }
    if ((delta.entries ?? []).length > 0) {
      entries.value = [...entries.value, ...delta.entries]
      historyEnd.value = delta.end
      await scrollToBottomIfEnabled()
    }
  } catch (error) {
    console.error('Failed to poll logs:', error)
  } finally {
    pollInFlight = false
    schedulePoll()
  }
}

const scrollToBottom = () => {
  if (logContainer.value) {
    logContainer.value.scrollTop = logContainer.value.scrollHeight
  }
}

const downloadLogs = async () => {
  if (saving.value) return
  saving.value = true
  try {
    // The backend reads every retained line and opens the save dialog itself,
    // so the file is not limited to what is currently on screen.
    await appStore.saveProcessLogs(props.processId, props.processName)
  } catch (error) {
    console.error('Failed to save logs:', error)
  } finally {
    saving.value = false
  }
}

const getLogClass = (log: string) => {
  const lower = log.toLowerCase()
  if (lower.includes('error') || lower.includes('stderr') || lower.includes('failed')) {
    return 'log-error'
  }
  if (lower.includes('warn')) {
    return 'log-warning'
  }
  if (lower.includes('success') || lower.includes('started')) {
    return 'log-success'
  }
  return 'log-default'
}

watch(
  () => props.visible,
  async (visible) => {
    if (visible) {
      trackVisit('Logs')
      generation++
      rotated.value = false
      entries.value = []
      hasMore.value = false
      historyStart.value = { file: '', offset: 0 }
      historyEnd.value = { file: '', offset: 0 }
      await loadInitial()
      schedulePoll()
    } else {
      generation++
      clearPollTimer()
      entries.value = []
      searchQuery.value = ''
      showOnlyErrors.value = false
      rotated.value = false
    }
  },
)

onUnmounted(() => {
  generation++
  clearPollTimer()
})

// ── 自动化测试 action ───────────────────────────────────────────────────
testActionSet('ProcessLogs.getLogs', () => rows.value.map((row) => row.text))
testActionSet('ProcessLogs.getFilteredCount', () => filteredLogs.value.length)
testActionSet('ProcessLogs.getLoadedCount', () => entries.value.length)
testActionSet('ProcessLogs.getHasMore', () => hasMore.value)
testActionSet('ProcessLogs.setSearch', (params: unknown) => {
  searchQuery.value = (params as { query: string }).query
})
testActionSet('ProcessLogs.getSearch', () => searchQuery.value)
testActionSet('ProcessLogs.setErrorOnly', (params: unknown) => {
  showOnlyErrors.value = (params as { enabled: boolean }).enabled
})
testActionSet('ProcessLogs.getErrorOnly', () => showOnlyErrors.value)
testActionSet('ProcessLogs.setAutoScroll', (params: unknown) => {
  autoScroll.value = (params as { enabled: boolean }).enabled
})
testActionSet('ProcessLogs.loadEarlier', async () => {
  await loadEarlier()
})
testActionSet('ProcessLogs.refresh', async () => {
  await loadInitial()
})
testActionSet('ProcessLogs.close', () => {
  emit('update:visible', false)
})

</script>

<template>
  <Modal
    :open="props.visible"
    :title="null"
    width="95vw"
    :footer="null"
    class="logs-modal"
    @cancel="emit('update:visible', false)"
  >
    <!-- 自定义头部 -->
    <div class="logs-header">
      <div class="header-title">
        <Terminal class="w-5 h-5 title-icon" aria-hidden="true" />
        <span class="title-text">{{ appStore.t('logs.title') }}</span>
        <span class="process-badge">{{ processName }}</span>
      </div>
      <div class="header-stats">
        <span class="log-count">{{ appStore.t('logs.lineCount', { count: filteredLogs.length }) }}</span>
      </div>
    </div>

    <!-- 工具栏 -->
    <div class="logs-toolbar">
      <div class="toolbar-left">
        <InputSearch
          v-model:value="searchQuery"
          :placeholder="appStore.t('logs.search')"
          class="search-input"
          allow-clear
        />
        <Tooltip :title="appStore.t('logs.filterErrors')">
          <Button
            :type="showOnlyErrors ? 'primary' : 'default'"
            :aria-label="appStore.t('logs.filterErrors')"
            @click="showOnlyErrors = !showOnlyErrors"
          >
            <Filter class="w-4 h-4" aria-hidden="true" />
          </Button>
        </Tooltip>
      </div>
      <div class="toolbar-right">
        <div class="auto-scroll-toggle">
          <Switch v-model:checked="autoScroll" size="small" />
          <span class="toggle-label">{{ appStore.t('logs.autoScroll') }}</span>
        </div>
        <Tooltip :title="appStore.t('logs.scrollToBottom')">
          <Button :aria-label="appStore.t('logs.scrollToBottom')" @click="scrollToBottom">
            <ArrowDown class="w-4 h-4" aria-hidden="true" />
          </Button>
        </Tooltip>
        <Tooltip :title="appStore.t('actions.refresh')">
          <Button :aria-label="appStore.t('actions.refresh')" @click="loadInitial">
            <RefreshCw class="w-4 h-4" aria-hidden="true" />
          </Button>
        </Tooltip>
        <Tooltip :title="appStore.t('logs.download')">
          <Button
            :disabled="entries.length === 0"
            :loading="saving"
            :aria-label="appStore.t('logs.download')"
            @click="downloadLogs"
          >
            <Download class="w-4 h-4" aria-hidden="true" />
          </Button>
        </Tooltip>
      </div>
    </div>

    <!-- 历史提示条 -->
    <div v-if="entries.length > 0" class="history-bar">
      <span class="history-info">
        <History class="w-3.5 h-3.5" aria-hidden="true" />
        {{ appStore.t('logs.loadedCount', { count: entries.length }) }}
      </span>
      <Button
        size="small"
        :loading="loadingEarlier"
        :disabled="!hasMore || loadingEarlier"
        @click="loadEarlier"
      >
        {{ loadingEarlier ? appStore.t('logs.loadingEarlier') : appStore.t('logs.loadEarlier') }}
      </Button>
      <span v-if="!hasMore" class="history-hint">{{ appStore.t('logs.reachedStart') }}</span>
      <span v-if="rotated" class="history-hint">{{ appStore.t('logs.rotatedReloaded') }}</span>
    </div>

    <!-- 日志内容 -->
    <div ref="logContainer" class="logs-container">
      <AppEmptyState v-if="filteredLogs.length === 0" :description="appStore.t('logs.empty')" />
      <div v-else class="logs-content">
        <div
          v-for="(row, index) in filteredLogs"
          :key="row.key"
          class="log-line"
          :class="getLogClass(row.text)"
        >
          <span class="line-number">{{ index + 1 }}</span>
          <span class="line-content">{{ row.text }}</span>
        </div>
      </div>
    </div>
  </Modal>
</template>

<style scoped>
.logs-modal :deep(.ant-modal-content) {
  @apply overflow-hidden rounded-xl;
}

.logs-modal :deep(.ant-modal-body) {
  @apply p-0;
}

.logs-header {
  @apply flex items-center justify-between gap-2 border-b border-slate-200 px-4 py-2.5 sm:px-6 sm:py-3 dark:border-slate-700;
}

.header-title {
  @apply flex items-center gap-2;
}

.title-icon {
  @apply text-emerald-600 dark:text-emerald-400;
}

.title-text {
  @apply text-lg font-semibold text-slate-800 dark:text-slate-200;
}

.process-badge {
  @apply ml-2 rounded-full bg-emerald-100 px-3 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/50 dark:text-emerald-400;
}

.header-stats {
  @apply flex items-center gap-4;
}

.log-count {
  @apply text-sm text-slate-500 dark:text-slate-400;
}

.logs-toolbar {
  @apply flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 bg-slate-50/50 px-4 py-2 sm:px-6 sm:py-3 dark:border-slate-800 dark:bg-slate-900/50;
}

.toolbar-left {
  @apply flex w-full min-w-0 items-center gap-2 sm:w-auto sm:flex-1;
}

.search-input {
  @apply min-w-0 flex-1 sm:w-64 sm:flex-none;
}

.toolbar-right {
  @apply flex items-center gap-2;
}

.auto-scroll-toggle {
  @apply mr-2 flex items-center gap-2;
}

.toggle-label {
  @apply text-xs text-slate-600 dark:text-slate-400;
}

.history-bar {
  @apply flex flex-wrap items-center gap-2 border-b border-slate-100 bg-slate-50/50 px-4 py-2 sm:gap-3 sm:px-6 text-xs text-slate-500 dark:border-slate-800 dark:bg-slate-900/50 dark:text-slate-400;
}

.history-info {
  @apply flex items-center gap-1.5 font-medium;
}

.history-hint {
  @apply text-slate-400 dark:text-slate-500;
}

.logs-container {
  @apply h-96 overflow-y-auto bg-slate-900 py-4;
}

.logs-content {
  @apply font-mono text-xs;
}

.log-line {
  @apply flex px-3 py-0.5 transition-colors hover:bg-slate-800/50;
}

.line-number {
  @apply w-12 flex-shrink-0 select-none border-r border-slate-700/50 pr-4 text-right text-slate-600;
}

.line-content {
  @apply break-all pl-4 text-slate-300;
}

.log-error .line-content {
  @apply text-red-400;
}

.log-warning .line-content {
  @apply text-yellow-400;
}

.log-success .line-content {
  @apply text-emerald-400;
}

.log-default .line-content {
  @apply text-slate-300;
}
</style>
