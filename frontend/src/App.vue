<script lang="ts" setup>
import { ConfigProvider, theme } from 'ant-design-vue'
import enUS from 'ant-design-vue/es/locale/en_US'
import zhCN from 'ant-design-vue/es/locale/zh_CN'
import { Cpu, MessageSquare, Settings } from 'lucide-vue-next'
import { computed, getCurrentInstance, onMounted, onUnmounted, ref } from 'vue'
import AppLogo from './components/AppLogo.vue'
import AppQuitBlockedModal from './components/AppQuitBlockedModal.vue'
import FeedbackTicketModal from './components/FeedbackTicketModal.vue'
import UpdateDownloadModal from './components/UpdateDownloadModal.vue'
import ProcessList from './views/Process.vue'
import SettingsPage from './views/Setting.vue'
import { trackVisit } from './services/analytics'
import { autoCheckVersion, isAppStoreBuild } from './services/version'
import { useAppStore } from './stores/app'
import { initTestRegistry, registerNavigate, reportTestError, reportTestWarn, testActionSet, testActionUnset } from './utils/test'
import * as AppAPI from '../wailsjs/go/main/App'
import { EventsEmit, EventsOff, EventsOn } from '../wailsjs/runtime/runtime'

const appStore = useAppStore()

// Active tab state
const activeTab = ref('processes')

// Quit-blocked warning (shown when the tray quit is blocked by running processes)
const quitBlockedVisible = ref(false)
const quitBlockedMessage = ref('')

// onQuitBlocked shows the warning that prevents quitting while processes run
const onQuitBlocked = (data: { count: number; names: string[] }) => {
  quitBlockedVisible.value = true
  quitBlockedMessage.value = appStore.t('messages.quitBlocked', {
    count: data.count,
    names: (data.names || []).join('、'),
  })
}

// Track main page visit on mount
onMounted(async () => {
  // Initialize settings and app config (feedback URL) from backend
  await Promise.all([appStore.initSettings(), appStore.loadAppConfig()])

  trackVisit('Main')

  // Auto check version after 5 seconds (disabled in App Store builds)
  if (!isAppStoreBuild) {
    autoCheckVersion(5000)
  }

  // ── 自动化测试：初始化 window.__test，注册 App 级 action ─────────────────
  const _vueApp = getCurrentInstance()?.appContext.app
  initTestRegistry({
    onStartTestMode: async () => {
      // 接入 Vue 全局错误处理
      if (_vueApp) {
        const _origErrorHandler = _vueApp.config.errorHandler
        _vueApp.config.errorHandler = (err, _instance, info) => {
          const msg = err instanceof Error ? err.message : String(err)
          reportTestError(`[vue:${info}] ${msg}`)
          if (_origErrorHandler) _origErrorHandler(err, _instance, info)
          else console.error(`[vue:${info}]`, err)
        }
        _vueApp.config.warnHandler = (msg, _instance, trace) => {
          reportTestWarn(`[vue:warn] ${msg}${trace ? '\n' + trace : ''}`)
        }
      }
      // 拦截 ant-design-vue message.error / message.warning
      const { message: antMessage } = await import('ant-design-vue')
      const _origMsgError = antMessage.error.bind(antMessage)
      const _origMsgWarning = antMessage.warning.bind(antMessage)
      ;(antMessage as unknown as Record<string, unknown>).error = (...args: unknown[]) => {
        reportTestError(`[message.error] ${String(args[0])}`)
        return (_origMsgError as (...a: unknown[]) => unknown)(...args)
      }
      ;(antMessage as unknown as Record<string, unknown>).warning = (...args: unknown[]) => {
        reportTestWarn(`[message.warning] ${String(args[0])}`)
        return (_origMsgWarning as (...a: unknown[]) => unknown)(...args)
      }
    },
  })

  registerNavigate(async (path: string) => {
    if (path === 'processes' || path === 'settings') {
      activeTab.value = path
    }
  })

  // App 级 action
  testActionSet('App.getTitle', () => document.title)
  testActionSet('App.getActiveTab', () => activeTab.value)
  testActionSet('App.navigate', async (params: unknown) => {
    const { tab } = params as { tab: string }
    if (tab === 'processes' || tab === 'settings') {
      activeTab.value = tab
    }
    return activeTab.value
  })
  testActionSet('App.exists', (params: unknown) => {
    const { selector } = params as { selector: string }
    return !!document.querySelector(selector)
  })
  testActionSet('App.count', (params: unknown) => {
    const { selector } = params as { selector: string }
    return document.querySelectorAll(selector).length
  })
  testActionSet('App.getText', (params: unknown) => {
    const { selector } = params as { selector: string }
    return document.querySelector(selector)?.textContent?.trim() ?? null
  })
  testActionSet('App.click', (params: unknown) => {
    const { selector } = params as { selector: string }
    const el = document.querySelector(selector) as HTMLElement | null
    if (!el) throw new Error(`元素不存在: "${selector}"`)
    el.click()
    return true
  })
  testActionSet('App.quitBlocked.isVisible', () => quitBlockedVisible.value)
  testActionSet('App.quitBlocked.getMessage', () => quitBlockedMessage.value)
  testActionSet('App.quitBlocked.simulate', (params: unknown) => {
    onQuitBlocked(params as { count: number; names: string[] })
    return true
  })
  testActionSet('App.quitBlocked.hide', () => {
    quitBlockedVisible.value = false
    return true
  })
  testActionSet('App.getConfig', () => AppAPI.GetConfig())
  testActionSet('App.feedbackModal.isVisible', () => appStore.feedbackModalOpen)

  // ── 截图专用 action（prepare / cleanup）───────────────────────────────────
  

  // 监听来自 Go 后端的调用请求（由 HTTP /auto ui-call 转发过来）
  EventsOn('autotest:call', async (data: { id: string; name: string; params: unknown }) => {
    try {
      const result = await (window as unknown as Record<string, { callAction: (n: string, a?: unknown) => Promise<unknown> }>).__test?.callAction(data.name, data.params)
      EventsEmit('autotest:result:' + data.id, { result })
    } catch (e: unknown) {
      EventsEmit('autotest:result:' + data.id, { error: (e as Error)?.message || String(e) })
    }
  })

  // 托盘退出被阻止时（仍有进程在运行）弹出提示，且不退出应用
  EventsOn('app:quitBlocked', onQuitBlocked)

  // 配置由 CLI 或托盘等外部来源改变时，整份配置回填 Store，界面各处自动同步
  EventsOn('config:changed', (data: { config: Record<string, unknown>; origin: string }) => {
    appStore.applyConfig(data.config)
  })
  // 进程列表或状态变化（含 CLI 启停、自动重启）时刷新列表
  EventsOn('processes:changed', () => {
    appStore.loadProcesses()
  })
})

