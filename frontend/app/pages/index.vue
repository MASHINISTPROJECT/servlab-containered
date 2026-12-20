<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch, watchEffect } from 'vue'
import AppIcon from '../components/AppIcon.vue'
import SkeletonRows from '../components/SkeletonRows.vue'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { localize, type AppLocale } from '../utils/i18n'

type ContainerRecord = Record<string, any>
type ConnectionState = 'loading' | 'online' | 'offline'
type TabKey = 'overview' | 'containers' | 'images' | 'registry' | 'volumes' | 'networks' | 'settings' | 'container'
type ContainerPageKey = 'overview' | 'console' | 'files' | 'network' | 'logs' | 'inspect'
type ContainerSortKey = 'name' | 'image' | 'state' | 'created'
type LiveMetricsStatus = 'connecting' | 'live' | 'reconnecting' | 'stopped' | 'error' | 'closed'
type ContainerMetrics = { containerId: string; name: string; cpuPercent: number; memoryUsage: number; memoryLimit: number; memoryPercent: number; networkRxBytes: number; networkTxBytes: number; pids: number; updatedAt: string }
type ResourceModalKind = 'image' | 'volume' | 'network'

const apiBase = String(import.meta.env.VITE_API_BASE || '').replace(/\/$/, '')
const frontendVersion = String(import.meta.env.VITE_SERVLAB_VERSION || 'dev')
const backendVersion = ref(frontendVersion)
const displayVersion = computed(() => backendVersion.value || frontendVersion)
const token = ref('')
const locale = ref<AppLocale>('ru')
const t = (text: string) => localize(text, locale.value)
const projectName = ref('servlab')
watchEffect(() => {
  document.title = `${projectName.value} Containered`
  document.documentElement.lang = locale.value
})
const setupLoading = ref(true)
const setupRequired = ref(false)
const setupError = ref('')
const setupCheckFailed = ref(false)
const setupForm = reactive({ token: '', projectName: '' })
const setupTokenVisible = ref(false)
const activeTab = ref<TabKey>('overview')
const activeContainerPage = ref<ContainerPageKey>('overview')
const selectedContainerId = ref('')
const containerMetrics = ref<ContainerMetrics | null>(null)
const metricsStatus = ref<LiveMetricsStatus>('closed')
const metricsError = ref('')
const cpuHistory = ref<number[]>([])
const memoryHistory = ref<number[]>([])
let statsSocket: WebSocket | null = null
let statsContainerId = ''
let statsReconnectTimer: number | undefined
const containers = ref<ContainerRecord[]>([])
const containersLoaded = ref(false)
const containerLoadError = ref('')
const resourceLoadErrors = reactive<Record<'images' | 'volumes' | 'networks', string>>({ images: '', volumes: '', networks: '' })
const loadedResources = reactive({ images: false, volumes: false, networks: false })
const images = ref<ContainerRecord[]>([])
const volumes = ref<ContainerRecord[]>([])
const networks = ref<ContainerRecord[]>([])
const resourceLoadingByKind = reactive({ images: false, volumes: false, networks: false })
const resourceLoading = computed(() => Object.values(resourceLoadingByKind).some(Boolean))
const resourceModal = ref<ResourceModalKind | null>(null)
const pendingRemoval = ref<{ kind: 'containers' | 'images' | 'volumes' | 'networks'; id: string; display: string } | null>(null)
const resourceName = ref('')
const hubQuery = ref('')
const hubResults = ref<ContainerRecord[]>([])
const hubSearchLoading = ref(false)
const hubSearchError = ref('')
const hubPage = ref(1)
const hubCount = ref(0)
const hubHasNext = ref(false)
const registryProvider = ref<'dockerhub' | 'ghcr'>('dockerhub')
const registryHubQuery = ref('')
const registryHubResults = ref<ContainerRecord[]>([])
const registryHubLoading = ref(false)
const registryHubError = ref('')
const registryHubPage = ref(1)
const registryHubHasNext = ref(false)
const registryHubCount = ref(0)
const ghcrOwner = ref('')
const ghcrScope = ref<'user' | 'org'>('user')
const ghcrPackages = ref<ContainerRecord[]>([])
const ghcrPackagesLoading = ref(false)
const ghcrPackagesError = ref('')
const ghcrPage = ref(1)
const ghcrHasNext = ref(false)
const ghcrTagsFor = ref('')
const ghcrTags = ref<ContainerRecord[]>([])
const ghcrTagsLoading = ref(false)
const ghcrTagsError = ref('')
const ghcrTagsPage = ref(1)
const ghcrTagsHasNext = ref(false)
const networkForm = reactive({ driver: 'bridge', subnet: '', gateway: '', internal: false, ipv6Enabled: false, dnsEnabled: true })
const terminalTarget = ref<ContainerRecord | null>(null)
const terminalState = ref<'connecting' | 'connected' | 'closed'>('closed')
const terminalShell = ref('/bin/sh')
const terminalMode = ref<'shell' | 'command'>('shell')
const terminalCommand = ref('')
const terminalRunAsRoot = ref(false)
const commandResult = ref<ContainerRecord | null>(null)
const commandBusy = ref(false)
const terminalElement = ref<HTMLDivElement | null>(null)
const terminalMounted = ref(false)
const terminalEncoder = new TextEncoder()
let terminalInstance: Terminal | null = null
let terminalFitAddon: FitAddon | null = null
let terminalResizeObserver: ResizeObserver | null = null
const filesOpen = ref(false)
const filesTarget = ref<ContainerRecord | null>(null)
const filePath = ref('/')
const fileEntries = ref<ContainerRecord[]>([])
const fileMounts = ref<ContainerRecord[]>([])
const fileLoading = ref(false)
const fileBusy = ref(false)
const createFileName = ref('')
const newFolderName = ref('')
const renameTarget = ref('')
const renameValue = ref('')
const fileDeleteTarget = ref('')
const networkOpen = ref(false)
const networkTarget = ref<ContainerRecord | null>(null)
const networkDetails = ref<ContainerRecord | null>(null)
const networkContainerId = ref('')
const networkBusy = ref(false)
const inspectOpen = ref(false)
const inspectTarget = ref<ContainerRecord | null>(null)
const inspectData = ref<ContainerRecord | null>(null)
const inspectLoading = ref(false)
const envSnapshot = ref<Record<string, string>>({})
const envDraft = ref<Record<string, string>>({})
const envBackup = ref<{ backupImage: string; createdAt: string; available?: boolean } | null>(null)
const envNewKey = ref('')
const envNewValue = ref('')
const envRevealValues = ref(false)
const envReviewOpen = ref(false)
const envBusy = ref(false)
const envRollbackBusy = ref(false)
const renameContainerName = ref('')
const renameContainerBusy = ref(false)
const resourceBusy = ref('')
const connection = ref<ConnectionState>('loading')
const loading = ref(false)
const busyId = ref('')
const query = ref('')
const statusFilter = ref('all')
const containerSortKey = ref<ContainerSortKey>('name')
const containerSortDescending = ref(false)
const createOpen = ref(false)
const tokenOpen = ref(false)
const logsOpen = ref(false)
const logTarget = ref<ContainerRecord | null>(null)
const logs = ref<string[]>([])
const logState = ref<'connecting' | 'connected' | 'closed'>('closed')
const toast = ref('')
let socket: WebSocket | null = null
let toastTimer: ReturnType<typeof setTimeout> | undefined
let refreshTimer: number | undefined

const createForm = reactive({
  image: '',
  name: '',
  ports: '',
  memoryMb: '',
  cpuCores: '',
})

function readField(item: ContainerRecord, ...keys: string[]): any {
  for (const key of keys) {
    if (item?.[key] !== undefined && item?.[key] !== null) return item[key]
  }
  return undefined
}
function containerId(item: ContainerRecord) {
  return String(readField(item, 'Id', 'ID', 'id') || '')
}
function containerName(item: ContainerRecord) {
  const names = readField(item, 'Names', 'names')
  const name = Array.isArray(names) ? names[0] : readField(item, 'Name', 'name')
  return String(name || containerId(item).slice(0, 12) || 'container')
}
function containerState(item: ContainerRecord) {
  return String(readField(item, 'State', 'state') || 'unknown').toLowerCase()
}
function containerImage(item: ContainerRecord) {
  return String(readField(item, 'Image', 'image') || '-')
}
function containerStatus(item: ContainerRecord) {
  const raw = String(readField(item, 'Status', 'status') || containerState(item))
  const states: Record<string, string> = { running: 'Running', paused: 'Paused', exited: 'Stopped', stopped: 'Stopped', created: 'Created', restarting: 'Restarting' }
  return t(states[raw.toLowerCase()] || raw)
}
function portList(item: ContainerRecord) {
  const ports = readField(item, 'Ports', 'ports')
  if (!Array.isArray(ports) || !ports.length) return '-'
  return ports.map((p: any) => {
    const host = p.HostPort ?? p.host_port
    const target = p.ContainerPort ?? p.container_port
    const protocol = p.Protocol ?? p.protocol ?? 'tcp'
    return host ? `${host}:${target}/${protocol}` : `${target}/${protocol}`
  }).join(', ')
}
function createdAt(item: ContainerRecord) {
  return String(readField(item, 'CreatedAt', 'createdAt', 'Created', 'created') || '-')
}

const runningCount = computed(() => containers.value.filter(c => ['running', 'paused'].includes(containerState(c))).length)
const stoppedCount = computed(() => containers.value.filter(c => !['running', 'paused'].includes(containerState(c))).length)
const selectedContainer = computed(() => containers.value.find(item => containerId(item) === selectedContainerId.value) || null)
const containerPages: Array<{ key: ContainerPageKey; label: string; icon: 'dashboard' | 'terminal' | 'folder' | 'network' | 'logs' | 'eye' }> = [
  { key: 'overview', label: 'Обзор', icon: 'dashboard' },
  { key: 'console', label: 'Консоль', icon: 'terminal' },
  { key: 'files', label: 'Файлы', icon: 'folder' },
  { key: 'network', label: 'Сеть', icon: 'network' },
  { key: 'logs', label: 'Логи', icon: 'logs' },
  { key: 'inspect', label: 'Инспект', icon: 'eye' },
]
const containerPageTitles: Record<ContainerPageKey, string> = { overview: 'Overview', console: 'Console', files: 'Files', network: 'Network', logs: 'Logs', inspect: 'Inspect' }
const pageTitle = computed(() => t(activeTab.value === 'container' ? containerPageTitles[activeContainerPage.value] : ({ overview: 'Overview', containers: 'Containers', images: 'Images', registry: 'Registry', volumes: 'Volumes', networks: 'Networks', settings: 'Settings', container: 'Container' })[activeTab.value]))
const pageDescription = computed(() => {
  if (activeTab.value === 'container') return `${selectedContainer.value ? containerName(selectedContainer.value) : t('Container')} · ${containerId(selectedContainer.value || {}).slice(0, 12)}`
  return t(({
    overview: 'A clear view of your local container environment.',
    containers: 'Monitor and manage your container workloads.',
    images: 'Manage images currently stored in Podman.',
    registry: 'Browse public images on Docker Hub and GitHub Container Registry.',
    volumes: 'Manage persistent storage for your workloads.',
    networks: 'Inspect and configure container networks.',
    settings: 'Configure the connection to your Podman engine.',
    container: 'Manage a container.',
  })[activeTab.value])
})
const resourceCount = computed(() => ({ images: images.value.length, volumes: volumes.value.length, networks: networks.value.length }))
const filteredContainers = computed(() => {
  const needle = query.value.trim().toLowerCase()
  const items = containers.value.filter((item) => {
    const matchesQuery = !needle || [containerName(item), containerId(item), containerImage(item)].some(v => v.toLowerCase().includes(needle))
    const state = containerState(item)
    const matchesStatus = statusFilter.value === 'all' || (statusFilter.value === 'running' ? ['running', 'paused'].includes(state) : !['running', 'paused'].includes(state))
    return matchesQuery && matchesStatus
  })
  const sortValue = (item: ContainerRecord) => ({
    name: containerName(item), image: containerImage(item), state: containerState(item), created: createdAt(item),
  })[containerSortKey.value]
  const direction = containerSortDescending.value ? -1 : 1
  return items.sort((a, b) => String(sortValue(a)).localeCompare(String(sortValue(b)), undefined, { numeric: true, sensitivity: 'base' }) * direction)
})

function toggleContainerSort(key: ContainerSortKey) {
  if (containerSortKey.value === key) containerSortDescending.value = !containerSortDescending.value
  else {
    containerSortKey.value = key
    containerSortDescending.value = false
  }
}

function setLocale(next: AppLocale, persist = true) {
  locale.value = next
  if (import.meta.client) {
    document.documentElement.lang = next
    if (persist) {
      try { localStorage.setItem('servlab-language', next) } catch { /* storage may be disabled */ }
    }
  }
}

function initializeLocale() {
  if (!import.meta.client) return
  let saved = ''
  try { saved = localStorage.getItem('servlab-language') || '' } catch { /* storage may be disabled */ }
  if (saved === 'ru' || saved === 'en') setLocale(saved, false)
  else setLocale(navigator.language.toLowerCase().startsWith('ru') ? 'ru' : 'en', false)
}

function pluralLabel(count: number, enOne: string, enMany: string, ruOne: string, ruFew: string, ruMany: string) {
  if (locale.value === 'en') return `${count} ${count === 1 ? enOne : enMany}`
  const lastTwo = count % 100
  const last = count % 10
  const word = lastTwo >= 11 && lastTwo <= 14 ? ruMany : last === 1 ? ruOne : last >= 2 && last <= 4 ? ruFew : ruMany
  return `${count} ${word}`
}

function formatDate(value: string | number | Date) {
  return new Date(value).toLocaleDateString(locale.value === 'ru' ? 'ru-RU' : 'en-US')
}

function formatTime(value: string | number | Date) {
  return new Date(value).toLocaleTimeString(locale.value === 'ru' ? 'ru-RU' : 'en-US')
}

function toggleLocale() {
  setLocale(locale.value === 'ru' ? 'en' : 'ru')
}

function notify(message: string) {
  toast.value = t(message)
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = setTimeout(() => { toast.value = '' }, 3500)
}

async function apiRequest(path: string, init: RequestInit = {}) {
  const headers = new Headers(init.headers)
  if (token.value) headers.set('Authorization', `Bearer ${token.value}`)
  if (init.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
  const response = await fetch(`${apiBase}${path}`, { ...init, headers })
  if (!response.ok) {
    const body = await response.json().catch(() => ({}))
    const message = body.error || `${response.status} ${response.statusText}`
    throw new Error(message)
  }
  if (response.status === 204) return null
  return response.json()
}

async function loadSetupStatus() {
  setupLoading.value = true
  setupCheckFailed.value = false
  try {
    const response = await fetch(`${apiBase}/api/setup-status`)
    if (!response.ok) throw new Error(`Could not check initial setup (${response.status})`)
    const result = await response.json()
    projectName.value = String(result.projectName || 'servlab')
    backendVersion.value = String(result.version || frontendVersion)
    setupRequired.value = !result.configured
    if (result.configured) {
      token.value = localStorage.getItem('servlab-token') || ''
      refreshActive()
      refreshTimer = window.setInterval(() => refreshActive(), 15000)
    }
  } catch (error: any) {
    setupCheckFailed.value = true
    setupError.value = error?.message || 'Could not connect to ServLab'
  } finally {
    setupLoading.value = false
  }
}

function generateSetupToken() {
  const bytes = crypto.getRandomValues(new Uint8Array(32))
  setupForm.token = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
  setupTokenVisible.value = true
}

async function completeSetup() {
  setupError.value = ''
  const chosenToken = setupForm.token.trim()
  if (chosenToken.length < 24) {
    setupError.value = 'Токен должен содержать не менее 24 символов.'
    return
  }
  try {
    const response = await fetch(`${apiBase}/api/setup`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ token: chosenToken, projectName: setupForm.projectName.trim() }),
    })
    const result = await response.json().catch(() => ({}))
    if (!response.ok) throw new Error(result.error || `Setup failed (${response.status})`)
    token.value = chosenToken
    projectName.value = String(result.projectName || 'servlab')
    localStorage.setItem('servlab-token', chosenToken)
    setupRequired.value = false
    connection.value = 'loading'
    refreshActive()
    refreshTimer = window.setInterval(() => refreshActive(), 15000)
  } catch (error: any) {
    setupError.value = error?.message || 'Не удалось сохранить настройки.'
  }
}

