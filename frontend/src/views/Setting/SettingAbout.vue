<script lang="ts" setup>
import { Button } from 'ant-design-vue';
import { Github, Info, MessageSquare } from 'lucide-vue-next';
import { BrowserOpenURL } from '../../../wailsjs/runtime/runtime';
import { useAppStore } from '../../stores/app';
import SettingSection from './SettingSection.vue';

const appStore = useAppStore()

const openGithub = () => {
  BrowserOpenURL('https://github.com/modstart-lib/prochub')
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
      <Button v-if="appStore.feedbackUrl" type="primary" @click="appStore.feedbackModalOpen = true">
        <template #icon><MessageSquare class="w-4 h-4" aria-hidden="true" /></template>
        {{ appStore.t('settings.feedback') }}
      </Button>
    </template>
  </SettingSection>
</template>