onUnmounted(() => {
  EventsOff('autotest:call')
  EventsOff('app:quitBlocked')
  EventsOff('config:changed')
  EventsOff('processes:changed')
  testActionUnset([
    'App.quitBlocked.isVisible',
    'App.quitBlocked.getMessage',
    'App.quitBlocked.simulate',
    'App.quitBlocked.hide',
    'App.getConfig',
    'App.feedbackModal.isVisible',
  ])
})

const antLocale = computed(() => {
  return appStore.locale === 'zh' ? zhCN : enUS
})

const themeConfig = computed(() => ({
  algorithm: appStore.isDark ? theme.darkAlgorithm : theme.defaultAlgorithm,
  token: {
    colorPrimary: appStore.isDark ? '#34d399' : '#10b981',
    borderRadius: 8,
    fontFamily:
      'system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif',
  },
}))
</script>

<template>
  <ConfigProvider :locale="antLocale" :theme="themeConfig">
    <div class="app-shell">
      <div class="app-layout">
        <!-- Left Sidebar with Vertical Tabs -->
        <div class="sidebar">
          <div class="logo-area">
            <AppLogo class="logo-image" />
            <span class="logo-text">ProcHub</span>
          </div>
          <div class="sidebar-tabs">
            <a-button
              class="tab-button"
              :class="{ active: activeTab === 'processes' }"
              type="text"
              block
              @click="activeTab = 'processes'"
            >
              <Cpu class="w-5 h-5" aria-hidden="true" />
              <span class="tab-label">{{ appStore.t('processes.title') }}</span>
            </a-button>
            <a-button
              class="tab-button"
              :class="{ active: activeTab === 'settings' }"
              type="text"
              block
              @click="activeTab = 'settings'"
            >
              <Settings class="w-5 h-5" aria-hidden="true" />
              <span class="tab-label">{{ appStore.t('settings.title') }}</span>
            </a-button>
          </div>
          <div v-if="appStore.feedbackUrl" class="sidebar-footer">
            <a-button
              class="tab-button sidebar-feedback-button"
              type="text"
              block
              @click="appStore.feedbackModalOpen = true"
            >
              <MessageSquare class="w-5 h-5" aria-hidden="true" />
              <span class="tab-label">{{ appStore.t('actions.feedback') }}</span>
            </a-button>
          </div>
        </div>

        <!-- Main Content Area -->
        <div class="main-content">
          <!-- Processes View -->
          <div v-show="activeTab === 'processes'" class="content-view">
            <ProcessList />
          </div>

          <!-- Settings View -->
          <div v-show="activeTab === 'settings'" class="content-view">
            <SettingsPage />
          </div>
        </div>
      </div>
    </div>

    <!-- 托盘退出被阻止：仍有进程在运行 -->
    <AppQuitBlockedModal v-model:open="quitBlockedVisible" :message="quitBlockedMessage" />

    <!-- 工单反馈弹窗（侧边栏底部与设置页共用） -->
    <FeedbackTicketModal v-model:open="appStore.feedbackModalOpen" :url="appStore.feedbackUrl" />

    <!-- 下载进度弹窗 / 后台下载指示 -->
    <UpdateDownloadModal />
  </ConfigProvider>
</template>