async function refreshContainers(silent = false) {
  loading.value = true
  containerLoadError.value = ''
  try {
    const health = await apiRequest('/api/health')
    if (health.status !== 'ok') throw new Error('Podman is not responding')
    const result = await apiRequest('/api/containers')
    containers.value = Array.isArray(result.containers) ? result.containers : []
    connection.value = 'online'
  } catch (error: any) {
    connection.value = 'offline'
    containerLoadError.value = error?.message || 'Не удалось загрузить контейнеры'
    if (!silent) notify(containerLoadError.value)
  } finally {
    loading.value = false
    containersLoaded.value = true
  }
}

async function refreshResources(kind: 'images' | 'volumes' | 'networks', silent = false) {
  resourceLoadingByKind[kind] = true
  resourceLoadErrors[kind] = ''
  try {
    const result = await apiRequest(`/api/${kind}`)
    if (kind === 'images') images.value = result.images || []
    if (kind === 'volumes') volumes.value = result.volumes || []
    if (kind === 'networks') networks.value = result.networks || []
    connection.value = 'online'
  } catch (error: any) {
    connection.value = 'offline'
    resourceLoadErrors[kind] = error?.message || `Не удалось загрузить ${kind}`
    if (!silent) notify(resourceLoadErrors[kind])
  } finally {
    resourceLoadingByKind[kind] = false
    loadedResources[kind] = true
  }
}

function selectTab(tab: TabKey) {
  closeContainerStats()
  createOpen.value = false
  resourceModal.value = null
  tokenOpen.value = false
  pendingRemoval.value = null
  networkOpen.value = false
  closeLogs()
  closeTerminal()
  if (tab !== 'container') selectedContainerId.value = ''
  activeTab.value = tab
  refreshActive()
}

function openContainerPage(item: ContainerRecord, page: ContainerPageKey = 'overview') {
  const switchingContainer = selectedContainerId.value !== containerId(item)
  if (activeTab.value === 'container' && (activeContainerPage.value !== page || switchingContainer)) {
    closeLogs()
    closeTerminal()
    closeContainerStats()
  }
  selectedContainerId.value = containerId(item)
  activeTab.value = 'container'
  activeContainerPage.value = page
  if (page === 'overview') connectContainerStats(item)
  else closeContainerStats()
  if (page === 'console') return openTerminal(item)
  if (page === 'files') return openFiles(item)
  if (page === 'logs') return openLogs(item)
  if (page === 'inspect') return openInspect(item)
  if (page === 'network') {
    Promise.all([refreshResources('networks', true), loadContainerInspect(item)])
  }
}

function closeContainerStats() {
  if (statsReconnectTimer) window.clearTimeout(statsReconnectTimer)
  statsReconnectTimer = undefined
  const previous = statsSocket
  statsSocket = null
  statsContainerId = ''
  if (previous && previous.readyState < WebSocket.CLOSING) previous.close(1000, 'container page changed')
  metricsStatus.value = 'closed'
  metricsError.value = ''
  containerMetrics.value = null
  cpuHistory.value = []
  memoryHistory.value = []
}

function connectContainerStats(item: ContainerRecord | null, retry = false) {
  if (!item) return
  const id = containerId(item)
  if (!id || !import.meta.client) return
  if (statsReconnectTimer) window.clearTimeout(statsReconnectTimer)
  statsReconnectTimer = undefined
  if (!['running', 'paused'].includes(containerState(item))) {
    if (statsSocket) {
      const previous = statsSocket
      statsSocket = null
      previous.close(1000, 'container is not running')
    }
    statsContainerId = id
    metricsStatus.value = 'stopped'
    metricsError.value = 'Запустите контейнер, чтобы получать метрики.'
    return
  }
  if (statsSocket && statsContainerId === id && statsSocket.readyState < WebSocket.CLOSING) return
  if (statsSocket) {
    const previous = statsSocket
    statsSocket = null
    previous.close(1000, 'reconnect')
  }
  statsContainerId = id
  if (!retry) {
    containerMetrics.value = null
    cpuHistory.value = []
    memoryHistory.value = []
  }
  metricsStatus.value = retry ? 'reconnecting' : 'connecting'
  metricsError.value = ''
  try {
    const endpoint = new URL(`${apiBase}/api/containers/${encodeURIComponent(id)}/stats`, window.location.href)
    endpoint.protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    if (token.value) endpoint.searchParams.set('access_token', token.value)
    const current = new WebSocket(endpoint)
    statsSocket = current
    current.onopen = () => {
      if (statsSocket === current) metricsStatus.value = 'live'
    }
    current.onmessage = (event) => {
      if (statsSocket !== current) return
      try {
        const payload = JSON.parse(String(event.data))
        if (payload.type === 'error') {
          metricsStatus.value = 'error'
          metricsError.value = 'Podman не предоставил метрики для этого контейнера.'
          current.close()
          return
        }
        const metrics = payload as ContainerMetrics
        containerMetrics.value = metrics
        cpuHistory.value = [...cpuHistory.value, Math.max(0, Number(metrics.cpuPercent) || 0)].slice(-32)
        memoryHistory.value = [...memoryHistory.value, Math.min(100, Math.max(0, Number(metrics.memoryPercent) || 0))].slice(-32)
        metricsStatus.value = 'live'
        metricsError.value = ''
      } catch {
        metricsStatus.value = 'error'
        metricsError.value = 'Некорректный пакет метрик получен от сервера.'
      }
    }
    current.onerror = () => {
      if (statsSocket === current) {
        metricsStatus.value = 'error'
        metricsError.value = 'WebSocket метрик недоступен.'
      }
    }
    current.onclose = () => {
      if (statsSocket !== current) return
      statsSocket = null
      const stillOnPage = activeTab.value === 'container' && activeContainerPage.value === 'overview' && selectedContainerId.value === id
      if (stillOnPage && ['running', 'paused'].includes(containerState(selectedContainer.value || item))) {
        metricsStatus.value = 'reconnecting'
        statsReconnectTimer = window.setTimeout(() => {
          statsReconnectTimer = undefined
          if (activeTab.value === 'container' && activeContainerPage.value === 'overview' && selectedContainerId.value === id) connectContainerStats(selectedContainer.value || item, true)
        }, 4000)
      } else if (stillOnPage) {
        metricsStatus.value = 'stopped'
        metricsError.value = 'Контейнер остановлен.'
      } else {
        metricsStatus.value = 'closed'
      }
    }
  } catch (error: any) {
    metricsStatus.value = 'error'
    metricsError.value = error?.message || 'Не удалось открыть WebSocket метрик.'
  }
}

function formatMetricBytes(value: unknown) {
  const bytes = Number(value || 0)
  if (!Number.isFinite(bytes) || bytes < 0) return '—'
  if (bytes === 0) return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  const unit = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  return `${(bytes / 1024 ** unit).toFixed(unit > 1 ? 1 : 0)} ${units[unit]}`
}

function historyPolyline(values: number[]) {
  if (!values.length) return ''
  const points = values.map((value, index) => `${values.length === 1 ? 50 : index / (values.length - 1) * 100},${38 - Math.min(100, Math.max(0, value)) / 100 * 32}`)
  return points.join(' ')
}

function refreshActive() {
  if (activeTab.value === 'container') {
    const item = selectedContainer.value
    const jobs: Promise<any>[] = [refreshContainers(true)]
    if (activeContainerPage.value === 'network') jobs.push(refreshResources('networks', true))
    if (activeContainerPage.value === 'inspect' || activeContainerPage.value === 'network') {
      if (item) jobs.push(loadContainerInspect(item))
    }
    return Promise.all(jobs)
  }
  if (activeTab.value === 'overview') {
    return Promise.all([
      refreshContainers(true),
      refreshResources('images', true),
      refreshResources('volumes', true),
      refreshResources('networks', true),
    ])
  }
  if (activeTab.value === 'containers') return refreshContainers()
  if (activeTab.value === 'images' || activeTab.value === 'volumes' || activeTab.value === 'networks') {
    return refreshResources(activeTab.value)
  }
  if (activeTab.value === 'registry' && registryProvider.value === 'dockerhub' && registryHubQuery.value.trim()) return searchRegistryDockerHub()
  if (activeTab.value === 'registry' && registryProvider.value === 'ghcr' && ghcrOwner.value.trim()) return listGHCRPackages()

  return Promise.resolve()
}

function openResourceModal(kind: ResourceModalKind) {
  resourceModal.value = kind
  resourceName.value = ''
  if (kind === 'image') {
    hubQuery.value = ''
    hubResults.value = []
    hubSearchLoading.value = false
    hubSearchError.value = ''
    hubPage.value = 1
    hubCount.value = 0
    hubHasNext.value = false
  }
  Object.assign(networkForm, { driver: 'bridge', subnet: '', gateway: '', internal: false, ipv6Enabled: false, dnsEnabled: true })
}

async function searchDockerHub(loadNext = false) {
  const query = hubQuery.value.trim()
  if (!query) {
    hubSearchError.value = 'Введите название образа для поиска.'
    return
  }
  const page = loadNext ? hubPage.value + 1 : 1
  hubSearchLoading.value = true
  hubSearchError.value = ''
  try {
    const params = new URLSearchParams({ q: query, page: String(page), page_size: '10' })
    const result = await apiRequest(`/api/dockerhub/search?${params.toString()}`)
    hubResults.value = loadNext ? [...hubResults.value, ...(result.results || [])] : (result.results || [])
    hubPage.value = page
    hubCount.value = Number(result.count || 0)
    hubHasNext.value = !!result.hasNext
  } catch (error: any) {
    hubSearchError.value = error?.message || 'Не удалось выполнить поиск в Docker Hub.'
  } finally {
    hubSearchLoading.value = false
  }
}

function chooseDockerHubImage(item: ContainerRecord) {
  const image = String(item.image || '')
  if (!image) return
  resourceName.value = `${image}:latest`
  notify(`${t('Image selected')}: ${image}:latest. ${t('You can edit the tag before pulling.')}`)
}

async function searchRegistryDockerHub(loadNext = false) {
  const query = registryHubQuery.value.trim()
  if (!query) {
    registryHubError.value = 'Введите название образа для поиска.'
    return
  }
  const page = loadNext ? registryHubPage.value + 1 : 1
  if (!loadNext) registryHubResults.value = []
  registryHubLoading.value = true
  registryHubError.value = ''
  try {
    const params = new URLSearchParams({ q: query, page: String(page), page_size: '10' })
    const result = await apiRequest(`/api/dockerhub/search?${params.toString()}`)
    registryHubResults.value = loadNext ? [...registryHubResults.value, ...(result.results || [])] : (result.results || [])
    registryHubPage.value = page
    registryHubCount.value = Number(result.count || 0)
    registryHubHasNext.value = !!result.hasNext
  } catch (error: any) {
    registryHubError.value = error?.message || 'Не удалось выполнить поиск в Docker Hub.'
  } finally {
    registryHubLoading.value = false
  }
}

async function listGHCRPackages(loadNext = false) {
  const owner = ghcrOwner.value.trim()
  if (!owner) {
    ghcrPackagesError.value = 'Укажите пользователя или организацию GitHub.'
    return
  }
  const page = loadNext ? ghcrPage.value + 1 : 1
  if (!loadNext) ghcrPackages.value = []
  ghcrPackagesLoading.value = true
  ghcrPackagesError.value = ''
  if (!loadNext) {
    ghcrTagsFor.value = ''
    ghcrTags.value = []
    ghcrTagsError.value = ''
  }
  try {
    const params = new URLSearchParams({ owner, scope: ghcrScope.value, page: String(page), per_page: '20' })
    const result = await apiRequest(`/api/ghcr/packages?${params.toString()}`)
    ghcrPackages.value = loadNext ? [...ghcrPackages.value, ...(result.packages || [])] : (result.packages || [])
    ghcrPage.value = page
    ghcrHasNext.value = !!result.hasNext
  } catch (error: any) {
    ghcrPackagesError.value = error?.message || 'Не удалось загрузить публичные GHCR-образы.'
  } finally {
    ghcrPackagesLoading.value = false
  }
}

async function listGHCRTags(item: ContainerRecord, loadNext = false) {
  const owner = String(item.owner || ghcrOwner.value).trim()
  const name = String(item.name || '').trim()
  if (!owner || !name) return
  const samePackage = ghcrTagsFor.value === `${owner}/${name}`
  const page = loadNext && samePackage ? ghcrTagsPage.value + 1 : 1
  ghcrTagsFor.value = `${owner}/${name}`
  ghcrTagsLoading.value = true
  ghcrTagsError.value = ''
  if (!loadNext || !samePackage) ghcrTags.value = []
  try {
    const params = new URLSearchParams({ scope: ghcrScope.value, page: String(page), per_page: '50' })
    const result = await apiRequest(`/api/ghcr/packages/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/tags?${params.toString()}`)
    ghcrTags.value = loadNext && samePackage ? [...ghcrTags.value, ...(result.versions || [])] : (result.versions || [])
    ghcrTagsPage.value = page
    ghcrTagsHasNext.value = !!result.hasNext
  } catch (error: any) {
    ghcrTagsError.value = error?.message || 'Не удалось загрузить теги этого GHCR-образа.'
  } finally {
    ghcrTagsLoading.value = false
  }
}

function pullRegistryImage(image: string) {
  const reference = String(image || '').trim()
  if (!reference) return
  openResourceModal('image')
  resourceName.value = reference
}

function ghcrImageTag(packageItem: ContainerRecord, tag: string) {
  return `ghcr.io/${String(packageItem.owner || ghcrOwner.value).toLowerCase()}/${String(packageItem.name || '').toLowerCase()}:${tag}`
}

function formatCount(value: unknown) {
  const count = Number(value || 0)
  return Number.isFinite(count) ? new Intl.NumberFormat(locale.value === 'ru' ? 'ru-RU' : 'en-US', { notation: count >= 1_000_000 ? 'compact' : 'standard', maximumFractionDigits: 1 }).format(count) : '0'
}

async function createResource() {
  const kind = resourceModal.value
  const value = resourceName.value.trim()
  if (!kind || !value) return notify(kind === 'image' ? 'Укажите образ' : 'Укажите имя')
  resourceBusy.value = `create:${kind}`
  try {
    if (kind === 'image') {
      await apiRequest('/api/images/pull', { method: 'POST', body: JSON.stringify({ image: value }) })
    } else if (kind === 'network') {
      await apiRequest('/api/networks', { method: 'POST', body: JSON.stringify({ name: value, ...networkForm }) })
    } else {
      await apiRequest('/api/volumes', { method: 'POST', body: JSON.stringify({ name: value }) })
    }
    resourceModal.value = null
    notify(kind === 'image' ? 'Image pulled' : kind === 'volume' ? 'Volume created' : 'Network created')
    await refreshResources(kind === 'image' ? 'images' : kind === 'volume' ? 'volumes' : 'networks', true)
  } catch (error: any) {
    notify(error?.message || 'Не удалось выполнить операцию')
  } finally {
    resourceBusy.value = ''
  }
}

function removeResource(kind: 'images' | 'volumes' | 'networks', item: ContainerRecord) {
  const id = String(readField(item, kind === 'images' ? 'Id' : 'Name', kind === 'images' ? 'ID' : 'name', 'id') || '')
  const display = kind === 'images' ? imageName(item) : id
  if (!id) return notify('Не удалось определить ресурс')
  pendingRemoval.value = { kind, id, display }
}

