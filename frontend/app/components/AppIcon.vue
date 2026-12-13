<script setup lang="ts">
import {
  IconAdjustments,
  IconAlertTriangle,
  IconArrowRight,
  IconBox,
  IconCheck,
  IconChevronRight,
  IconCloudDownload,
  IconDatabase,
  IconDots,
  IconFileText,
  IconFolder,
  IconEye,
  IconActivity,
  IconListDetails,
  IconTerminal2,
  IconInfoCircle,
  IconKey,
  IconLayoutDashboard,
  IconPhoto,
  IconPlayerPlay,
  IconPlayerStop,
  IconPlus,
  IconRefresh,
  IconSearch,
  IconServer,
  IconSettings,
  IconTopologyStar3,
  IconTrash,
  IconX,
} from '@tabler/icons-vue'
import { computed } from 'vue'

const icons = {
  adjustments: IconAdjustments,
  alert: IconAlertTriangle,
  arrow: IconArrowRight,
  box: IconBox,
  check: IconCheck,
  chevron: IconChevronRight,
  download: IconCloudDownload,
  database: IconDatabase,
  dots: IconDots,
  file: IconFileText,
  folder: IconFolder,
  eye: IconEye,
  activity: IconActivity,
  logs: IconListDetails,
  terminal: IconTerminal2,
  info: IconInfoCircle,
  key: IconKey,
  dashboard: IconLayoutDashboard,
  network: IconTopologyStar3,
  photo: IconPhoto,
  play: IconPlayerPlay,
  stop: IconPlayerStop,
  plus: IconPlus,
  refresh: IconRefresh,
  search: IconSearch,
  server: IconServer,
  settings: IconSettings,
  trash: IconTrash,
  close: IconX,
} as const

type IconName = keyof typeof icons
const props = withDefaults(defineProps<{
  name: IconName
  size?: number
  strokeWidth?: number
}>(), {
  size: 18,
  strokeWidth: 1.7,
})
const iconComponent = computed(() => icons[props.name])
</script>

<template>
  <component :is="iconComponent" :size="size" :stroke-width="strokeWidth" aria-hidden="true" focusable="false" />
</template>
