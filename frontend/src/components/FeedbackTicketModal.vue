<script lang="ts" setup>
import { Checkbox, Modal } from 'ant-design-vue'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { GetAppName, GetPlatform, GetProcessLogs, GetSystemLogs, GetSystemVersion, ListProcesses } from '../../wailsjs/go/main/App'
import { getAppVersion } from '../services/version'
import { useAppStore } from '../stores/app'
import { isLogTimeInRange, resolveLogTimeRange } from '../utils/logTimeRange'

const props = defineProps<{ open: boolean; url: string }>()
const emit = defineEmits<{ 'update:open': [boolean] }>()

const appStore = useAppStore()
const feedbackFrame = ref<HTMLIFrameElement | null>(null)
// Attach process logs to a feedback ticket. System logs are always attached;
// the switch only decides whether process output is included. It resets every
// time the modal is opened.
const attachLogs = ref(true)

// Feedback attachment cap: a ticket must stay small enough to submit.
const FEEDBACK_LOGS_MAX_BYTES = 2 * 1024 * 1024

const visible = computed({
  get: () => props.open,
  set: (value: boolean) => emit('update:open', value),
})

watch(
  () => props.open,
  (open) => {
    if (open) attachLogs.value = true
  }
)

const feedbackOrigin = () => {
  try {
    return new URL(props.url).origin
  } catch {
    return ''
  }
}

// Only accept control messages from this modal's iframe while it is open.
// Checked strictly (open + frame + source + origin) so a closed modal, a
// second mounted instance or another window can never pull logs out.
const isTrustedFeedbackSource = (event: MessageEvent) => {
  if (!props.open) return false
  const frame = feedbackFrame.value?.contentWindow
  if (!frame || event.source !== frame) return false
  return !!feedbackOrigin() && event.origin === feedbackOrigin()
}

onMounted(() => {
  window.addEventListener('message', handleFeedbackMessage)
})

onUnmounted(() => {
  window.removeEventListener('message', handleFeedbackMessage)
})

const handleFeedbackMessage = async (event: MessageEvent) => {
  if (!event.data || !event.data.type) return
  if (!isTrustedFeedbackSource(event)) return

  const type = event.data.type

  if (type === 'FeedbackTicket:env') {
    try {
      const name = await GetAppName()
      const version = await getAppVersion()
      const processes = await ListProcesses()
      const platform = await GetPlatform()
      const systemVersion = await GetSystemVersion()

      const envData = {
        name,
        version,
        platform,
        systemVersion,
        processes: processes.map((p: any) => ({
          name: p.definition.name,
          status: p.status,
          restarts: p.restarts
        }))
      }

      if (event.source) {
        (event.source as Window).postMessage({
          type: 'FeedbackTicket:env',
          data: envData
        }, feedbackOrigin())
      }
    } catch (e) {
      console.error('Failed to collect env:', e)
    }
  } else if (type === 'FeedbackTicket:log') {
    try {
      const range = resolveLogTimeRange(event.data.option)
      let allLogs = ''

      // Process output is opt-in per ticket; system logs stay attached so an
      // application bug can still be diagnosed when the switch is off.
      if (attachLogs.value) {
        const processes = await ListProcesses()
        for (const p of processes) {
          const page = await GetProcessLogs(p.definition.id, 200)
          const lines = (page?.entries ?? []).filter(
            (l: any) => l.raw || isLogTimeInRange(l.timestamp, range.start, range.end)
          )
          if (lines.length === 0) continue
          allLogs += `\n=== Process: ${p.definition.name} ===\n`
          allLogs += lines
            .map((l: any) => (l.raw ? l.line : `[${l.timestamp}] ${l.stream}: ${l.line}`))
            .join('\n')
          allLogs += '\n'
          if (allLogs.length > FEEDBACK_LOGS_MAX_BYTES) {
            allLogs += '\n（日志过大，已截断）\n'
            break
          }
        }
      }

      const systemLogs = await GetSystemLogs(range.startTime, range.endTime)
      if (systemLogs) {
        allLogs += '\n' + systemLogs
      }

      if (event.source) {
        (event.source as Window).postMessage({
          type: 'FeedbackTicket:log',
          data: { logs: allLogs, startTime: range.startTime, endTime: range.endTime }
        }, feedbackOrigin())
      }
    } catch (e) {
      console.error('Failed to collect logs:', e)
    }
  }
}
</script>

<template>
  <Modal
    v-model:open="visible"
    :title="appStore.t('settings.feedback')"
    :footer="null"
    width="95vw"
    :body-style="{ padding: 0 }"
    wrap-class-name="feedback-ticket-modal"
  >
    <div class="feedback-bar">
      <Checkbox v-model:checked="attachLogs">
        {{ appStore.t('settings.feedbackAttachLogs') }}
      </Checkbox>
      <span class="feedback-hint">{{ appStore.t('settings.feedbackAttachLogsDesc') }}</span>
    </div>
    <div class="feedback-frame">
      <iframe v-if="url" ref="feedbackFrame" :src="url" class="feedback-iframe"></iframe>
    </div>
  </Modal>
</template>

<style scoped>
.feedback-bar {
  @apply flex min-h-[2.5rem] items-center gap-3 border-b border-slate-100 px-4 py-2 dark:border-slate-800;
}

.feedback-hint {
  @apply text-xs text-slate-500 dark:text-slate-400;
}

.feedback-frame {
  @apply h-[70vh] overflow-hidden;
}

.feedback-iframe {
  @apply h-full w-full border-0;
}
</style>