function requestContainerRemoval(item: ContainerRecord) {
  const id = containerId(item)
  if (!id) return notify('Не удалось определить контейнер')
  pendingRemoval.value = { kind: 'containers', id, display: containerName(item) }
}

async function confirmResourceRemoval() {
  const pending = pendingRemoval.value
  if (!pending) return
  resourceBusy.value = `${pending.kind}:${pending.id}`
  try {
    const url = pending.kind === 'containers'
      ? `/api/containers/${encodeURIComponent(pending.id)}`
      : `/api/${pending.kind}/${encodeURIComponent(pending.id)}`
    await apiRequest(url, { method: 'DELETE' })
    pendingRemoval.value = null
    notify(pending.kind === 'containers' ? 'Контейнер удалён; тома сохранены' : 'Ресурс удалён')
    if (pending.kind === 'containers') await refreshContainers(true)
    else await refreshResources(pending.kind, true)
  } catch (error: any) {
    notify(error?.message || 'Не удалось удалить ресурс')
  } finally {
    resourceBusy.value = ''
  }
}

function imageName(item: ContainerRecord) {
  const tags = readField(item, 'RepoTags', 'repoTags', 'Names', 'names')
  return Array.isArray(tags) && tags.length ? String(tags[0]) : String(readField(item, 'Id', 'ID', 'id') || 'untagged image').slice(0, 24)
}
function networkSubnets(item: ContainerRecord) {
  const values = readField(item, 'Subnets', 'subnets')
  if (!Array.isArray(values) || !values.length) return '-'
  return values.map((subnet: any) => subnet.Subnet ?? subnet.subnet ?? subnet.CIDR ?? subnet.cidr ?? '-').join(', ')
}
function formatBytes(value: any) {
  const bytes = Number(value || 0)
  if (!bytes) return '-'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const step = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  return `${(bytes / 1024 ** step).toFixed(step > 1 ? 1 : 0)} ${units[step]}`
}

function saveToken() {
  if (import.meta.client) localStorage.setItem('servlab-token', token.value.trim())
  token.value = token.value.trim()
  tokenOpen.value = false
  refreshActive()
}

async function runAction(item: ContainerRecord, action: 'start' | 'stop' | 'restart' | 'pause' | 'unpause') {
  const id = containerId(item)
  busyId.value = id
  try {
    await apiRequest(`/api/containers/${encodeURIComponent(id)}/${action}`, { method: 'POST' })
    const actionLabels = { start: 'Start', stop: 'Stop', restart: 'Restart', pause: 'Pause', unpause: 'Resume' } as const
    notify(`${t(actionLabels[action])} ${t('Action sent')}`)
    await refreshContainers(true)
    if (activeTab.value === 'container' && activeContainerPage.value === 'overview' && selectedContainerId.value === id) {
      connectContainerStats(containers.value.find(container => containerId(container) === id) || item)
    }
  } catch (error: any) {
    notify(error?.message || 'Операция не выполнена')
  } finally {
    busyId.value = ''
  }
}

async function loadContainerInspect(item: ContainerRecord) {
  inspectTarget.value = item
  inspectData.value = null
  envSnapshot.value = {}
  envDraft.value = {}
  envBackup.value = null
  envReviewOpen.value = false
  renameContainerName.value = containerName(item).replace(/^\//, '')
  inspectLoading.value = true
  try {
    const id = containerId(item)
    inspectData.value = await apiRequest(`/api/containers/${encodeURIComponent(id)}`)
    const config = readField(inspectData.value, 'Config', 'config') || {}
    const parsed = environmentArrayToObject(readField(config, 'Env', 'env') || [])
    envSnapshot.value = parsed
    envDraft.value = { ...parsed }
    const backupResult = await apiRequest(`/api/containers/${encodeURIComponent(id)}/env-backup`)
    envBackup.value = backupResult.backup || null
  } catch (error: any) {
    notify(error?.message || 'Не удалось загрузить сведения о контейнере')
  } finally {
    inspectLoading.value = false
  }
}

function environmentArrayToObject(values: unknown[]): Record<string, string> {
  const result: Record<string, string> = {}
  for (const item of values) {
    const raw = String(item)
    const separator = raw.indexOf('=')
    if (separator > 0) result[raw.slice(0, separator)] = raw.slice(separator + 1)
    else if (raw) result[raw] = ''
  }
  return result
}

const envKeys = computed(() => Object.keys(envDraft.value).sort((a, b) => a.localeCompare(b)))
const envDiff = computed(() => {
  const keys = new Set([...Object.keys(envSnapshot.value), ...Object.keys(envDraft.value)])
  return [...keys].sort().flatMap((key) => {
    const had = Object.hasOwn(envSnapshot.value, key)
    const has = Object.hasOwn(envDraft.value, key)
    if (had && has && envSnapshot.value[key] === envDraft.value[key]) return []
    return [{ key, kind: !had ? 'added' : !has ? 'removed' : 'changed', oldValue: envSnapshot.value[key] || '', newValue: envDraft.value[key] || '' }]
  })
})
const envIsDirty = computed(() => envDiff.value.length > 0)
watch(envDraft, () => { envReviewOpen.value = false }, { deep: true })

function addEnvVariable() {
  const key = envNewKey.value.trim()
  if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(key)) return notify('Имя переменной должно начинаться с буквы или _ и содержать только буквы, цифры и _')
  if (Object.hasOwn(envDraft.value, key)) return notify('Переменная с таким именем уже есть')
  envDraft.value = { ...envDraft.value, [key]: envNewValue.value }
  envNewKey.value = ''
  envNewValue.value = ''
  envReviewOpen.value = false
}

function removeEnvVariable(key: string) {
  const next = { ...envDraft.value }
  delete next[key]
  envDraft.value = next
  envReviewOpen.value = false
}

function reviewEnvChanges() {
  if (!envIsDirty.value) return notify('Изменений нет')
  envReviewOpen.value = true
}

async function applyEnvChanges() {
  const item = inspectTarget.value
  const id = item && containerId(item)
  if (!id || !envReviewOpen.value || !envIsDirty.value) return
  envBusy.value = true
  try {
    const result = await apiRequest(`/api/containers/${encodeURIComponent(id)}/env`, {
      method: 'POST',
      body: JSON.stringify({ env: envDraft.value, expectedEnv: envSnapshot.value, confirmed: true }),
    })
    if (result.unchanged) {
      notify('Переменные окружения не изменились')
      return
    }
    notify(`${t('Environment updated; container recreated. Rollback saved:')} ${result.backupImage}`)
    envReviewOpen.value = false
    await refreshContainers(true)
    const replacement = containers.value.find(candidate => containerId(candidate) === String(result.containerId))
    if (replacement) {
      selectedContainerId.value = String(result.containerId)
      await loadContainerInspect(replacement)
    }
  } catch (error: any) {
    notify(error?.message || 'Не удалось обновить Env')
  } finally {
    envBusy.value = false
  }
}

async function rollbackEnvChanges() {
  const item = inspectTarget.value
  const id = item && containerId(item)
  if (!id || !envBackup.value || envRollbackBusy.value) return
  const approved = import.meta.client && window.confirm(`Откатить Env и файловый слой к сохранённому состоянию?\nОбраз: ${envBackup.value.backupImage}`)
  if (!approved) return
  envRollbackBusy.value = true
  try {
    const result = await apiRequest(`/api/containers/${encodeURIComponent(id)}/env-rollback`, {
      method: 'POST', body: JSON.stringify({ confirmed: true }),
    })
    notify('Previous container state restored')
    await refreshContainers(true)
    const restored = containers.value.find(candidate => containerId(candidate) === String(result.containerId))
    if (restored) {
      selectedContainerId.value = String(result.containerId)
      await loadContainerInspect(restored)
    }
  } catch (error: any) {
    notify(error?.message || 'Не удалось выполнить откат')
  } finally {
    envRollbackBusy.value = false
  }
}

async function openInspect(item: ContainerRecord) {
  selectedContainerId.value = containerId(item)
  activeTab.value = 'container'
  activeContainerPage.value = 'inspect'
  inspectOpen.value = false
  await loadContainerInspect(item)
}

async function saveContainerName() {
  const id = inspectTarget.value && containerId(inspectTarget.value)
  const name = renameContainerName.value.trim()
  if (!id || !name) return notify('Введите имя контейнера')
  renameContainerBusy.value = true
  try {
    await apiRequest(`/api/containers/${encodeURIComponent(id)}/rename`, { method: 'POST', body: JSON.stringify({ name }) })
    notify('Имя контейнера изменено')
    await refreshContainers(true)
    inspectOpen.value = false
  } catch (error: any) {
    notify(error?.message || 'Не удалось переименовать контейнер')
  } finally {
    renameContainerBusy.value = false
  }
}

const inspectState = computed(() => readField(inspectData.value || {}, 'State', 'state') || {})
const inspectConfig = computed(() => readField(inspectData.value || {}, 'Config', 'config') || {})
const inspectMounts = computed(() => readField(inspectData.value || {}, 'Mounts', 'mounts') || [])
const inspectNetworks = computed(() => {
  const settings = readField(inspectData.value || {}, 'NetworkSettings', 'networkSettings') || {}
  return readField(settings, 'Networks', 'networks') || {}
})
const inspectNetworkEntries = computed(() => Object.entries(inspectNetworks.value))
const selectedNetworkNames = computed(() => new Set(inspectNetworkEntries.value.map(([name]) => String(name))))
function selectedContainerHasNetwork(network: ContainerRecord) {
  return selectedNetworkNames.value.has(String(readField(network, 'name', 'Name') || ''))
}
async function toggleSelectedContainerNetwork(network: ContainerRecord) {
  const item = selectedContainer.value
  const name = String(readField(network, 'name', 'Name') || '')
  if (!item || !name) return
  networkTarget.value = network
  await changeNetworkConnection(!selectedContainerHasNetwork(network), containerId(item))
  await loadContainerInspect(item)
}
const inspectCommand = computed(() => { 
  const args = readField(inspectData.value || {}, 'Args', 'args') || []
  return [readField(inspectData.value || {}, 'Path', 'path'), ...args].filter(Boolean).join(' ') || '-'
})

async function createContainer() {
  if (!createForm.image.trim()) {
    notify('Укажите образ контейнера')
    return
  }
  const payload: Record<string, any> = {
    image: createForm.image.trim(),
    name: createForm.name.trim() || undefined,
    ports: createForm.ports.split(',').map(p => p.trim()).filter(Boolean),
  }
  if (createForm.memoryMb) payload.memoryBytes = Math.round(Number(createForm.memoryMb) * 1024 * 1024)
  if (createForm.cpuCores) payload.cpuQuota = Math.round(Number(createForm.cpuCores) * 100000)
  try {
    await apiRequest('/api/containers', { method: 'POST', body: JSON.stringify(payload) })
    createOpen.value = false
    Object.assign(createForm, { image: '', name: '', ports: '', memoryMb: '', cpuCores: '' })
    notify('Контейнер создан')
    await refreshContainers(true)
  } catch (error: any) {
    notify(error?.message || 'Не удалось создать контейнер')
  }
}

function openLogs(item: ContainerRecord) {
  selectedContainerId.value = containerId(item)
  activeTab.value = 'container'
  activeContainerPage.value = 'logs'
  closeLogs()
  logTarget.value = item
  logs.value = []
  logsOpen.value = true
  logState.value = 'connecting'
  const wsProtocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const url = new URL(`${wsProtocol}//${window.location.host}${apiBase}/api/containers/${encodeURIComponent(containerId(item))}/logs`)
  url.searchParams.set('access_token', token.value)
  socket = new WebSocket(url)
  socket.onopen = () => { logState.value = 'connected' }
  socket.onmessage = event => {
    logs.value.push(String(event.data))
    if (logs.value.length > 400) logs.value.splice(0, logs.value.length - 400)
    nextTick(() => {
      const el = document.querySelector('.log-output')
      if (el) el.scrollTop = el.scrollHeight
    })
  }
  socket.onerror = () => { logState.value = 'closed'; notify('Ошибка подключения к потоку логов') }
  socket.onclose = () => { logState.value = 'closed' }
}
function closeLogs() {
  if (socket) {
    socket.onclose = null
    socket.close()
    socket = null
  }
  logsOpen.value = false
  logState.value = 'closed'
}

function disposeTerminalView() {
  terminalResizeObserver?.disconnect()
  terminalResizeObserver = null
  terminalInstance?.dispose()
  terminalInstance = null
  terminalFitAddon = null
  terminalMounted.value = false
}

function openTerminal(item: ContainerRecord) {
  selectedContainerId.value = containerId(item)
  activeTab.value = 'container'
  activeContainerPage.value = 'console'
  closeLogs()
  disconnectTerminal()
  disposeTerminalView()
  terminalTarget.value = item
  terminalState.value = 'closed'
  terminalMode.value = 'shell'
  terminalCommand.value = ''
  commandResult.value = null
}

function setTerminalMode(mode: 'shell' | 'command') {
  if (terminalState.value !== 'closed') disconnectTerminal()
  if (mode !== terminalMode.value) disposeTerminalView()
  terminalMode.value = mode
}

function disconnectTerminal() {
  if (socket) {
    const activeSocket = socket
    socket = null
    activeSocket.onclose = null
    activeSocket.close(1000, 'terminal disconnected')
  }
  terminalState.value = 'closed'
}

function sendTerminalBytes(value: string) {
  if (socket?.readyState === WebSocket.OPEN && value) socket.send(terminalEncoder.encode(value))
}

function sendTerminalResize() {
  if (!socket || socket.readyState !== WebSocket.OPEN || !terminalInstance || !terminalFitAddon) return
  terminalFitAddon.fit()
  socket.send(JSON.stringify({
    type: 'resize',
    width: Math.max(20, Math.min(500, terminalInstance.cols)),
    height: Math.max(5, Math.min(300, terminalInstance.rows)),
  }))
}

function mountTerminalView() {
  if (!terminalElement.value) return null
  disposeTerminalView()
  const terminal = new Terminal({
    cursorBlink: true,
    convertEol: true,
    fontSize: 13,
    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
    theme: {
      background: '#0b0b0b', foreground: '#e5e5e5', cursor: '#e5e5e5',
      selectionBackground: '#264b73', black: '#171717', red: '#d46a6a', green: '#76b982',
      yellow: '#d0b36b', blue: '#6d9ed1', magenta: '#b28ac7', cyan: '#68b6b0', white: '#d8d8d8',
    },
  })
  const fit = new FitAddon()
  terminal.loadAddon(fit)
  terminal.open(terminalElement.value)
  terminalInstance = terminal
  terminalMounted.value = true
  terminalFitAddon = fit
  fit.fit()
  terminal.onData(data => sendTerminalBytes(data))
  terminalResizeObserver = new ResizeObserver(() => {
    fit.fit()
    sendTerminalResize()
  })
  terminalResizeObserver.observe(terminalElement.value)
  return terminal
}

function connectTerminal() {
  const item = terminalTarget.value
  if (!item || terminalState.value !== 'closed') return
  terminalState.value = 'connecting'
  nextTick(() => {
    const terminal = mountTerminalView()
    if (!terminal) {
      terminalState.value = 'closed'
      notify('Не удалось открыть область терминала')
      return
    }
    const wsProtocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const url = new URL(`${wsProtocol}//${window.location.host}${apiBase}/api/containers/${encodeURIComponent(containerId(item))}/terminal`)
    url.searchParams.set('access_token', token.value)
    url.searchParams.set('shell', terminalShell.value)
    if (terminalRunAsRoot.value) url.searchParams.set('run_as_root', 'true')
    socket = new WebSocket(url)
    socket.binaryType = 'arraybuffer'
    socket.onopen = () => {
      terminalState.value = 'connected'
      terminalFitAddon?.fit()
      sendTerminalResize()
      terminal.focus()
    }
    socket.onmessage = async event => {
      if (typeof event.data === 'string') terminal.write(event.data)
      else if (event.data instanceof ArrayBuffer) terminal.write(new Uint8Array(event.data))
      else if (event.data instanceof Blob) terminal.write(new Uint8Array(await event.data.arrayBuffer()))
    }
    socket.onerror = () => {
      terminalState.value = 'closed'
      notify('Ошибка подключения к терминалу')
    }
    socket.onclose = () => { terminalState.value = 'closed' }
  })
}

