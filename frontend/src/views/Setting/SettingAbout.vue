<script lang="ts" setup>
import { Button, Checkbox, Modal } from 'ant-design-vue';
import { Github, Info, MessageSquare } from 'lucide-vue-next';
import { onMounted, onUnmounted, ref } from 'vue';
import { GetAppConfig, GetAppName, GetPlatform, GetProcessLogs, GetSystemLogs, GetSystemVersion, ListProcesses } from '../../../wailsjs/go/main/App';
import { BrowserOpenURL } from '../../../wailsjs/runtime/runtime';
import { getAppVersion } from '../../services/version';
import { useAppStore } from '../../stores/app';
import SettingSection from './SettingSection.vue';

const appStore = useAppStore()
const feedbackUrl = ref('')
const showFeedbackModal = ref(false)
const feedbackFrame = ref<HTMLIFrameElement | null>(null)
// Attach process logs to a feedback ticket. System logs are always attached;
// the switch only decides whether process output is included. It resets every
// time the modal is opened.
const attachLogs = ref(true)

// Feedback attachment cap: a ticket must stay small enough to submit.
const FEEDBACK_LOGS_MAX_BYTES = 2 * 1024 * 1024

const openFeedback = () => {
  attachLogs.value = true
  showFeedbackModal.value = true
}

const feedbackOrigin = () => {
  try {
    return new URL(feedbackUrl.value).origin
  } catch {
    return ''
  }
}

// Only accept control messages from the embedded feedback page while the modal
// is open. Without this, a stale page or another window could pull logs out of
// the app.
const isTrustedFeedbackSource = (event: MessageEvent) => {
  if (!showFeedbackModal.value) return false
  const frame = feedbackFrame.value?.contentWindow
  if (frame && event.source !== frame) return false
  return !!feedbackOrigin() && event.origin === feedbackOrigin()
}

onMounted(async () => {
  try {
    const config = await GetAppConfig()
    if (config && config.feedbackUrl) {
      feedbackUrl.value = config.feedbackUrl
    }
  } catch (e) {
    console.error('Failed to load app config:', e)
  }
  window.addEventListener('message', handleFeedbackMessage)
})

onUnmounted(() => {
  window.removeEventListener('message', handleFeedbackMessage)
})

const openGithub = () => {
  BrowserOpenURL('https://github.com/modstart-lib/prochub')
}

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
        }, '*')
      }
    } catch (e) {
      console.error('Failed to collect env:', e)
    }
  } else if (type === 'FeedbackTicket:log') {
    try {
      let allLogs = ''

      // Process output is opt-in per ticket; system logs stay attached so an
      // application bug can still be diagnosed when the switch is off.
      if (attachLogs.value) {
        const processes = await ListProcesses()
        for (const p of processes) {
          const page = await GetProcessLogs(p.definition.id, 200)
          const lines = page?.entries ?? []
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

      const systemLogs = await GetSystemLogs()
      if (systemLogs) {
        allLogs += '\n' + systemLogs
      }

      const now = new Date()
      const startTime = new Date(now.getTime() - 24 * 60 * 60 * 1000).toISOString()
      const endTime = now.toISOString()

      if (event.source) {
        (event.source as Window).postMessage({
          type: 'FeedbackTicket:log',
          data: { logs: allLogs, startTime, endTime }
        }, feedbackOrigin() || '*')
      }
    } catch (e) {
      console.error('Failed to collect logs:', e)
    }
  }
}
</script>

<template>
  <SettingSection :title="appStore.t('settings.about')" :desc="appStore.t('settings.aboutDesc')">
    <template #icon>
      <Info class="w-5 h-5" aria-hidden="true" />
    </template>
    <template #control>
      <Button aria-label="GitHub" @click="openGithub">
        <template #icon><Github class="w-4 h-4" aria-hidden="true" /></template>
        GitHub
      </Button>
      <Button v-if="feedbackUrl" type="primary" @click="openFeedback">
        <template #icon><MessageSquare class="w-4 h-4" aria-hidden="true" /></template>
        {{ appStore.t('settings.feedback') }}
      </Button>
    </template>
  </SettingSection>

  <Modal
    v-model:open="showFeedbackModal"
    :title="appStore.t('settings.feedback')"
    :footer="null"
    width="95vw"
    :body-style="{ padding: 0 }"
  >
    <div class="feedback-bar">
      <Checkbox v-model:checked="attachLogs">
        {{ appStore.t('settings.feedbackAttachLogs') }}
      </Checkbox>
      <span class="feedback-hint">{{ appStore.t('settings.feedbackAttachLogsDesc') }}</span>
    </div>
    <div class="feedback-frame">
      <iframe v-if="feedbackUrl" ref="feedbackFrame" :src="feedbackUrl" class="feedback-iframe"></iframe>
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