function closeTerminal() {
  disconnectTerminal()
  disposeTerminalView()
}

async function runOneShotCommand() {
  const id = terminalTarget.value && containerId(terminalTarget.value)
  const line = terminalCommand.value.trim()
  if (!id || !line) return notify('Введите команду')
  commandBusy.value = true
  try {
    const result = await apiRequest(`/api/containers/${encodeURIComponent(id)}/exec`, {
      method: 'POST', body: JSON.stringify({ command: ['/bin/sh', '-lc', line], runAsRoot: terminalRunAsRoot.value }),
    })
    commandResult.value = result
    if (result.exitCode === 0) notify('Команда выполнена')
    else notify(`${t('Command exited with code')} ${result.exitCode}`)
  } catch (error: any) {
    notify(error?.message || 'Ошибка выполнения команды')
  } finally {
    commandBusy.value = false
  }
}

async function openFiles(item: ContainerRecord) {
  selectedContainerId.value = containerId(item)
  activeTab.value = 'container'
  activeContainerPage.value = 'files'
  filesTarget.value = item
  filePath.value = '/'
  fileEntries.value = []
  fileMounts.value = []
  filesOpen.value = false
  await Promise.all([loadContainerFiles('/'), loadContainerMounts(item)])
}

async function loadContainerMounts(item: ContainerRecord) {
  try {
    const inspect = await apiRequest(`/api/containers/${encodeURIComponent(containerId(item))}`)
    const mounts = readField(inspect, 'Mounts', 'mounts')
    fileMounts.value = Array.isArray(mounts) ? mounts : []
  } catch (error: any) {
    notify(error?.message || 'Не удалось загрузить точки монтирования')
  }
}

function jumpToMount(event: Event) {
  const targetPath = (event.target as HTMLSelectElement).value
  if (targetPath) loadContainerFiles(targetPath)
}

async function loadContainerFiles(targetPath = filePath.value) {
  const id = filesTarget.value && containerId(filesTarget.value)
  if (!id) return
  fileLoading.value = true
  try {
    const result = await apiRequest(`/api/containers/${encodeURIComponent(id)}/files?path=${encodeURIComponent(targetPath)}`)
    filePath.value = result.path || targetPath
    fileEntries.value = Array.isArray(result.entries) ? result.entries : []
  } catch (error: any) {
    notify(error?.message || 'Не удалось открыть каталог')
  } finally {
    fileLoading.value = false
  }
}

const sortedFileEntries = computed(() => [...fileEntries.value].sort((a, b) => Number(!!b.isDir) - Number(!!a.isDir) || String(a.name).localeCompare(String(b.name))))
const parentFilePath = computed(() => {
  const parts = filePath.value.split('/').filter(Boolean)
  parts.pop()
  return `/${parts.join('/')}` || '/'
})

function openFileEntry(entry: ContainerRecord) {
  if (entry.isDir) loadContainerFiles(entry.path)
  else if (!entry.isLink) downloadContainerFile(entry.path)
}

async function uploadContainerFile(event: Event) {
  const field = event.target as HTMLInputElement
  const file = field.files?.[0]
  const id = filesTarget.value && containerId(filesTarget.value)
  if (!file || !id) return
  const form = new FormData()
  form.set('path', filePath.value)
  form.set('file', file)
  fileBusy.value = true
  try {
    await apiRequest(`/api/containers/${encodeURIComponent(id)}/files/upload`, { method: 'POST', body: form })
    notify('Файл загружен')
    await loadContainerFiles()
  } catch (error: any) {
    notify(error?.message || 'Не удалось загрузить файл')
  } finally {
    fileBusy.value = false
    field.value = ''
  }
}

async function downloadContainerFile(targetPath: string) {
  const id = filesTarget.value && containerId(filesTarget.value)
  if (!id) return
  try {
    const response = await fetch(`${apiBase}/api/containers/${encodeURIComponent(id)}/files/download?path=${encodeURIComponent(targetPath)}`, { headers: { Authorization: `Bearer ${token.value}` } })
    if (!response.ok) throw new Error((await response.json().catch(() => ({}))).error || 'Не удалось скачать файл')
    const blob = await response.blob()
    const anchor = document.createElement('a')
    anchor.href = URL.createObjectURL(blob)
    anchor.download = targetPath.split('/').pop() || 'download'
    anchor.click()
    URL.revokeObjectURL(anchor.href)
  } catch (error: any) {
    notify(error?.message || 'Не удалось скачать файл')
  }
}

async function createContainerFolder() {
  const id = filesTarget.value && containerId(filesTarget.value)
  const name = newFolderName.value.trim()
  if (!id || !name || name.includes('/') || name === '.' || name === '..') return notify('Введите корректное имя папки')
  fileBusy.value = true
  try {
    await apiRequest(`/api/containers/${encodeURIComponent(id)}/files/action`, { method: 'POST', body: JSON.stringify({ action: 'mkdir', path: `${filePath.value.replace(/\/$/, '')}/${name}` }) })
    newFolderName.value = ''
    notify('Папка создана')
    await loadContainerFiles()
  } catch (error: any) {
    notify(error?.message || 'Не удалось создать папку')
  } finally {
    fileBusy.value = false
  }
}

async function createContainerFile() {
  const id = filesTarget.value && containerId(filesTarget.value)
  const name = createFileName.value.trim()
  if (!id || !name || name.includes('/') || name === '.' || name === '..') return notify('Введите корректное имя файла')
  fileBusy.value = true
  try {
    await apiRequest(`/api/containers/${encodeURIComponent(id)}/files/action`, { method: 'POST', body: JSON.stringify({ action: 'create', path: `${filePath.value.replace(/\/$/, '')}/${name}` }) })
    createFileName.value = ''
    notify('Файл создан')
    await loadContainerFiles()
  } catch (error: any) {
    notify(error?.message || 'Не удалось создать файл')
  } finally {
    fileBusy.value = false
  }
}

function beginFileRename(entry: ContainerRecord) {
  renameTarget.value = entry.path
  renameValue.value = entry.name
  fileDeleteTarget.value = ''
}

async function saveFileRename() {
  const id = filesTarget.value && containerId(filesTarget.value)
  const name = renameValue.value.trim()
  if (!id || !renameTarget.value || !name || name.includes('/')) return notify('Введите корректное имя')
  const newPath = `${filePath.value.replace(/\/$/, '')}/${name}`
  fileBusy.value = true
  try {
    await apiRequest(`/api/containers/${encodeURIComponent(id)}/files/action`, { method: 'POST', body: JSON.stringify({ action: 'rename', path: renameTarget.value, newPath }) })
    renameTarget.value = ''
    notify('Имя изменено')
    await loadContainerFiles()
  } catch (error: any) {
    notify(error?.message || 'Не удалось переименовать')
  } finally {
    fileBusy.value = false
  }
}

async function deleteContainerFile() {
  const id = filesTarget.value && containerId(filesTarget.value)
  if (!id || !fileDeleteTarget.value) return
  fileBusy.value = true
  try {
    await apiRequest(`/api/containers/${encodeURIComponent(id)}/files/action`, { method: 'POST', body: JSON.stringify({ action: 'delete', path: fileDeleteTarget.value }) })
    fileDeleteTarget.value = ''
    notify('Файл удалён')
    await loadContainerFiles()
  } catch (error: any) {
    notify(error?.message || 'Не удалось удалить файл')
  } finally {
    fileBusy.value = false
  }
}

async function openNetworkConnections(network: ContainerRecord) {
  networkTarget.value = network
  networkOpen.value = true
  networkContainerId.value = ''
  await refreshNetworkDetails()
}

async function refreshNetworkDetails() {
  const name = networkTarget.value && String(readField(networkTarget.value, 'name', 'Name') || '')
  if (!name) return
  networkBusy.value = true
  try {
    networkDetails.value = await apiRequest(`/api/networks/${encodeURIComponent(name)}`)
  } catch (error: any) {
    notify(error?.message || 'Не удалось загрузить сведения о сети')
  } finally {
    networkBusy.value = false
  }
}

const networkAttachedContainers = computed(() => {
  const raw = readField(networkDetails.value || {}, 'Containers', 'containers')
  if (Array.isArray(raw)) return raw
  if (raw && typeof raw === 'object') return Object.entries(raw).map(([id, value]: [string, any]) => ({ id, ...(value || {}) }))
  return []
})
const networkAttachedIDs = computed(() => new Set(networkAttachedContainers.value.map((item: any) => String(readField(item, 'id', 'ID', 'Id') || ''))))
const networkAvailableContainers = computed(() => containers.value.filter(item => !networkAttachedIDs.value.has(containerId(item))))

async function changeNetworkConnection(connect: boolean, containerValue: string) {
  const name = networkTarget.value && String(readField(networkTarget.value, 'name', 'Name') || '')
  if (!name || !containerValue) return
  networkBusy.value = true
  try {
    await apiRequest(`/api/networks/${encodeURIComponent(name)}/${connect ? 'connect' : 'disconnect'}`, { method: 'POST', body: JSON.stringify({ containerId: containerValue }) })
    notify(connect ? 'Контейнер подключён к сети' : 'Контейнер отключён от сети')
    await Promise.all([refreshNetworkDetails(), refreshResources('networks', true)])
  } catch (error: any) {
    notify(error?.message || 'Не удалось изменить подключение сети')
  } finally {
    networkBusy.value = false
  }
}

onMounted(() => {
  initializeLocale()
  loadSetupStatus()
})
onBeforeUnmount(() => {
  closeContainerStats()
  if (toastTimer) clearTimeout(toastTimer)
  if (refreshTimer) window.clearInterval(refreshTimer)
  if (socket) socket.close()
})
</script>

<template>
  <main v-if="setupLoading" class="setup-screen">
    <section class="setup-card setup-message">
      <button class="locale-toggle setup-locale-toggle" type="button" :aria-label="t('Switch language')" @click="toggleLocale">{{ locale === 'ru' ? 'EN' : 'RU' }}</button>
      <div class="setup-brand"><img src="/servnix-logo.png" alt=""><strong>{{ projectName }}</strong></div>
      <div class="setup-loader"></div>
      <p>{{ t("Проверка конфигурации") }}</p>
    </section>
  </main>

  <main v-else-if="setupCheckFailed" class="setup-screen">
    <section class="setup-card setup-message">
      <button class="locale-toggle setup-locale-toggle" type="button" :aria-label="t('Switch language')" @click="toggleLocale">{{ locale === 'ru' ? 'EN' : 'RU' }}</button>
      <div class="setup-brand"><img src="/servnix-logo.png" alt=""><strong>{{ projectName }}</strong></div>
      <p class="setup-error">{{ t(setupError) }}</p>
      <button class="button button-secondary trail-item" @click="loadSetupStatus">{{ t("Повторить") }}</button>
    </section>
  </main>

  <main v-else-if="setupRequired" class="setup-screen">
    <section class="setup-card">
      <button class="locale-toggle setup-locale-toggle" type="button" :aria-label="t('Switch language')" @click="toggleLocale">{{ locale === 'ru' ? 'EN' : 'RU' }}</button>
      <div class="setup-brand"><img src="/servnix-logo.png" alt=""><strong>{{ t("Первый запуск") }}</strong></div>
      <h1>{{ t("Настройка") }}</h1>
      <p class="setup-intro">{{ t("Укажите токен для доступа к панели и её имя.") }}</p>
      <form class="form-stack" @submit.prevent="completeSetup">
        <label class="field"><span>{{ t("Название проекта") }}</span><input v-model="setupForm.projectName" maxlength="64" :placeholder="t('servlab')"><small>{{ t("По умолчанию: servlab") }}</small></label>
        <label class="field"><span>{{ t("API-токен") }}</span><div class="token-input"><input v-model="setupForm.token" :type="setupTokenVisible ? 'text' : 'password'" autocomplete="new-password" minlength="24" required :placeholder="t('Minimum 24 characters')"><button type="button" class="button button-secondary trail-item" @click="setupTokenVisible = !setupTokenVisible">{{ setupTokenVisible ? t('Hide') : t('Show') }}</button></div></label>
        <button type="button" class="text-button" @click="generateSetupToken">{{ t("Создать случайный токен") }}</button>
        <p v-if="setupError" class="form-error" role="alert">{{ t(setupError) }}</p>
        <button type="submit" class="button button-primary trail-item">{{ t("Сохранить настройки") }}</button>
      </form>
      <p class="setup-foot"><span>v{{ displayVersion }}</span> {{ t("· Токен сохранится в закрытом файле servlab.db.") }}</p>
    </section>
  </main>

  <div v-else class="app-shell">
    <aside class="sidebar">
      <a class="brand" href="#overview" @click.prevent="selectTab('overview')">
        <img src="/servnix-logo.png" alt="Servnix" class="brand-logo">
        <span><strong>{{ projectName }}</strong><small>{{ t("CONTAINERED") }}</small></span>
      </a>
      <nav class="navigation" :aria-label="t('Navigation')">
        <span class="nav-caption">{{ t("РАБОЧАЯ ОБЛАСТЬ") }}</span>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'overview' }" @click="selectTab('overview')"><AppIcon name="dashboard" /><span>{{ t("Overview") }}</span></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'containers' }" @click="selectTab('containers')"><AppIcon name="box" /><span>{{ t("Containers") }}</span><small>{{ containers.length }}</small></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'images' }" @click="selectTab('images')"><AppIcon name="photo" /><span>{{ t("Images") }}</span><small>{{ images.length }}</small></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'registry' }" @click="selectTab('registry')"><AppIcon name="search" /><span>{{ t("Registry") }}</span></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'volumes' }" @click="selectTab('volumes')"><AppIcon name="database" /><span>{{ t("Volumes") }}</span><small>{{ volumes.length }}</small></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'networks' }" @click="selectTab('networks')"><AppIcon name="network" /><span>{{ t("Networks") }}</span><small>{{ networks.length }}</small></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'settings' }" @click="selectTab('settings')"><AppIcon name="settings" /><span>{{ t("Settings") }}</span></button>
      </nav>
      <nav v-if="activeTab === 'container' && selectedContainer" class="container-navigation" :aria-label="t('Container sections')">
        <span class="nav-caption">{{ containerName(selectedContainer) }}</span>
        <button v-for="page in containerPages" :key="page.key" class="nav-item trail-item" :class="{ active: activeContainerPage === page.key }" @click="openContainerPage(selectedContainer, page.key)"><AppIcon :name="page.icon" /><span>{{ page.label }}</span></button>
      </nav>
      <div class="sidebar-bottom">
        <a class="help-link trail-item" href="http://wiki.servlab.pro/CONTAINERED" target="_blank" rel="noopener noreferrer">{{ t("Documentation") }} <AppIcon name="arrow" /></a>
        <div class="instance-name"><span>{{ t("INSTANCE") }}</span><strong>{{ projectName }}</strong></div>
      </div>
    </aside>

    <main class="main-content">
      <header class="topbar">
        <div class="breadcrumbs"><span>{{ projectName }}</span><span>/</span><strong>{{ pageTitle }}</strong></div>
        <div class="topbar-actions">
          <button class="locale-toggle" type="button" :aria-label="t('Switch language')" @click="toggleLocale">{{ locale === 'ru' ? 'EN' : 'RU' }}</button>
          <span class="connection-state" :class="`state-${connection}`"><i></i>{{ connection === 'online' ? t('Connected') : connection === 'loading' ? t('Checking') : t('Disconnected') }}</span>
          <button class="button button-secondary trail-item button-compact" :aria-label="t('Refresh')" @click="refreshActive"><AppIcon name="refresh" :class="{ spinning: loading || resourceLoading }" />{{ t("Refresh") }}</button>
        </div>
      </header>

      <div class="page-wrap">
        <section class="page-heading">
          <div><h1>{{ pageTitle }}</h1><p>{{ pageDescription }}</p></div>
          <button v-if="activeTab === 'overview' || activeTab === 'containers'" class="button button-primary trail-item" @click="createOpen = true">{{ t("New container") }}</button>
          <button v-else-if="activeTab === 'images'" class="button button-primary trail-item" @click="openResourceModal('image')">{{ t("Pull image") }}</button>
          <button v-else-if="activeTab === 'volumes'" class="button button-primary trail-item" @click="openResourceModal('volume')">{{ t("New volume") }}</button>
          <button v-else-if="activeTab === 'networks'" class="button button-primary trail-item" @click="openResourceModal('network')">{{ t("New network") }}</button>
        </section>

        <div v-if="connection === 'offline'" class="notice"><span>{{ t("Podman is disconnected.") }}</span><button class="text-button" @click="tokenOpen = true">{{ t("Configure token") }}</button></div>

        <template v-if="activeTab === 'container'">
          <div v-if="!selectedContainer" class="empty-state"><strong>{{ t("Контейнер не найден") }}</strong><span>{{ t("Обновите список или вернитесь к контейнерам.") }}</span><button class="button button-secondary trail-item" @click="selectTab('containers')">{{ t("К списку контейнеров") }}</button></div>
          <template v-else>
            <section v-if="activeContainerPage === 'overview'" class="container-overview-grid">
              <article class="panel container-hero"><div class="container-hero-main"><div><span class="eyebrow">{{ t("CONTAINER") }}</span><h2>{{ containerName(selectedContainer) }}</h2><code>{{ containerId(selectedContainer) }}</code></div><span class="status-label" :class="`container-${containerState(selectedContainer)}`">{{ containerStatus(selectedContainer) }}</span></div>
                <div class="container-actions"><button v-if="!['running', 'paused'].includes(containerState(selectedContainer))" class="button button-primary trail-item" :disabled="busyId === containerId(selectedContainer)" @click="runAction(selectedContainer, 'start')">{{ t("Запустить") }}</button><button v-else-if="containerState(selectedContainer) === 'paused'" class="button button-primary trail-item" :disabled="busyId === containerId(selectedContainer)" @click="runAction(selectedContainer, 'unpause')">{{ t("Продолжить") }}</button><button v-else class="button button-secondary trail-item" :disabled="busyId === containerId(selectedContainer)" @click="runAction(selectedContainer, 'pause')">{{ t("Пауза") }}</button><button v-if="['running', 'paused'].includes(containerState(selectedContainer))" class="button button-secondary trail-item" :disabled="busyId === containerId(selectedContainer)" @click="runAction(selectedContainer, 'restart')">{{ t("Перезапустить") }}</button><button v-if="['running', 'paused'].includes(containerState(selectedContainer))" class="button button-secondary trail-item" :disabled="busyId === containerId(selectedContainer)" @click="runAction(selectedContainer, 'stop')">{{ t("Остановить") }}</button><button class="button button-danger trail-item" @click="requestContainerRemoval(selectedContainer)">{{ t("Удалить") }}</button></div>
              </article>
              <article class="panel"><div class="panel-heading"><div><h2>{{ t("Сведения") }}</h2><p>{{ t("Состояние и параметры контейнера") }}</p></div></div><div class="container-info-grid"><div><span>{{ t("Образ") }}</span><strong>{{ containerImage(selectedContainer) }}</strong></div><div><span>{{ t("Порты") }}</span><strong>{{ portList(selectedContainer) }}</strong></div><div><span>{{ t("Создан") }}</span><strong>{{ createdAt(selectedContainer) }}</strong></div><div><span>{{ t("Идентификатор") }}</span><strong class="mono">{{ containerId(selectedContainer).slice(0, 16) }}</strong></div></div></article>
            </section>
            <section v-if="activeContainerPage === 'overview'" class="panel live-metrics-panel" :aria-busy="metricsStatus === 'connecting' || metricsStatus === 'reconnecting'">
              <div class="panel-heading live-metrics-heading"><div><h2>{{ t("CPU и память") }}</h2><p>{{ metricsStatus === 'live' ? t('Updated in real time · WebSocket') : metricsStatus === 'connecting' ? t('Connecting to stream…') : metricsStatus === 'reconnecting' ? t('Reconnecting to stream…') : metricsStatus === 'stopped' ? t('Container stopped') : metricsStatus === 'error' ? t('Metrics stream unavailable') : t('Stream disconnected') }}</p></div><div class="metrics-heading-actions"><span class="status-label" :class="metricsStatus === 'live' ? 'container-running' : 'container-exited'">{{ metricsStatus === 'live' ? t('Live') : metricsStatus === 'connecting' || metricsStatus === 'reconnecting' ? t('Connecting') : t('Disconnected') }}</span><button v-if="metricsStatus === 'error' || metricsStatus === 'closed'" class="text-button" @click="connectContainerStats(selectedContainer)">{{ t("Повторить") }}</button></div></div>
              <div class="live-metric-grid"><article class="live-metric-card"><div class="live-metric-top"><span>{{ t("CPU") }}</span><strong>{{ containerMetrics ? `${containerMetrics.cpuPercent.toFixed(1)}%` : '—' }}</strong></div><div class="live-metric-track"><i class="cpu-fill" :style="{ width: `${Math.min(100, Math.max(0, containerMetrics?.cpuPercent || 0))}%` }"></i></div><svg class="metric-sparkline cpu-sparkline" viewBox="0 0 100 42" preserveAspectRatio="none" aria-hidden="true"><polyline :points="historyPolyline(cpuHistory)" /></svg><small>{{ containerMetrics ? `PID ${containerMetrics.pids} · ${formatTime(containerMetrics.updatedAt)}` : t('Waiting for data') }}</small></article><article class="live-metric-card"><div class="live-metric-top"><span>{{ t("Память") }}</span><strong>{{ containerMetrics ? `${containerMetrics.memoryPercent.toFixed(1)}%` : '—' }}</strong></div><div class="live-metric-track"><i class="memory-fill" :style="{ width: `${Math.min(100, Math.max(0, containerMetrics?.memoryPercent || 0))}%` }"></i></div><svg class="metric-sparkline memory-sparkline" viewBox="0 0 100 42" preserveAspectRatio="none" aria-hidden="true"><polyline :points="historyPolyline(memoryHistory)" /></svg><small>{{ containerMetrics ? `${formatMetricBytes(containerMetrics.memoryUsage)} / ${formatMetricBytes(containerMetrics.memoryLimit)}` : t('Waiting for data') }}</small></article></div>
              <div v-if="metricsError" class="metrics-inline-error" role="status"><span>{{ t(metricsError) }}</span><button v-if="metricsStatus === 'error'" class="text-button" @click="connectContainerStats(selectedContainer)">{{ t("Переподключиться") }}</button></div>
              <div v-if="containerMetrics" class="metrics-network-line"><span>{{ t('Network') }} ↓ {{ formatMetricBytes(containerMetrics.networkRxBytes) }}</span><span>{{ t('Network') }} ↑ {{ formatMetricBytes(containerMetrics.networkTxBytes) }}</span></div>
            </section>

            <section v-else-if="activeContainerPage === 'console'" class="panel tool-page">
              <div class="panel-heading"><div><h2>{{ t("Консоль контейнера") }}</h2><p>{{ terminalMode === 'shell' ? (terminalState === 'connected' ? `${t('Connected')} · ${terminalShell}` : terminalState === 'connecting' ? t('Connecting…') : t('Shell session is not connected')) : t('One-shot command') }}</p></div><div class="terminal-heading-actions"><button class="mode-button" :class="{ active: terminalMode === 'shell' }" @click="setTerminalMode('shell')">{{ t("Shell") }}</button><button class="mode-button" :class="{ active: terminalMode === 'command' }" @click="setTerminalMode('command')">{{ t("Команда") }}</button><select v-if="terminalMode === 'shell'" v-model="terminalShell" class="control" :aria-label="t('Shell')" :disabled="terminalState !== 'closed'"><option value="/bin/sh">{{ t("sh") }}</option><option value="/bin/bash">{{ t("bash") }}</option><option value="/bin/ash">{{ t("ash") }}</option></select></div></div>
              <template v-if="terminalMode === 'shell'"><div class="terminal-stage"><div ref="terminalElement" class="terminal-canvas" :aria-label="t('Interactive terminal')"></div><div v-if="!terminalMounted" class="terminal-placeholder">{{ t("Подключитесь к shell, чтобы начать работу.") }}</div></div><div class="terminal-connect"><button v-if="terminalState === 'closed'" class="button button-primary trail-item" @click="connectTerminal">{{ terminalMounted ? t('Reconnect') : t('Connect') }}</button><button v-else class="button button-secondary trail-item" @click="disconnectTerminal">{{ t("Отключиться") }}</button><label class="terminal-root-option terminal-root-inline"><input v-model="terminalRunAsRoot" type="checkbox" :disabled="terminalState !== 'closed'"><span>{{ t('Run shell as root') }}</span></label><span class="form-hint">{{ t("Работает для запущенного контейнера, в котором установлен shell.") }}</span></div></template><template v-else><label class="terminal-input-label"><span>{{ t("Команда выполняется через /bin/sh -lc") }}</span><textarea v-model="terminalCommand" class="terminal-input" rows="3" spellcheck="false" :placeholder="t('for example: id && pwd')"></textarea></label><label class="terminal-root-option"><input v-model="terminalRunAsRoot" type="checkbox"><span>{{ t('Run command as root') }}</span></label><div class="terminal-connect"><button class="button button-primary trail-item" :disabled="commandBusy || !terminalCommand.trim()" @click="runOneShotCommand">{{ commandBusy ? t('Working…') : t('Run') }}</button><span class="form-hint">{{ t("Лимит вывода — 1 МБ на поток; тайм-аут — 30 секунд.") }}</span></div><pre v-if="commandResult" class="terminal-output command-output">{{ commandResult.stdout }}{{ commandResult.stderr }}\n[{{ t('Exit code') }}: {{ commandResult.exitCode }}]{{ commandResult.truncated ? '\n' + t('output truncated') : '' }}</pre></template>
            </section>

            <section v-else-if="activeContainerPage === 'files'" class="panel tool-page container-files-page">
              <div class="panel-heading"><div><h2>{{ t("Файловая система") }}</h2><p>{{ t("Файлы контейнера, volumes и bind mounts") }}</p></div></div><div class="file-toolbar"><button class="button button-secondary trail-item" :disabled="filePath === '/' || fileLoading" @click="loadContainerFiles(parentFilePath)">{{ t("↑ Back") }}</button><code class="file-path">{{ filePath }}</code><select class="control mount-select" :aria-label="t('Точки монтирования')" @change="jumpToMount"><option value="">{{ t("Точки монтирования") }}</option><option v-for="mount in fileMounts" :key="readField(mount, 'Destination', 'destination')" :value="readField(mount, 'Destination', 'destination')">{{ readField(mount, 'Destination', 'destination') }} · {{ readField(mount, 'Type', 'type') || 'mount' }}</option></select><button class="button button-secondary trail-item" :disabled="fileLoading" @click="loadContainerFiles()">{{ t("Обновить") }}</button><label class="button button-secondary trail-item upload-button">{{ t("Загрузить") }}<input type="file" :disabled="fileBusy" @change="uploadContainerFile"></label></div>
              <form class="file-new-folder" @submit.prevent="createContainerFolder"><input v-model="newFolderName" class="control" :placeholder="t('Имя новой папки')"><button class="button button-secondary trail-item" :disabled="fileBusy">{{ t("Создать папку") }}</button></form><form class="file-new-folder" @submit.prevent="createContainerFile"><input v-model="createFileName" class="control" :placeholder="t('Имя нового файла')"><button class="button button-secondary trail-item" :disabled="fileBusy">{{ t("Создать файл") }}</button></form>
              <div class="file-list" aria-live="polite"><div v-if="fileLoading" class="empty-state">{{ t("Загрузка файлов…") }}</div><div v-else-if="!sortedFileEntries.length" class="empty-state">{{ t("Папка пуста.") }}</div><div v-for="entry in sortedFileEntries" :key="entry.path" class="file-row"><template v-if="renameTarget === entry.path"><input v-model="renameValue" class="control" @keyup.enter="saveFileRename"><button class="text-button" :disabled="fileBusy" @click="saveFileRename">{{ t("Сохранить") }}</button><button class="text-button" @click="renameTarget = ''">{{ t("Отмена") }}</button></template><template v-else-if="fileDeleteTarget === entry.path"><span class="file-name">{{ t("Удалить") }} <strong>{{ entry.name }}</strong>?</span><button class="text-button danger-text" :disabled="fileBusy" @click="deleteContainerFile">{{ t("Подтвердить") }}</button><button class="text-button" @click="fileDeleteTarget = ''">{{ t("Отмена") }}</button></template><template v-else><button class="file-entry-name" :class="{ 'file-directory': entry.isDir }" @click="openFileEntry(entry)"><span>{{ entry.isDir ? '▸' : entry.isLink ? '↗' : '·' }}</span>{{ entry.name }}</button><small>{{ entry.isDir ? t('Directory') : formatBytes(entry.size) }}</small><div class="row-actions"><button v-if="!entry.isLink && !entry.isDir" class="text-button" @click="downloadContainerFile(entry.path)">{{ t("Скачать") }}</button><button class="text-button" @click="beginFileRename(entry)">{{ t("Переименовать") }}</button><button class="text-button danger-text" @click="fileDeleteTarget = entry.path; renameTarget = ''">{{ t("Удалить") }}</button></div></template></div></div><p class="form-hint mount-warning">{{ t("Изменения затрагивают подключённые volumes и bind-mounted пути хоста.") }}</p>
            </section>

            <section v-else-if="activeContainerPage === 'network'" class="panel tool-page"><div class="panel-heading"><div><h2>{{ t("Сетевые подключения") }}</h2><p>{{ t("Подключите контейнер к сети или отключите его") }}</p></div><button class="button button-secondary trail-item" :disabled="networkBusy" @click="refreshActive">{{ t("Обновить") }}</button></div><div class="table-scroll"><table class="data-table" :aria-busy="resourceLoadingByKind.networks"><thead><tr><th>{{ t("Сеть") }}</th><th>{{ t("Драйвер") }}</th><th>{{ t("Подсети") }}</th><th>{{ t("Состояние") }}</th><th></th></tr></thead><SkeletonRows v-if="resourceLoadingByKind.networks && !loadedResources.networks" :columns="5" :rows="5" /><tbody v-else><tr v-for="network in networks" :key="readField(network, 'name', 'Name')"><td><strong>{{ readField(network, 'name', 'Name') }}</strong></td><td>{{ readField(network, 'driver', 'Driver') || 'bridge' }}</td><td class="mono">{{ networkSubnets(network) }}</td><td><span class="status-label" :class="selectedContainerHasNetwork(network) ? 'container-running' : 'container-exited'">{{ selectedContainerHasNetwork(network) ? t('Network connected') : t('Not connected') }}</span></td><td><button class="text-button" :class="{ 'danger-text': selectedContainerHasNetwork(network) }" :disabled="networkBusy" @click="toggleSelectedContainerNetwork(network)">{{ selectedContainerHasNetwork(network) ? t('Disconnect action') : t('Connect') }}</button></td></tr></tbody></table><div v-if="resourceLoadErrors.networks" class="load-error" role="alert"><span>{{ t(resourceLoadErrors.networks) }}</span><button class="text-button" @click="refreshResources('networks')">{{ t("Retry") }}</button></div><div v-else-if="!resourceLoadingByKind.networks && !networks.length" class="empty-state"><strong>{{ t("Сетей нет") }}</strong><span>{{ t("Create a network in the Networks section.") }}</span></div></div></section>

            <section v-else-if="activeContainerPage === 'logs'" class="panel tool-page"><div class="panel-heading"><div><h2>{{ t("Логи контейнера") }}</h2><p>{{ logState === 'connected' ? t('Stream active') : logState === 'connecting' ? t('Connecting to stream…') : t('Stream closed') }}</p></div><button class="button button-secondary trail-item" @click="logTarget && openLogs(logTarget)">{{ t("Переподключить") }}</button></div><div class="log-output page-log-output"><pre v-if="logs.length">{{ logs.join('') }}</pre><span v-else>{{ t("Ожидание вывода…") }}</span></div></section>

            <section v-else class="panel tool-page"><div class="panel-heading"><div><h2>{{ t("Инспекция контейнера") }}</h2><p>{{ t("Конфигурация, сети и точки монтирования") }}</p></div><button class="button button-secondary trail-item" :disabled="inspectLoading || !selectedContainer" @click="selectedContainer && loadContainerInspect(selectedContainer)">{{ t("Обновить") }}</button></div><div v-if="inspectLoading" class="empty-state">{{ t("Загрузка сведений…") }}</div><template v-else-if="inspectData"><div class="inspect-grid"><div><span>{{ t("Состояние") }}</span><strong>{{ t(String(readField(inspectState, 'Status', 'status') || '-')) }}</strong></div><div><span>{{ t("Образ") }}</span><strong>{{ readField(inspectConfig, 'Image', 'image') || containerImage(selectedContainer) }}</strong></div><div><span>{{ t("Создан") }}</span><strong>{{ readField(inspectData, 'Created', 'created') || '-' }}</strong></div><div><span>{{ t("Рабочая директория") }}</span><strong>{{ readField(inspectConfig, 'WorkingDir', 'workingDir') || '/' }}</strong></div></div><div class="inspect-block"><small>{{ t("Команда") }}</small><code>{{ inspectCommand }}</code></div><div class="inspect-block"><small>{{ t("Сети") }}</small><div v-for="networkEntry in inspectNetworkEntries" :key="networkEntry[0]"><code>{{ networkEntry[0] }}</code><span>{{ readField(networkEntry[1], 'IPAddress', 'ipAddress') || '-' }}</span></div><span v-if="!inspectNetworkEntries.length" class="form-hint">{{ t("Нет подключённых сетей") }}</span></div><div class="inspect-block"><small>{{ t("Mount points · host paths") }}</small><div v-for="mount in inspectMounts" :key="readField(mount, 'Destination', 'destination')"><code>{{ readField(mount, 'Source', 'source') || '-' }} → {{ readField(mount, 'Destination', 'destination') || '-' }}</code><span>{{ readField(mount, 'RW', 'rw') ? t('read/write') : t('read-only') }}</span></div><span v-if="!inspectMounts.length" class="form-hint">{{ t("Нет монтирований") }}</span></div>
              <section class="env-editor" aria-labelledby="env-editor-title">
                <div class="env-editor-heading"><div><h3 id="env-editor-title">{{ t("Переменные окружения") }}</h3><p>{{ pluralLabel(envKeys.length, 'variable', 'variables', 'переменная', 'переменные', 'переменных') }} · {{ t('Changes are applied by recreating the container') }}</p></div><button class="text-button" type="button" @click="envRevealValues = !envRevealValues">{{ envRevealValues ? t('Hide values') : t('Show values') }}</button></div>
                <div v-if="envKeys.length" class="env-list"><div v-for="key in envKeys" :key="key" class="env-row"><code class="env-key">{{ key }}</code><input v-model="envDraft[key]" class="control env-value" :type="envRevealValues ? 'text' : 'password'" autocomplete="off" spellcheck="false" :aria-label="`Значение ${key}`"><button class="text-button danger-text" type="button" :disabled="envBusy" @click="removeEnvVariable(key)">{{ t("Удалить") }}</button></div></div><p v-else class="form-hint">{{ t("Переменные не заданы.") }}</p>
                <form class="env-add-row" @submit.prevent="addEnvVariable"><input v-model="envNewKey" class="control" :placeholder="t('ENV_VARIABLE')" :aria-label="t('New variable name')"><input v-model="envNewValue" class="control" :type="envRevealValues ? 'text' : 'password'" :placeholder="t('Value')" :aria-label="t('New variable value')" autocomplete="off"><button class="button button-secondary trail-item" :disabled="envBusy">{{ t("Добавить") }}</button></form>
                <div class="env-editor-actions"><button class="button button-secondary trail-item" type="button" :disabled="!envIsDirty || envBusy" @click="reviewEnvChanges">{{ t("Проверить изменения") }}</button><button v-if="envBackup" class="button button-danger trail-item" type="button" :disabled="envRollbackBusy || envBackup.available === false" @click="rollbackEnvChanges">{{ envRollbackBusy ? t('Rollback…') : t('Rollback latest change') }}</button></div>
                <div v-if="envBackup" class="env-backup-note" role="status"><span>{{ t("Снимок перед изменением:") }} <code>{{ envBackup.backupImage }}</code></span><small>{{ envBackup.available === false ? t('Previous container not found; only the saved image is available.') : t('Previous container saved for rollback.') }}</small></div>
                <div v-if="envReviewOpen" class="env-review" role="region" :aria-label="t('Preview Env changes')"><div class="env-review-title"><div><strong>{{ t("Предварительный diff") }}</strong><span>{{ pluralLabel(envDiff.length, 'change', 'changes', 'изменение', 'изменения', 'изменений') }}. {{ t('The container will be stopped and recreated.') }}</span></div><span class="status-label">{{ t("Подтверждение требуется") }}</span></div><div class="env-diff-list"><div v-for="change in envDiff" :key="change.key" class="env-diff-row"><span class="env-diff-kind" :class="`diff-${change.kind}`">{{ change.kind === 'added' ? t('Added') : change.kind === 'removed' ? t('Removed') : t('Changed') }}</span><code>{{ change.key }}</code><div class="env-diff-values"><span v-if="change.kind !== 'added'">{{ envRevealValues ? (change.oldValue || '∅') : '••••••' }}</span><span v-if="change.kind === 'changed'">→</span><strong v-if="change.kind !== 'removed'">{{ envRevealValues ? (change.newValue || '∅') : '••••••' }}</strong></div></div></div><p class="form-hint">{{ t("Перед пересозданием ServLab создаст Podman commit-снимок writable layer. Будут сохранены команда запуска, mounts, порты, сети и основные параметры контейнера. Предыдущее состояние останется доступно для отката. Контейнеры в Pod, auto-remove, с закреплёнными IP/MAC или неподдерживаемыми host devices/ID mappings/block-I/O limits будут отклонены без пересоздания.") }}</p><div class="env-editor-actions"><button class="button button-secondary trail-item" type="button" @click="envReviewOpen = false">{{ t("Вернуться к редактированию") }}</button><button class="button button-primary trail-item" type="button" :disabled="envBusy" @click="applyEnvChanges">{{ envBusy ? t('Save and recreate…') : t('Confirm and apply') }}</button></div></div>
              </section></template><form class="form-stack inspect-rename" @submit.prevent="saveContainerName"><label class="field"><span>{{ t("Новое имя контейнера") }}</span><input v-model="renameContainerName" required maxlength="128"></label><button class="button button-secondary trail-item" :disabled="renameContainerBusy">{{ renameContainerBusy ? t('Saving…') : t('Rename') }}</button></form></section>
          </template>
        </template>

        <template v-else-if="activeTab === 'overview'">
          <section class="metric-grid" :aria-label="t('Container summary')">
            <article class="metric"><span>{{ t("Total containers") }}</span><strong>{{ containers.length }}</strong></article>
            <article class="metric"><span>{{ t("Running") }}</span><strong>{{ runningCount }}</strong></article>
            <article class="metric"><span>{{ t("Stopped") }}</span><strong>{{ stoppedCount }}</strong></article>
            <article class="metric"><span>{{ t("Engine") }}</span><strong class="metric-status">{{ connection === 'online' ? t('Online') : connection === 'loading' ? t('Checking') : t('Offline') }}</strong></article>
          </section>
          <section class="panel">
            <div class="panel-heading"><div><h2>{{ t("Containers") }}</h2><p>{{ pluralLabel(containers.length, 'container available in Podman', 'containers available in Podman', 'контейнер доступен в Podman', 'контейнера доступны в Podman', 'контейнеров доступно в Podman') }}</p></div><button class="text-button" @click="selectTab('containers')">{{ t("View all") }}</button></div>
            <div v-if="loading || containers.length" class="table-scroll">
              <table class="data-table" :aria-busy="loading && !containersLoaded"><thead><tr><th>{{ t("Name") }}</th><th>{{ t("Image") }}</th><th>{{ t("Status") }}</th><th>{{ t("Ports") }}</th><th>{{ t("Actions") }}</th></tr></thead>
                <SkeletonRows v-if="loading && !containersLoaded" :columns="5" :rows="6" /><tbody v-else><tr v-for="item in containers.slice(0, 6)" :key="containerId(item)">
                  <td><button class="container-name-link" @click="openContainerPage(item)"><strong>{{ containerName(item) }}</strong><small class="sub-value">{{ containerId(item).slice(0, 12) }}</small></button></td>
                  <td class="mono">{{ containerImage(item) }}</td>
                  <td><span class="status-label" :class="`container-${containerState(item)}`">{{ containerStatus(item) }}</span></td>
                  <td class="mono">{{ portList(item) }}</td>
                  <td class="row-actions"><button class="button button-secondary trail-item button-compact" @click="openContainerPage(item)">{{ t("Управлять →") }}</button></td>
                </tr></tbody>
              </table>
            </div>
            <div v-if="containerLoadError" class="load-error" role="alert"><span>{{ t(containerLoadError) }}</span><button class="text-button" @click="refreshActive()">{{ t("Retry") }}</button></div>
            <div v-else-if="!loading && containersLoaded" class="empty-state"><strong>{{ t("No containers") }}</strong><span>{{ t("Create a container to get started.") }}</span><button class="button button-secondary trail-item" @click="createOpen = true">{{ t("Create container") }}</button></div>
          </section>
          <section class="resource-counts" :aria-label="t('Resource counts')"><div><span>{{ t("Images") }}</span><strong>{{ images.length }}</strong></div><div><span>{{ t("Volumes") }}</span><strong>{{ volumes.length }}</strong></div><div><span>{{ t("Networks") }}</span><strong>{{ networks.length }}</strong></div></section>
        </template>

        <section v-else-if="activeTab === 'containers'" class="panel">
          <div class="panel-heading"><div><h2>{{ t("All containers") }}</h2><p>{{ t('Showing') }} {{ filteredContainers.length }} {{ t('of') }} {{ containers.length }}</p></div><div class="table-tools"><input v-model="query" class="control search-input" type="search" :placeholder="t('Search containers')" :aria-label="t('Search containers')"><select v-model="statusFilter" class="control" :aria-label="t('Filter containers')"><option value="all">{{ t("All states") }}</option><option value="running">{{ t("Running") }}</option><option value="stopped">{{ t("Stopped") }}</option></select></div></div>
          <div class="table-scroll"><table class="data-table" :aria-busy="loading && !containersLoaded"><thead><tr><th :aria-sort="containerSortKey === 'name' ? (containerSortDescending ? 'descending' : 'ascending') : 'none'"><button class="table-sort" @click="toggleContainerSort('name')">{{ t("Name") }} <span>{{ containerSortKey === 'name' ? (containerSortDescending ? '↓' : '↑') : '↕' }}</span></button></th><th :aria-sort="containerSortKey === 'image' ? (containerSortDescending ? 'descending' : 'ascending') : 'none'"><button class="table-sort" @click="toggleContainerSort('image')">{{ t("Image") }} <span>{{ containerSortKey === 'image' ? (containerSortDescending ? '↓' : '↑') : '↕' }}</span></button></th><th :aria-sort="containerSortKey === 'state' ? (containerSortDescending ? 'descending' : 'ascending') : 'none'"><button class="table-sort" @click="toggleContainerSort('state')">{{ t("Status") }} <span>{{ containerSortKey === 'state' ? (containerSortDescending ? '↓' : '↑') : '↕' }}</span></button></th><th>{{ t("Ports") }}</th><th :aria-sort="containerSortKey === 'created' ? (containerSortDescending ? 'descending' : 'ascending') : 'none'"><button class="table-sort" @click="toggleContainerSort('created')">{{ t("Created") }} <span>{{ containerSortKey === 'created' ? (containerSortDescending ? '↓' : '↑') : '↕' }}</span></button></th><th>{{ t("Actions") }}</th></tr></thead>
            <SkeletonRows v-if="loading && !containersLoaded" :columns="6" :rows="7" /><tbody v-else><tr v-for="item in filteredContainers" :key="containerId(item)">
              <td><button class="container-name-link" @click="openContainerPage(item)"><strong>{{ containerName(item) }}</strong><small class="sub-value">{{ containerId(item).slice(0, 12) }}</small></button></td>
              <td class="mono">{{ containerImage(item) }}</td><td><span class="status-label" :class="`container-${containerState(item)}`">{{ containerStatus(item) }}</span></td><td class="mono">{{ portList(item) }}</td><td>{{ createdAt(item) }}</td>
              <td class="row-actions"><button class="button button-secondary trail-item button-compact" @click="openContainerPage(item)">{{ t("Управлять →") }}</button></td>
            </tr></tbody></table>
            <div v-if="containerLoadError" class="load-error" role="alert"><span>{{ t(containerLoadError) }}</span><button class="text-button" @click="refreshActive()">{{ t("Retry") }}</button></div>
            <div v-else-if="!loading && !filteredContainers.length" class="empty-state"><strong>{{ query ? t('No matching containers') : t('No containers') }}</strong><span>{{ query ? t('Try a different search.') : t('Create a container to get started.') }}</span><button v-if="!query" class="button button-secondary trail-item" @click="createOpen = true">{{ t("Create container") }}</button></div>
          </div>
        </section>

        <section v-else-if="activeTab === 'images'" class="panel">
          <div class="panel-heading"><div><h2>{{ t("Images") }}</h2><p>{{ pluralLabel(images.length, 'local image', 'local images', 'локальный образ', 'локальных образа', 'локальных образов') }}</p></div></div>
          <div class="table-scroll"><table class="data-table" :aria-busy="resourceLoadingByKind.images && !loadedResources.images"><thead><tr><th>{{ t("Image") }}</th><th>{{ t("ID") }}</th><th>{{ t("Size") }}</th><th>{{ t("Containers") }}</th><th>{{ t("Created") }}</th><th></th></tr></thead><SkeletonRows v-if="resourceLoadingByKind.images && !loadedResources.images" :columns="6" :rows="5" /><tbody v-else>
            <tr v-for="image in images" :key="readField(image, 'Id', 'ID', 'id')"><td><strong>{{ imageName(image) }}</strong></td><td class="mono">{{ String(readField(image, 'Id', 'ID', 'id') || '').slice(0, 12) }}</td><td>{{ formatBytes(readField(image, 'Size', 'size')) }}</td><td>{{ readField(image, 'Containers', 'containers') ?? 0 }}</td><td>{{ readField(image, 'Created', 'created') ? formatDate(Number(readField(image, 'Created', 'created')) * 1000) : '-' }}</td><td><button class="text-button danger-text" :disabled="!!resourceBusy" @click="removeResource('images', image)">{{ t("Remove") }}</button></td></tr>
          </tbody></table><div v-if="resourceLoadErrors.images" class="load-error" role="alert"><span>{{ t(resourceLoadErrors.images) }}</span><button class="text-button" @click="refreshResources('images')">{{ t("Retry") }}</button></div><div v-else-if="!resourceLoadingByKind.images && !images.length" class="empty-state"><strong>{{ t("No images") }}</strong><span>{{ t("Pull an image from a registry.") }}</span><button class="button button-secondary trail-item" @click="openResourceModal('image')">{{ t("Pull image") }}</button></div></div>
        </section>

        <section v-else-if="activeTab === 'registry'" class="registry-page">
          <section class="panel registry-panel">
            <div class="panel-heading"><div><h2>{{ t("Image registries") }}</h2><p>{{ t("Find public images, inspect available tags, and pull into Podman.") }}</p></div></div>
            <div class="registry-provider-switch" role="tablist" :aria-label="t('Image registry')">
              <button type="button" role="tab" :aria-selected="registryProvider === 'dockerhub'" class="mode-button" :class="{ active: registryProvider === 'dockerhub' }" @click="registryProvider = 'dockerhub'">{{ t("Docker Hub") }}</button>
              <button type="button" role="tab" :aria-selected="registryProvider === 'ghcr'" class="mode-button" :class="{ active: registryProvider === 'ghcr' }" @click="registryProvider = 'ghcr'">{{ t("GitHub Container Registry") }}</button>
            </div>
            <div v-if="registryProvider === 'dockerhub'" class="registry-content">
              <form class="registry-search-form" @submit.prevent="searchRegistryDockerHub(false)"><input v-model="registryHubQuery" class="control" type="search" :placeholder="t('Search Docker Hub images, e.g. nginx or postgres')" :aria-label="t('Search Docker Hub')"><button class="button button-primary trail-item" :disabled="registryHubLoading">{{ registryHubLoading ? t('Searching…') : t('Search images') }}</button></form>
              <div v-if="registryHubError" class="load-error" role="alert">{{ t(registryHubError) }}</div>
              <div v-else-if="registryHubLoading && !registryHubResults.length" class="empty-state">{{ t("Searching Docker Hub…") }}</div>
              <div v-if="registryHubResults.length" class="registry-results" aria-live="polite"><div class="hub-results-summary">{{ formatCount(registryHubCount) }} results · {{ registryHubResults.length }} shown</div>
                <article v-for="result in registryHubResults" :key="result.image" class="hub-result"><div class="hub-result-main"><div class="hub-result-title"><strong>{{ result.repository }}</strong><span v-if="result.official" class="hub-badge hub-badge-official">{{ t("Official") }}</span><span v-else-if="result.automated" class="hub-badge">{{ t("Automated") }}</span></div><p>{{ result.description || t('No description provided.') }}</p><div class="hub-result-meta"><span>★ {{ formatCount(result.stars) }}</span><span>↓ {{ formatCount(result.pulls) }} {{ t('pulls') }}</span><a :href="result.url" target="_blank" rel="noopener noreferrer">{{ t("Docker Hub ↗") }}</a></div></div><button type="button" class="button button-secondary trail-item" @click="pullRegistryImage(`${result.image}:latest`)">{{ t("Pull latest") }}</button></article>
                <button v-if="registryHubHasNext" type="button" class="button button-secondary trail-item hub-more" :disabled="registryHubLoading" @click="searchRegistryDockerHub(true)">{{ registryHubLoading ? t('Loading…') : t('Load more results') }}</button>
              </div>
              <div v-else-if="!registryHubError && !registryHubLoading" class="empty-state">{{ t("Search public Docker Hub repositories to browse images.") }}</div>
            </div>
            <div v-else class="registry-content">
              <form class="registry-search-form ghcr-search-form" @submit.prevent="listGHCRPackages(false)"><label class="field"><span>{{ t("GitHub user or organization") }}</span><input v-model="ghcrOwner" class="control" :placeholder="t('e.g. cli or your-org')" autocomplete="off"></label><label class="field"><span>{{ t("Namespace type") }}</span><select v-model="ghcrScope" class="control"><option value="user">{{ t("User") }}</option><option value="org">{{ t("Organization") }}</option></select></label><button class="button button-primary trail-item" :disabled="ghcrPackagesLoading">{{ ghcrPackagesLoading ? t('Loading…') : t('Browse public images') }}</button></form>
              <p class="form-hint registry-note">{{ t("GitHub Container Registry has no global image search. Browse public packages for a GitHub user or organization. Private packages are not included.") }}</p>
              <div v-if="ghcrPackagesError" class="load-error" role="alert">{{ t(ghcrPackagesError) }}</div>
              <div v-else-if="ghcrPackagesLoading && !ghcrPackages.length" class="empty-state">{{ t("Loading public GitHub packages…") }}</div>
              <div v-if="ghcrPackages.length" class="registry-results" aria-live="polite"><div class="hub-results-summary">{{ pluralLabel(ghcrPackages.length, 'public package', 'public packages', 'публичный пакет', 'публичных пакета', 'публичных пакетов') }} · {{ ghcrOwner }}</div>
                <article v-for="packageItem in ghcrPackages" :key="packageItem.image" class="ghcr-package-card"><div class="ghcr-package-head"><div class="hub-result-main"><div class="hub-result-title"><strong>{{ packageItem.image }}</strong><span class="hub-badge hub-badge-official">{{ t("Public") }}</span></div><p>{{ pluralLabel(packageItem.versionCount, 'version', 'versions', 'версия', 'версии', 'версий') }} · {{ t('updated') }} {{ packageItem.updatedAt ? formatDate(packageItem.updatedAt) : t('date unavailable') }}</p><div class="hub-result-meta"><a v-if="packageItem.url" :href="packageItem.url" target="_blank" rel="noopener noreferrer">{{ t("GitHub package ↗") }}</a></div></div><button type="button" class="button button-secondary trail-item" :disabled="ghcrTagsLoading" @click="listGHCRTags(packageItem)">{{ ghcrTagsFor === `${packageItem.owner}/${packageItem.name}` ? t('Reload tags') : t('Browse tags') }}</button></div>
                  <div v-if="ghcrTagsFor === `${packageItem.owner}/${packageItem.name}`" class="ghcr-tags-area"><div v-if="ghcrTagsError" class="load-error" role="alert">{{ t(ghcrTagsError) }}</div><div v-else-if="ghcrTagsLoading && !ghcrTags.length" class="form-hint">{{ t("Loading image tags…") }}</div><div v-else-if="!ghcrTags.length" class="form-hint">{{ t("No versions were returned for this package.") }}</div><div v-for="version in ghcrTags" :key="version.id" class="ghcr-version-row"><div><code>{{ version.digest }}</code><small>{{ version.createdAt ? formatDate(version.createdAt) : '' }}</small></div><div class="ghcr-tag-list"><button v-for="tag in version.tags" :key="`${version.id}-${tag}`" type="button" class="ghcr-tag-button" @click="pullRegistryImage(ghcrImageTag(packageItem, tag))">{{ tag }} <span>{{ t("Pull") }}</span></button><span v-if="!version.tags?.length" class="form-hint">{{ t("Untagged/digest-only version") }}</span></div></div><button v-if="ghcrTagsHasNext" type="button" class="button button-secondary trail-item hub-more" :disabled="ghcrTagsLoading" @click="listGHCRTags(packageItem, true)">{{ ghcrTagsLoading ? t('Loading…') : t('Load more versions') }}</button></div>
                </article>
                <button v-if="ghcrHasNext" type="button" class="button button-secondary trail-item hub-more" :disabled="ghcrPackagesLoading" @click="listGHCRPackages(true)">{{ ghcrPackagesLoading ? t('Loading…') : t('Load more packages') }}</button>
              </div>
              <div v-else-if="!ghcrPackagesError && !ghcrPackagesLoading" class="empty-state">{{ t("Enter a GitHub username or organization to browse public GHCR images.") }}</div>
            </div>
          </section>
        </section>

        <section v-else-if="activeTab === 'volumes'" class="panel">
          <div class="panel-heading"><div><h2>{{ t("Volumes") }}</h2><p>{{ pluralLabel(volumes.length, 'local volume', 'local volumes', 'локальный том', 'локальных тома', 'локальных томов') }}</p></div></div>
          <div class="table-scroll"><table class="data-table" :aria-busy="resourceLoadingByKind.volumes && !loadedResources.volumes"><thead><tr><th>{{ t("Name") }}</th><th>{{ t("Driver") }}</th><th>{{ t("Mount point") }}</th><th>{{ t("Created") }}</th><th></th></tr></thead><SkeletonRows v-if="resourceLoadingByKind.volumes && !loadedResources.volumes" :columns="5" :rows="5" /><tbody v-else>
            <tr v-for="volume in volumes" :key="readField(volume, 'Name', 'name')"><td><strong>{{ readField(volume, 'Name', 'name') }}</strong></td><td>{{ readField(volume, 'Driver', 'driver') || t('local') }}</td><td class="mono">{{ readField(volume, 'Mountpoint', 'mountpoint') || '-' }}</td><td>{{ readField(volume, 'CreatedAt', 'createdAt') ? formatDate(readField(volume, 'CreatedAt', 'createdAt')) : '-' }}</td><td><button class="text-button danger-text" :disabled="!!resourceBusy" @click="removeResource('volumes', volume)">{{ t("Remove") }}</button></td></tr>
          </tbody></table><div v-if="resourceLoadErrors.volumes" class="load-error" role="alert"><span>{{ t(resourceLoadErrors.volumes) }}</span><button class="text-button" @click="refreshResources('volumes')">{{ t("Retry") }}</button></div><div v-else-if="!resourceLoadingByKind.volumes && !volumes.length" class="empty-state"><strong>{{ t("No volumes") }}</strong><span>{{ t("Create persistent storage for containers.") }}</span><button class="button button-secondary trail-item" @click="openResourceModal('volume')">{{ t("New volume") }}</button></div></div>
        </section>

        <section v-else-if="activeTab === 'networks'" class="panel">
          <div class="panel-heading"><div><h2>{{ t("Networks") }}</h2><p>{{ pluralLabel(networks.length, 'network', 'networks', 'сеть', 'сети', 'сетей') }}</p></div></div>
          <div class="table-scroll"><table class="data-table" :aria-busy="resourceLoadingByKind.networks && !loadedResources.networks"><thead><tr><th>{{ t("Name") }}</th><th>{{ t("ID") }}</th><th>{{ t("Driver") }}</th><th>{{ t("Subnets") }}</th><th>{{ t("Created") }}</th><th></th></tr></thead><SkeletonRows v-if="resourceLoadingByKind.networks && !loadedResources.networks" :columns="6" :rows="5" /><tbody v-else>
            <tr v-for="network in networks" :key="readField(network, 'id', 'ID', 'name')"><td><strong>{{ readField(network, 'name', 'Name') }}</strong></td><td class="mono">{{ String(readField(network, 'id', 'ID') || '').slice(0, 12) }}</td><td>{{ readField(network, 'driver', 'Driver') || 'bridge' }}</td><td class="mono">{{ networkSubnets(network) }}</td><td>{{ readField(network, 'created', 'Created') ? formatDate(readField(network, 'created', 'Created')) : '-' }}</td><td class="row-actions"><button class="text-button" @click="openNetworkConnections(network)">{{ t("Connections") }}</button><button class="text-button danger-text" :disabled="!!resourceBusy" @click="removeResource('networks', network)">{{ t("Remove") }}</button></td></tr>
          </tbody></table><div v-if="resourceLoadErrors.networks" class="load-error" role="alert"><span>{{ t(resourceLoadErrors.networks) }}</span><button class="text-button" @click="refreshResources('networks')">{{ t("Retry") }}</button></div><div v-else-if="!resourceLoadingByKind.networks && !networks.length" class="empty-state"><strong>{{ t("No custom networks") }}</strong><span>{{ t("Create an isolated network for workloads.") }}</span><button class="button button-secondary trail-item" @click="openResourceModal('network')">{{ t("New network") }}</button></div></div>
        </section>

        <section v-else class="settings-grid">
          <article class="panel settings-panel"><div class="panel-heading"><div><h2>{{ t("Connection") }}</h2><p>{{ t("Podman API credentials") }}</p></div><span class="status-label" :class="`state-${connection}`">{{ connection === 'online' ? t('Connected') : connection === 'loading' ? t('Checking') : t('Disconnected') }}</span></div>
            <div class="setting-row"><div><strong>{{ t("Bearer token") }}</strong><span>{{ token ? 'Stored in this browser' : 'Not configured' }}</span></div><button class="button button-secondary trail-item" @click="tokenOpen = true">{{ token ? 'Change token' : 'Add token' }}</button></div>
            <div class="setting-row"><div><strong>{{ t("API endpoint") }}</strong><span class="mono">{{ apiBase || 'Same origin /api' }}</span></div></div>
            <div class="setting-row"><div><strong>{{ t("Refresh interval") }}</strong><span>{{ t("15 seconds") }}</span></div></div>
          </article>
          <article class="panel settings-panel"><div class="panel-heading"><div><h2>{{ t("Instance") }}</h2><p>{{ t("Application details") }}</p></div></div>
            <div class="setting-row"><div><strong>{{ t("Project name") }}</strong><span>{{ projectName }}</span></div></div>
            <div class="setting-row"><div><strong>{{ t("Version") }}</strong><span>v{{ displayVersion }}</span></div></div>
            <div class="setting-row"><div><strong>{{ t("Storage") }}</strong><span>{{ t("Private SQLite database") }}</span></div></div>
          </article>
        </section>

        <footer class="page-footer"><span>{{ projectName }} <span>v{{ displayVersion }}</span></span><a href="http://wiki.servlab.pro/CONTAINERED" target="_blank" rel="noopener noreferrer">{{ t("Documentation") }}</a></footer>
      </div>
    </main>

    <Transition name="fade"><div v-if="createOpen || resourceModal || tokenOpen || pendingRemoval || networkOpen" class="modal-backdrop" @click.self="createOpen = false; resourceModal = null; tokenOpen = false; pendingRemoval = null; closeLogs(); closeTerminal(); filesOpen = false; networkOpen = false; inspectOpen = false"></div></Transition>
    <Transition name="modal"><section v-if="createOpen" class="modal" role="dialog" aria-modal="true" aria-labelledby="create-title">
      <div class="modal-heading"><div><small>{{ t("CONTAINERS") }}</small><h2 id="create-title">{{ t("Create container") }}</h2></div><button class="close-button" :aria-label="t('Close')" @click="createOpen = false">×</button></div>
      <form class="form-stack" @submit.prevent="createContainer">
        <label class="field"><span>{{ t("Image") }}</span><input v-model="createForm.image" required :placeholder="t('docker.io/library/nginx:latest')"></label>
        <label class="field"><span>{{ t("Name") }}</span><input v-model="createForm.name" :placeholder="t('my-container')"></label>
        <label class="field"><span>{{ t("Port mappings") }}</span><input v-model="createForm.ports" :placeholder="t('8080:80/tcp, 8443:443/tcp')"></label>
        <div class="form-row"><label class="field"><span>{{ t("Memory, MB") }}</span><input v-model="createForm.memoryMb" type="number" min="1" :placeholder="t('512')"></label><label class="field"><span>{{ t("CPU cores") }}</span><input v-model="createForm.cpuCores" type="number" min="0.1" step="0.1" :placeholder="t('1')"></label></div>
        <div class="modal-actions"><button type="button" class="button button-secondary trail-item" @click="createOpen = false">{{ t("Cancel") }}</button><button type="submit" class="button button-primary trail-item">{{ t("Create") }}</button></div>
      </form>
    </section></Transition>

    <Transition name="modal"><section v-if="resourceModal" class="modal" role="dialog" aria-modal="true" aria-labelledby="resource-title">
      <div class="modal-heading"><div><small>{{ resourceModal === 'image' ? t('IMAGES') : t('PODMAN') }}</small><h2 id="resource-title">{{ resourceModal === 'image' ? t('Pull image') : resourceModal === 'volume' ? t('New volume') : t('New network') }}</h2></div><button class="close-button" :aria-label="t('Close')" @click="resourceModal = null">×</button></div>
      <form class="form-stack" @submit.prevent="createResource">
        <template v-if="resourceModal === 'image'">
          <section class="hub-search" :aria-label="t('Search Docker Hub')"><p class="form-hint">{{ t("Search public Docker Hub repositories, then choose an image or enter any registry reference manually.") }}</p><div class="hub-search-form"><input v-model="hubQuery" class="control" type="search" :placeholder="t('nginx, postgres, redis…')" :aria-label="t('Search Docker Hub')" @keyup.enter.prevent="searchDockerHub(false)"><button type="button" class="button button-secondary trail-item" :disabled="hubSearchLoading" @click="searchDockerHub(false)">{{ hubSearchLoading ? t('Searching…') : t('Search') }}</button></div><div v-if="hubSearchError" class="load-error" role="alert">{{ hubSearchError }}</div><div v-else-if="hubSearchLoading && !hubResults.length" class="empty-state">{{ t("Searching Docker Hub…") }}</div><div v-if="hubResults.length" class="hub-results" aria-live="polite"><div class="hub-results-summary">Найдено {{ formatCount(hubCount) }} · показано {{ hubResults.length }}</div><article v-for="result in hubResults" :key="result.image" class="hub-result"><div class="hub-result-main"><div class="hub-result-title"><strong>{{ result.repository }}</strong><span v-if="result.official" class="hub-badge hub-badge-official">{{ t("Official") }}</span><span v-else-if="result.automated" class="hub-badge">{{ t("Automated") }}</span></div><p>{{ result.description || t('No description provided.') }}</p><div class="hub-result-meta"><span>★ {{ formatCount(result.stars) }}</span><span>↓ {{ formatCount(result.pulls) }} {{ t('pulls') }}</span><a :href="result.url" target="_blank" rel="noopener noreferrer">{{ t("Docker Hub ↗") }}</a></div></div><button type="button" class="button button-secondary trail-item" @click="chooseDockerHubImage(result)">{{ t("Выбрать") }}</button></article><button v-if="hubHasNext" type="button" class="button button-secondary trail-item hub-more" :disabled="hubSearchLoading" @click="searchDockerHub(true)">{{ hubSearchLoading ? t('Loading…') : t('Load more results') }}</button></div></section>
          <label class="field"><span>{{ t("Image reference and tag") }}</span><input v-model="resourceName" required :placeholder="t('docker.io/library/nginx:latest')" spellcheck="false"></label><p class="form-hint">{{ t("The selected image uses the :latest tag. Edit the tag or enter an image from another registry.") }}</p>
        </template>
        <label v-else class="field"><span>{{ t("Имя") }}</span><input v-model="resourceName" required :placeholder="resourceModal === 'volume' ? 'app-data' : 'app-network'"></label>
        <template v-if="resourceModal === 'network'"><label class="field"><span>{{ t("Driver") }}</span><select v-model="networkForm.driver" class="control"><option value="bridge">{{ t("bridge") }}</option><option value="macvlan">{{ t("macvlan") }}</option><option value="ipvlan">{{ t("ipvlan") }}</option></select></label><div class="form-row"><label class="field"><span>{{ t("Subnet CIDR · optional") }}</span><input v-model="networkForm.subnet" :placeholder="t('10.89.0.0/24')"></label><label class="field"><span>{{ t("Gateway · optional") }}</span><input v-model="networkForm.gateway" :placeholder="t('10.89.0.1')"></label></div><div class="network-options"><label><input v-model="networkForm.internal" type="checkbox"><span>{{ t("Internal") }}</span></label><label><input v-model="networkForm.ipv6Enabled" type="checkbox"><span>{{ t("IPv6") }}</span></label><label><input v-model="networkForm.dnsEnabled" type="checkbox"><span>{{ t("DNS") }}</span></label></div></template>
        <div class="modal-actions"><button type="button" class="button button-secondary trail-item" @click="resourceModal = null">{{ t("Cancel") }}</button><button type="submit" class="button button-primary trail-item" :disabled="!!resourceBusy">{{ resourceBusy ? t('Working…') : resourceModal === 'image' ? t('Pull') : t('Create') }}</button></div></form>
    </section></Transition>

    <Transition name="modal"><section v-if="tokenOpen" class="modal" role="dialog" aria-modal="true" aria-labelledby="token-title">
      <div class="modal-heading"><div><small>{{ t("SETTINGS") }}</small><h2 id="token-title">{{ t("API token") }}</h2></div><button class="close-button" :aria-label="t('Close')" @click="tokenOpen = false">×</button></div>
      <form class="form-stack" @submit.prevent="saveToken"><label class="field"><span>{{ t("Bearer token") }}</span><input v-model="token" type="password" autocomplete="off" :placeholder="t('Paste token')"></label><p class="form-hint">{{ t("Stored in this browser. Requests use the same origin.") }}</p><div class="modal-actions"><button type="button" class="button button-secondary trail-item" @click="tokenOpen = false">{{ t("Cancel") }}</button><button type="submit" class="button button-primary trail-item">{{ t("Save") }}</button></div></form>
    </section></Transition>

    <Transition name="modal"><section v-if="logsOpen && activeTab !== 'container'" class="modal logs-modal" role="dialog" aria-modal="true" aria-labelledby="logs-title">
      <div class="modal-heading"><div><small>{{ t("CONTAINER LOGS") }}</small><h2 id="logs-title">{{ logTarget ? containerName(logTarget) : t('Logs') }}</h2><p class="form-hint">{{ logState === 'connected' ? t('Streaming') : logState === 'connecting' ? t('Connecting') : t('Disconnected') }}</p></div><button class="close-button" :aria-label="t('Close')" @click="closeLogs">×</button></div>
      <div class="log-output"><pre v-if="logs.length">{{ logs.join('') }}</pre><span v-else>{{ t("Waiting for output") }}</span></div><div class="modal-actions"><button class="button button-secondary trail-item" @click="closeLogs">{{ t("Close") }}</button></div>
    </section></Transition>

    <Transition name="modal"><section v-if="pendingRemoval" class="modal remove-modal" role="dialog" aria-modal="true" aria-labelledby="remove-title">
      <div class="modal-heading"><div><small>{{ t("CONFIRM ACTION") }}</small><h2 id="remove-title">{{ pendingRemoval.kind === 'containers' ? t('Delete container?') : t('Delete resource?') }}</h2></div><button class="close-button" :aria-label="t('Закрыть')" @click="pendingRemoval = null">×</button></div>
      <div class="remove-content"><strong>{{ pendingRemoval.display }}</strong><p>{{ pendingRemoval.kind === 'containers' ? t('The container will be removed without force; Podman volumes are preserved.') : t('This action cannot be undone.') }}</p></div>
      <div class="modal-actions"><button class="button button-secondary trail-item" :disabled="!!resourceBusy" @click="pendingRemoval = null">{{ t("Отмена") }}</button><button class="button button-danger trail-item" :disabled="!!resourceBusy" @click="confirmResourceRemoval">{{ resourceBusy ? t('Deleting…') : t('Delete') }}</button></div>
    </section></Transition>
    <Transition name="modal"><section v-if="filesOpen" class="modal files-modal" role="dialog" aria-modal="true" aria-labelledby="files-title">
      <div class="modal-heading"><div><small>{{ t("CONTAINER FILESYSTEM · VOLUMES · BIND MOUNTS") }}</small><h2 id="files-title">{{ filesTarget ? containerName(filesTarget) : t('Files') }}</h2></div><button class="close-button" :aria-label="t('Close')" @click="filesOpen = false">×</button></div>
      <div class="file-toolbar"><button class="button button-secondary trail-item" :disabled="filePath === '/' || fileLoading" @click="loadContainerFiles(parentFilePath)">{{ t("↑ Parent") }}</button><code class="file-path">{{ filePath }}</code><select class="control mount-select" :aria-label="t('Jump to mounted volume')" @change="jumpToMount"><option value="">{{ t("Mounts") }}</option><option v-for="mount in fileMounts" :key="readField(mount, 'Destination', 'destination')" :value="readField(mount, 'Destination', 'destination')">{{ readField(mount, 'Destination', 'destination') }} · {{ readField(mount, 'Type', 'type') || 'mount' }}</option></select><button class="button button-secondary trail-item" :disabled="fileLoading" @click="loadContainerFiles()">{{ t("Refresh") }}</button><label class="button button-secondary trail-item upload-button">{{ t("Upload") }}<input type="file" :disabled="fileBusy" @change="uploadContainerFile"></label></div>
      <form class="file-new-folder" @submit.prevent="createContainerFolder"><input v-model="newFolderName" class="control" :placeholder="t('New folder name')"><button class="button button-secondary trail-item" :disabled="fileBusy">{{ t("Create folder") }}</button></form><form class="file-new-folder" @submit.prevent="createContainerFile"><input v-model="createFileName" class="control" :placeholder="t('New file name')"><button class="button button-secondary trail-item" :disabled="fileBusy">{{ t("Create file") }}</button></form>
      <div class="file-list" aria-live="polite"><div v-if="fileLoading" class="empty-state">{{ t("Loading files…") }}</div><div v-else-if="!sortedFileEntries.length" class="empty-state">{{ t("This directory is empty.") }}</div>
        <div v-for="entry in sortedFileEntries" :key="entry.path" class="file-row">
          <template v-if="renameTarget === entry.path"><input v-model="renameValue" class="control" @keyup.enter="saveFileRename"><button class="text-button" :disabled="fileBusy" @click="saveFileRename">{{ t("Save") }}</button><button class="text-button" @click="renameTarget = ''">{{ t("Cancel") }}</button></template>
          <template v-else-if="fileDeleteTarget === entry.path"><span class="file-name">{{ t("Delete") }} <strong>{{ entry.name }}</strong>?</span><button class="text-button danger-text" :disabled="fileBusy" @click="deleteContainerFile">{{ t("Confirm") }}</button><button class="text-button" @click="fileDeleteTarget = ''">{{ t("Cancel") }}</button></template>
          <template v-else><button class="file-entry-name" :class="{ 'file-directory': entry.isDir }" @click="openFileEntry(entry)"><span>{{ entry.isDir ? '▸' : entry.isLink ? '↗' : '·' }}</span>{{ entry.name }}</button><small>{{ entry.isDir ? t('Directory') : formatBytes(entry.size) }}</small><div class="row-actions"><button v-if="!entry.isLink && !entry.isDir" class="text-button" @click="downloadContainerFile(entry.path)">{{ t("Download") }}</button><button class="text-button" @click="beginFileRename(entry)">{{ t("Rename") }}</button><button class="text-button danger-text" @click="fileDeleteTarget = entry.path; renameTarget = ''">{{ t("Delete") }}</button></div></template>
        </div>
      </div>
      <p class="form-hint mount-warning">{{ t("Writes and deletes affect mounted volumes and host bind-mount paths inside this container.") }}</p>
      <div class="modal-actions"><button class="button button-secondary trail-item" @click="filesOpen = false">{{ t("Close") }}</button></div>
    </section></Transition>

    <Transition name="modal"><section v-if="inspectOpen" class="modal inspect-modal" role="dialog" aria-modal="true" aria-labelledby="inspect-title">
      <div class="modal-heading"><div><small>{{ t("CONTAINER INSPECT") }}</small><h2 id="inspect-title">{{ inspectTarget ? containerName(inspectTarget) : t('Container') }}</h2></div><button class="close-button" :aria-label="t('Close')" @click="inspectOpen = false">×</button></div>
      <div v-if="inspectLoading" class="empty-state">{{ t("Loading container details…") }}</div>
      <template v-else-if="inspectData"><div class="inspect-grid"><div><span>{{ t("State") }}</span><strong>{{ t(String(readField(inspectState, 'Status', 'status') || '-')) }}</strong></div><div><span>{{ t("Image") }}</span><strong>{{ readField(inspectConfig, 'Image', 'image') || containerImage(inspectTarget || {}) }}</strong></div><div><span>{{ t("Created") }}</span><strong>{{ readField(inspectData, 'Created', 'created') || '-' }}</strong></div><div><span>{{ t("Working directory") }}</span><strong>{{ readField(inspectConfig, 'WorkingDir', 'workingDir') || '/' }}</strong></div></div>
        <div class="inspect-block"><small>{{ t("Command") }}</small><code>{{ inspectCommand }}</code></div>
        <div class="inspect-block"><small>{{ t("Networks") }}</small><div v-for="networkEntry in inspectNetworkEntries" :key="networkEntry[0]"><code>{{ networkEntry[0] }}</code><span>{{ readField(networkEntry[1], 'IPAddress', 'ipAddress') || '-' }}</span></div><span v-if="!inspectNetworkEntries.length" class="form-hint">{{ t("No networks") }}</span></div>
        <div class="inspect-block"><small>{{ t("Mounts · host paths are visible") }}</small><div v-for="mount in inspectMounts" :key="readField(mount, 'Destination', 'destination')"><code>{{ readField(mount, 'Source', 'source') || '-' }} → {{ readField(mount, 'Destination', 'destination') || '-' }}</code><span>{{ readField(mount, 'RW', 'rw') ? t('read/write') : t('read-only') }}</span></div><span v-if="!inspectMounts.length" class="form-hint">{{ t("No mounts") }}</span></div>
      </template>
      <form class="form-stack inspect-rename" @submit.prevent="saveContainerName"><label class="field"><span>{{ t("Rename container") }}</span><input v-model="renameContainerName" required maxlength="128"></label><button class="button button-secondary trail-item" :disabled="renameContainerBusy">{{ renameContainerBusy ? t('Saving…') : t('Rename') }}</button></form>
      <div class="modal-actions"><button class="button button-secondary trail-item" @click="inspectOpen = false">{{ t("Close") }}</button></div>
    </section></Transition>

    <Transition name="modal"><section v-if="networkOpen" class="modal network-modal" role="dialog" aria-modal="true" aria-labelledby="network-title">
      <div class="modal-heading"><div><small>{{ t("PODMAN NETWORK") }}</small><h2 id="network-title">{{ networkTarget ? readField(networkTarget, 'name', 'Name') : t('Connections') }}</h2></div><button class="close-button" :aria-label="t('Close')" @click="networkOpen = false">×</button></div>
      <div class="network-connect-row"><select v-model="networkContainerId" class="control"><option value="">{{ t("Choose a container…") }}</option><option v-for="item in networkAvailableContainers" :key="containerId(item)" :value="containerId(item)">{{ containerName(item) }}</option></select><button class="button button-primary trail-item" :disabled="!networkContainerId || networkBusy" @click="changeNetworkConnection(true, networkContainerId)">{{ t("Connect") }}</button></div>
      <div class="file-list"><div v-if="networkBusy" class="empty-state">{{ t("Loading network…") }}</div><div v-else-if="!networkAttachedContainers.length" class="empty-state">{{ t("No connected containers.") }}</div><div v-for="item in networkAttachedContainers" :key="readField(item, 'id', 'ID', 'Id')" class="file-row"><span class="file-name"><strong>{{ readField(item, 'Name', 'name') || containerName(containers.find(c => containerId(c) === String(readField(item, 'id', 'ID', 'Id'))) || {}) }}</strong><small class="sub-value">{{ String(readField(item, 'id', 'ID', 'Id') || '').slice(0, 12) }} · {{ readField(item, 'IPv4Address', 'ipv4_address') || t('No IPv4') }}</small></span><button class="text-button danger-text" :disabled="networkBusy" @click="changeNetworkConnection(false, String(readField(item, 'id', 'ID', 'Id') || ''))">{{ t("Disconnect") }}</button></div></div>
      <div class="modal-actions"><button class="button button-secondary trail-item" @click="networkOpen = false">{{ t("Close") }}</button></div>
    </section></Transition>

    <Transition name="toast"><div v-if="toast" class="toast-message" role="status" aria-live="polite">{{ toast }}</div></Transition>
  </div>
</template>
