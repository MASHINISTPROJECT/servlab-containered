<script setup lang="ts">
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'

type ContainerRecord = Record<string, any>
type ConnectionState = 'loading' | 'online' | 'offline'
type TabKey = 'overview' | 'containers' | 'images' | 'volumes' | 'networks' | 'settings' | 'container'
type ContainerPageKey = 'overview' | 'console' | 'files' | 'network' | 'logs' | 'inspect'
type ResourceModalKind = 'image' | 'volume' | 'network'

const config = useRuntimeConfig()
const apiBase = String(config.public.apiBase || '').replace(/\/$/, '')
const frontendVersion = String(config.public.appVersion || 'dev')
const backendVersion = ref(frontendVersion)
const displayVersion = computed(() => backendVersion.value || frontendVersion)
const token = ref('')
const projectName = ref('servlab')
useHead(() => ({ title: `${projectName.value} Containered` }))
const setupLoading = ref(true)
const setupRequired = ref(false)
const setupError = ref('')
const setupCheckFailed = ref(false)
const setupForm = reactive({ token: '', projectName: '' })
const setupTokenVisible = ref(false)
const activeTab = ref<TabKey>('overview')
const activeContainerPage = ref<ContainerPageKey>('overview')
const selectedContainerId = ref('')
const containers = ref<ContainerRecord[]>([])
const images = ref<ContainerRecord[]>([])
const volumes = ref<ContainerRecord[]>([])
const networks = ref<ContainerRecord[]>([])
const resourceLoading = ref(false)
const resourceModal = ref<ResourceModalKind | null>(null)
const pendingRemoval = ref<{ kind: 'containers' | 'images' | 'volumes' | 'networks'; id: string; display: string } | null>(null)
const resourceName = ref('')
const networkForm = reactive({ driver: 'bridge', subnet: '', gateway: '', internal: false, ipv6Enabled: false, dnsEnabled: true })
const terminalTarget = ref<ContainerRecord | null>(null)
const terminalState = ref<'connecting' | 'connected' | 'closed'>('closed')
const terminalShell = ref('/bin/sh')
const terminalMode = ref<'shell' | 'command'>('shell')
const terminalCommand = ref('')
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
const renameContainerName = ref('')
const renameContainerBusy = ref(false)
const resourceBusy = ref('')
const connection = ref<ConnectionState>('loading')
const loading = ref(false)
const busyId = ref('')
const query = ref('')
const statusFilter = ref('all')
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
  return String(readField(item, 'Status', 'status') || containerState(item))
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
const containerPageTitles: Record<ContainerPageKey, string> = { overview: 'Обзор', console: 'Консоль', files: 'Файлы', network: 'Сеть', logs: 'Логи', inspect: 'Инспект' }
const pageTitle = computed(() => activeTab.value === 'container' ? containerPageTitles[activeContainerPage.value] : ({ overview: 'Overview', containers: 'Containers', images: 'Images', volumes: 'Volumes', networks: 'Networks', settings: 'Settings', container: 'Container' })[activeTab.value])
const pageDescription = computed(() => activeTab.value === 'container'
  ? `${selectedContainer.value ? containerName(selectedContainer.value) : 'Container'} · ${containerId(selectedContainer.value || {}).slice(0, 12)}`
  : ({
    overview: 'A clear view of your local container environment.',
    containers: 'Monitor and manage your container workloads.',
    images: 'Browse local images and pull from a registry.',
    volumes: 'Manage persistent storage for your workloads.',
    networks: 'Inspect and configure container networks.',
    settings: 'Configure the connection to your Podman engine.',
    container: 'Manage a container.',
  })[activeTab.value])
const resourceCount = computed(() => ({ images: images.value.length, volumes: volumes.value.length, networks: networks.value.length }))
const filteredContainers = computed(() => {
  const needle = query.value.trim().toLowerCase()
  return containers.value.filter((item) => {
    const matchesQuery = !needle || [containerName(item), containerId(item), containerImage(item)].some(v => v.toLowerCase().includes(needle))
    const state = containerState(item)
    const matchesStatus = statusFilter.value === 'all' || (statusFilter.value === 'running' ? ['running', 'paused'].includes(state) : !['running', 'paused'].includes(state))
    return matchesQuery && matchesStatus
  })
})

function notify(message: string) {
  toast.value = message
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
  try {
    const health = await apiRequest('/api/health')
    if (health.status !== 'ok') throw new Error('Podman is not responding')
    const result = await apiRequest('/api/containers')
    containers.value = Array.isArray(result.containers) ? result.containers : []
    connection.value = 'online'
  } catch (error: any) {
    connection.value = 'offline'
    if (!silent) notify(error?.message || 'Не удалось подключиться к API')
  } finally {
    loading.value = false
  }
}

async function refreshResources(kind: 'images' | 'volumes' | 'networks', silent = false) {
  resourceLoading.value = true
  try {
    const result = await apiRequest(`/api/${kind}`)
    if (kind === 'images') images.value = result.images || []
    if (kind === 'volumes') volumes.value = result.volumes || []
    if (kind === 'networks') networks.value = result.networks || []
    connection.value = 'online'
  } catch (error: any) {
    connection.value = 'offline'
    if (!silent) notify(error?.message || `Не удалось загрузить ${kind}`)
  } finally {
    resourceLoading.value = false
  }
}

function selectTab(tab: TabKey) {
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
  if (activeTab.value === 'container' && activeContainerPage.value !== page) {
    closeLogs()
    closeTerminal()
  }
  selectedContainerId.value = containerId(item)
  activeTab.value = 'container'
  activeContainerPage.value = page
  if (page === 'console') return openTerminal(item)
  if (page === 'files') return openFiles(item)
  if (page === 'logs') return openLogs(item)
  if (page === 'inspect') return openInspect(item)
  if (page === 'network') {
    Promise.all([refreshResources('networks', true), loadContainerInspect(item)])
  }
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
  return Promise.resolve()
}

function openResourceModal(kind: ResourceModalKind) {
  resourceModal.value = kind
  resourceName.value = ''
  Object.assign(networkForm, { driver: 'bridge', subnet: '', gateway: '', internal: false, ipv6Enabled: false, dnsEnabled: true })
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
    notify(kind === 'image' ? 'Образ загружен' : `${kind === 'volume' ? 'Том' : 'Сеть'} создан${kind === 'volume' ? '' : 'а'}`)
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
    notify(`${action[0].toUpperCase()}${action.slice(1)} отправлен`)
    await refreshContainers(true)
  } catch (error: any) {
    notify(error?.message || 'Операция не выполнена')
  } finally {
    busyId.value = ''
  }
}

async function loadContainerInspect(item: ContainerRecord) {
  inspectTarget.value = item
  inspectData.value = null
  renameContainerName.value = containerName(item).replace(/^\//, '')
  inspectLoading.value = true
  try {
    inspectData.value = await apiRequest(`/api/containers/${encodeURIComponent(containerId(item))}`)
  } catch (error: any) {
    notify(error?.message || 'Не удалось загрузить сведения о контейнере')
  } finally {
    inspectLoading.value = false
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
      method: 'POST', body: JSON.stringify({ command: ['/bin/sh', '-lc', line] }),
    })
    commandResult.value = result
    if (result.exitCode === 0) notify('Команда выполнена')
    else notify(`Команда завершилась с кодом ${result.exitCode}`)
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
  loadSetupStatus()
})
onBeforeUnmount(() => {
  if (toastTimer) clearTimeout(toastTimer)
  if (refreshTimer) window.clearInterval(refreshTimer)
  if (socket) socket.close()
})
</script>

<template>
  <main v-if="setupLoading" class="setup-screen">
    <section class="setup-card setup-message">
      <div class="setup-brand"><img src="/servnix-logo.png" alt=""><strong>{{ projectName }}</strong></div>
      <div class="setup-loader"></div>
      <p>Проверка конфигурации</p>
    </section>
  </main>

  <main v-else-if="setupCheckFailed" class="setup-screen">
    <section class="setup-card setup-message">
      <div class="setup-brand"><img src="/servnix-logo.png" alt=""><strong>{{ projectName }}</strong></div>
      <p class="setup-error">{{ setupError }}</p>
      <button class="button button-secondary trail-item" @click="loadSetupStatus">Повторить</button>
    </section>
  </main>

  <main v-else-if="setupRequired" class="setup-screen">
    <section class="setup-card">
      <div class="setup-brand"><img src="/servnix-logo.png" alt=""><strong>Первый запуск</strong></div>
      <h1>Настройка</h1>
      <p class="setup-intro">Укажите токен для доступа к панели и её имя.</p>
      <form class="form-stack" @submit.prevent="completeSetup">
        <label class="field"><span>Название проекта</span><input v-model="setupForm.projectName" maxlength="64" placeholder="servlab"><small>По умолчанию: servlab</small></label>
        <label class="field"><span>API-токен</span><div class="token-input"><input v-model="setupForm.token" :type="setupTokenVisible ? 'text' : 'password'" autocomplete="new-password" minlength="24" required placeholder="Минимум 24 символа"><button type="button" class="button button-secondary trail-item" @click="setupTokenVisible = !setupTokenVisible">{{ setupTokenVisible ? 'Скрыть' : 'Показать' }}</button></div></label>
        <button type="button" class="text-button" @click="generateSetupToken">Создать случайный токен</button>
        <p v-if="setupError" class="form-error" role="alert">{{ setupError }}</p>
        <button type="submit" class="button button-primary trail-item">Сохранить настройки</button>
      </form>
      <p class="setup-foot"><span>v{{ displayVersion }}</span> · Токен сохранится в закрытом файле servlab.db.</p>
    </section>
  </main>

  <div v-else class="app-shell">
    <aside class="sidebar">
      <a class="brand" href="#overview" @click.prevent="selectTab('overview')">
        <img src="/servnix-logo.png" alt="Servnix" class="brand-logo">
        <span><strong>{{ projectName }}</strong><small>CONTAINERED</small></span>
      </a>
      <nav class="navigation" aria-label="Навигация">
        <span class="nav-caption">РАБОЧАЯ ОБЛАСТЬ</span>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'overview' }" @click="selectTab('overview')"><AppIcon name="dashboard" /><span>Overview</span></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'containers' }" @click="selectTab('containers')"><AppIcon name="box" /><span>Containers</span><small>{{ containers.length }}</small></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'images' }" @click="selectTab('images')"><AppIcon name="photo" /><span>Images</span><small>{{ images.length }}</small></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'volumes' }" @click="selectTab('volumes')"><AppIcon name="database" /><span>Volumes</span><small>{{ volumes.length }}</small></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'networks' }" @click="selectTab('networks')"><AppIcon name="network" /><span>Networks</span><small>{{ networks.length }}</small></button>
        <button class="nav-item trail-item" :class="{ active: activeTab === 'settings' }" @click="selectTab('settings')"><AppIcon name="settings" /><span>Settings</span></button>
      </nav>
      <nav v-if="activeTab === 'container' && selectedContainer" class="container-navigation" aria-label="Разделы контейнера">
        <span class="nav-caption">{{ containerName(selectedContainer) }}</span>
        <button v-for="page in containerPages" :key="page.key" class="nav-item trail-item" :class="{ active: activeContainerPage === page.key }" @click="openContainerPage(selectedContainer, page.key)"><AppIcon :name="page.icon" /><span>{{ page.label }}</span></button>
      </nav>
      <div class="sidebar-bottom">
        <a class="help-link trail-item" href="http://wiki.servlab.pro/CONTAINERED" target="_blank" rel="noopener noreferrer">Documentation <AppIcon name="arrow" /></a>
        <div class="instance-name"><span>INSTANCE</span><strong>{{ projectName }}</strong></div>
      </div>
    </aside>

    <main class="main-content">
      <header class="topbar">
        <div class="breadcrumbs"><span>{{ projectName }}</span><span>/</span><strong>{{ pageTitle }}</strong></div>
        <div class="topbar-actions">
          <span class="connection-state" :class="`state-${connection}`"><i></i>{{ connection === 'online' ? 'Connected' : connection === 'loading' ? 'Checking' : 'Disconnected' }}</span>
          <button class="button button-secondary trail-item button-compact" aria-label="Refresh" @click="refreshActive"><AppIcon name="refresh" :class="{ spinning: loading || resourceLoading }" />Refresh</button>
        </div>
      </header>

      <div class="page-wrap">
        <section class="page-heading">
          <div><h1>{{ pageTitle }}</h1><p>{{ pageDescription }}</p></div>
          <button v-if="activeTab === 'overview' || activeTab === 'containers'" class="button button-primary trail-item" @click="createOpen = true">New container</button>
          <button v-else-if="activeTab === 'images'" class="button button-primary trail-item" @click="openResourceModal('image')">Pull image</button>
          <button v-else-if="activeTab === 'volumes'" class="button button-primary trail-item" @click="openResourceModal('volume')">New volume</button>
          <button v-else-if="activeTab === 'networks'" class="button button-primary trail-item" @click="openResourceModal('network')">New network</button>
        </section>

        <div v-if="connection === 'offline'" class="notice"><span>Podman is disconnected.</span><button class="text-button" @click="tokenOpen = true">Configure token</button></div>

        <template v-if="activeTab === 'container'">
          <div v-if="!selectedContainer" class="empty-state"><strong>Контейнер не найден</strong><span>Обновите список или вернитесь к контейнерам.</span><button class="button button-secondary trail-item" @click="selectTab('containers')">К списку контейнеров</button></div>
          <template v-else>
            <section v-if="activeContainerPage === 'overview'" class="container-overview-grid">
              <article class="panel container-hero"><div class="container-hero-main"><div><span class="eyebrow">CONTAINER</span><h2>{{ containerName(selectedContainer) }}</h2><code>{{ containerId(selectedContainer) }}</code></div><span class="status-label" :class="`container-${containerState(selectedContainer)}`">{{ containerStatus(selectedContainer) }}</span></div>
                <div class="container-actions"><button v-if="!['running', 'paused'].includes(containerState(selectedContainer))" class="button button-primary trail-item" :disabled="busyId === containerId(selectedContainer)" @click="runAction(selectedContainer, 'start')">Запустить</button><button v-else-if="containerState(selectedContainer) === 'paused'" class="button button-primary trail-item" :disabled="busyId === containerId(selectedContainer)" @click="runAction(selectedContainer, 'unpause')">Продолжить</button><button v-else class="button button-secondary trail-item" :disabled="busyId === containerId(selectedContainer)" @click="runAction(selectedContainer, 'pause')">Пауза</button><button v-if="['running', 'paused'].includes(containerState(selectedContainer))" class="button button-secondary trail-item" :disabled="busyId === containerId(selectedContainer)" @click="runAction(selectedContainer, 'restart')">Перезапустить</button><button v-if="['running', 'paused'].includes(containerState(selectedContainer))" class="button button-secondary trail-item" :disabled="busyId === containerId(selectedContainer)" @click="runAction(selectedContainer, 'stop')">Остановить</button><button class="button button-danger trail-item" @click="requestContainerRemoval(selectedContainer)">Удалить</button></div>
              </article>
              <article class="panel"><div class="panel-heading"><div><h2>Сведения</h2><p>Состояние и параметры контейнера</p></div></div><div class="container-info-grid"><div><span>Образ</span><strong>{{ containerImage(selectedContainer) }}</strong></div><div><span>Порты</span><strong>{{ portList(selectedContainer) }}</strong></div><div><span>Создан</span><strong>{{ createdAt(selectedContainer) }}</strong></div><div><span>Идентификатор</span><strong class="mono">{{ containerId(selectedContainer).slice(0, 16) }}</strong></div></div></article>
            </section>

            <section v-else-if="activeContainerPage === 'console'" class="panel tool-page">
              <div class="panel-heading"><div><h2>Консоль контейнера</h2><p>{{ terminalMode === 'shell' ? (terminalState === 'connected' ? `Подключено · ${terminalShell}` : terminalState === 'connecting' ? 'Подключение…' : 'Shell-сессия не подключена') : 'Разовый запуск команды' }}</p></div><div class="terminal-heading-actions"><button class="mode-button" :class="{ active: terminalMode === 'shell' }" @click="setTerminalMode('shell')">Shell</button><button class="mode-button" :class="{ active: terminalMode === 'command' }" @click="setTerminalMode('command')">Команда</button><select v-if="terminalMode === 'shell'" v-model="terminalShell" class="control" aria-label="Shell" :disabled="terminalState !== 'closed'"><option value="/bin/sh">sh</option><option value="/bin/bash">bash</option><option value="/bin/ash">ash</option></select></div></div>
              <template v-if="terminalMode === 'shell'"><div class="terminal-stage"><div ref="terminalElement" class="terminal-canvas" aria-label="Интерактивный терминал"></div><div v-if="!terminalMounted" class="terminal-placeholder">Подключитесь к shell, чтобы начать работу.</div></div><div class="terminal-connect"><button v-if="terminalState === 'closed'" class="button button-primary trail-item" @click="connectTerminal">{{ terminalMounted ? 'Переподключиться' : 'Подключиться' }}</button><button v-else class="button button-secondary trail-item" @click="disconnectTerminal">Отключиться</button><span class="form-hint">Работает для запущенного контейнера, в котором установлен shell.</span></div></template><template v-else><label class="terminal-input-label"><span>Команда выполняется через /bin/sh -lc</span><textarea v-model="terminalCommand" class="terminal-input" rows="3" spellcheck="false" placeholder="например: id && pwd"></textarea></label><div class="terminal-connect"><button class="button button-primary trail-item" :disabled="commandBusy || !terminalCommand.trim()" @click="runOneShotCommand">{{ commandBusy ? 'Выполняется…' : 'Выполнить' }}</button><span class="form-hint">Лимит вывода — 1 МБ на поток; тайм-аут — 30 секунд.</span></div><pre v-if="commandResult" class="terminal-output command-output">{{ commandResult.stdout }}{{ commandResult.stderr }}\n[exit code: {{ commandResult.exitCode }}]{{ commandResult.truncated ? '\n… вывод обрезан' : '' }}</pre></template>
            </section>

            <section v-else-if="activeContainerPage === 'files'" class="panel tool-page container-files-page">
              <div class="panel-heading"><div><h2>Файловая система</h2><p>Файлы контейнера, volumes и bind mounts</p></div></div><div class="file-toolbar"><button class="button button-secondary trail-item" :disabled="filePath === '/' || fileLoading" @click="loadContainerFiles(parentFilePath)">↑ Назад</button><code class="file-path">{{ filePath }}</code><select class="control mount-select" aria-label="Точки монтирования" @change="jumpToMount"><option value="">Точки монтирования</option><option v-for="mount in fileMounts" :key="readField(mount, 'Destination', 'destination')" :value="readField(mount, 'Destination', 'destination')">{{ readField(mount, 'Destination', 'destination') }} · {{ readField(mount, 'Type', 'type') || 'mount' }}</option></select><button class="button button-secondary trail-item" :disabled="fileLoading" @click="loadContainerFiles()">Обновить</button><label class="button button-secondary trail-item upload-button">Загрузить<input type="file" :disabled="fileBusy" @change="uploadContainerFile"></label></div>
              <form class="file-new-folder" @submit.prevent="createContainerFolder"><input v-model="newFolderName" class="control" placeholder="Имя новой папки"><button class="button button-secondary trail-item" :disabled="fileBusy">Создать папку</button></form>
              <div class="file-list" aria-live="polite"><div v-if="fileLoading" class="empty-state">Загрузка файлов…</div><div v-else-if="!sortedFileEntries.length" class="empty-state">Папка пуста.</div><div v-for="entry in sortedFileEntries" :key="entry.path" class="file-row"><template v-if="renameTarget === entry.path"><input v-model="renameValue" class="control" @keyup.enter="saveFileRename"><button class="text-button" :disabled="fileBusy" @click="saveFileRename">Сохранить</button><button class="text-button" @click="renameTarget = ''">Отмена</button></template><template v-else-if="fileDeleteTarget === entry.path"><span class="file-name">Удалить <strong>{{ entry.name }}</strong>?</span><button class="text-button danger-text" :disabled="fileBusy" @click="deleteContainerFile">Подтвердить</button><button class="text-button" @click="fileDeleteTarget = ''">Отмена</button></template><template v-else><button class="file-entry-name" :class="{ 'file-directory': entry.isDir }" @click="openFileEntry(entry)"><span>{{ entry.isDir ? '▸' : entry.isLink ? '↗' : '·' }}</span>{{ entry.name }}</button><small>{{ entry.isDir ? 'Каталог' : formatBytes(entry.size) }}</small><div class="row-actions"><button v-if="!entry.isLink && !entry.isDir" class="text-button" @click="downloadContainerFile(entry.path)">Скачать</button><button class="text-button" @click="beginFileRename(entry)">Переименовать</button><button class="text-button danger-text" @click="fileDeleteTarget = entry.path; renameTarget = ''">Удалить</button></div></template></div></div><p class="form-hint mount-warning">Изменения затрагивают подключённые volumes и bind-mounted пути хоста.</p>
            </section>

            <section v-else-if="activeContainerPage === 'network'" class="panel tool-page"><div class="panel-heading"><div><h2>Сетевые подключения</h2><p>Подключите контейнер к сети или отключите его</p></div><button class="button button-secondary trail-item" :disabled="networkBusy" @click="refreshActive">Обновить</button></div><div class="table-scroll"><table class="data-table"><thead><tr><th>Сеть</th><th>Драйвер</th><th>Подсети</th><th>Состояние</th><th></th></tr></thead><tbody><tr v-for="network in networks" :key="readField(network, 'name', 'Name')"><td><strong>{{ readField(network, 'name', 'Name') }}</strong></td><td>{{ readField(network, 'driver', 'Driver') || 'bridge' }}</td><td class="mono">{{ networkSubnets(network) }}</td><td><span class="status-label" :class="selectedContainerHasNetwork(network) ? 'container-running' : 'container-exited'">{{ selectedContainerHasNetwork(network) ? 'Подключена' : 'Не подключена' }}</span></td><td><button class="text-button" :class="{ 'danger-text': selectedContainerHasNetwork(network) }" :disabled="networkBusy" @click="toggleSelectedContainerNetwork(network)">{{ selectedContainerHasNetwork(network) ? 'Отключить' : 'Подключить' }}</button></td></tr></tbody></table><div v-if="!networks.length" class="empty-state"><strong>Сетей нет</strong><span>Создайте сеть в разделе «Networks».</span></div></div></section>

            <section v-else-if="activeContainerPage === 'logs'" class="panel tool-page"><div class="panel-heading"><div><h2>Логи контейнера</h2><p>{{ logState === 'connected' ? 'Поток активен' : logState === 'connecting' ? 'Подключение к потоку…' : 'Поток закрыт' }}</p></div><button class="button button-secondary trail-item" @click="logTarget && openLogs(logTarget)">Переподключить</button></div><div class="log-output page-log-output"><pre v-if="logs.length">{{ logs.join('') }}</pre><span v-else>Ожидание вывода…</span></div></section>

            <section v-else class="panel tool-page"><div class="panel-heading"><div><h2>Инспекция контейнера</h2><p>Конфигурация, сети и точки монтирования</p></div><button class="button button-secondary trail-item" :disabled="inspectLoading || !selectedContainer" @click="selectedContainer && loadContainerInspect(selectedContainer)">Обновить</button></div><div v-if="inspectLoading" class="empty-state">Загрузка сведений…</div><template v-else-if="inspectData"><div class="inspect-grid"><div><span>Состояние</span><strong>{{ readField(inspectState, 'Status', 'status') || '-' }}</strong></div><div><span>Образ</span><strong>{{ readField(inspectConfig, 'Image', 'image') || containerImage(selectedContainer) }}</strong></div><div><span>Создан</span><strong>{{ readField(inspectData, 'Created', 'created') || '-' }}</strong></div><div><span>Рабочая директория</span><strong>{{ readField(inspectConfig, 'WorkingDir', 'workingDir') || '/' }}</strong></div></div><div class="inspect-block"><small>Команда</small><code>{{ inspectCommand }}</code></div><div class="inspect-block"><small>Сети</small><div v-for="networkEntry in inspectNetworkEntries" :key="networkEntry[0]"><code>{{ networkEntry[0] }}</code><span>{{ readField(networkEntry[1], 'IPAddress', 'ipAddress') || '-' }}</span></div><span v-if="!inspectNetworkEntries.length" class="form-hint">Нет подключённых сетей</span></div><div class="inspect-block"><small>Точки монтирования · host paths</small><div v-for="mount in inspectMounts" :key="readField(mount, 'Destination', 'destination')"><code>{{ readField(mount, 'Source', 'source') || '-' }} → {{ readField(mount, 'Destination', 'destination') || '-' }}</code><span>{{ readField(mount, 'RW', 'rw') ? 'read/write' : 'read-only' }}</span></div><span v-if="!inspectMounts.length" class="form-hint">Нет монтирований</span></div></template><form class="form-stack inspect-rename" @submit.prevent="saveContainerName"><label class="field"><span>Новое имя контейнера</span><input v-model="renameContainerName" required maxlength="128"></label><button class="button button-secondary trail-item" :disabled="renameContainerBusy">{{ renameContainerBusy ? 'Сохраняю…' : 'Переименовать' }}</button></form></section>
          </template>
        </template>

        <template v-else-if="activeTab === 'overview'">
          <section class="metric-grid" aria-label="Container summary">
            <article class="metric"><span>Total containers</span><strong>{{ containers.length }}</strong></article>
            <article class="metric"><span>Running</span><strong>{{ runningCount }}</strong></article>
            <article class="metric"><span>Stopped</span><strong>{{ stoppedCount }}</strong></article>
            <article class="metric"><span>Engine</span><strong class="metric-status">{{ connection === 'online' ? 'Online' : connection === 'loading' ? 'Checking' : 'Offline' }}</strong></article>
          </section>
          <section class="panel">
            <div class="panel-heading"><div><h2>Containers</h2><p>{{ containers.length }} available in Podman</p></div><button class="text-button" @click="selectTab('containers')">View all</button></div>
            <div v-if="containers.length" class="table-scroll">
              <table class="data-table"><thead><tr><th>Name</th><th>Image</th><th>Status</th><th>Ports</th><th>Actions</th></tr></thead>
                <tbody><tr v-for="item in containers.slice(0, 6)" :key="containerId(item)">
                  <td><button class="container-name-link" @click="openContainerPage(item)"><strong>{{ containerName(item) }}</strong><small class="sub-value">{{ containerId(item).slice(0, 12) }}</small></button></td>
                  <td class="mono">{{ containerImage(item) }}</td>
                  <td><span class="status-label" :class="`container-${containerState(item)}`">{{ containerStatus(item) }}</span></td>
                  <td class="mono">{{ portList(item) }}</td>
                  <td class="row-actions"><button class="button button-secondary trail-item button-compact" @click="openContainerPage(item)">Управлять →</button></td>
                </tr></tbody>
              </table>
            </div>
            <div v-else class="empty-state"><strong>No containers</strong><span>Create a container to get started.</span><button class="button button-secondary trail-item" @click="createOpen = true">Create container</button></div>
          </section>
          <section class="resource-counts" aria-label="Resource counts"><div><span>Images</span><strong>{{ images.length }}</strong></div><div><span>Volumes</span><strong>{{ volumes.length }}</strong></div><div><span>Networks</span><strong>{{ networks.length }}</strong></div></section>
        </template>

        <section v-else-if="activeTab === 'containers'" class="panel">
          <div class="panel-heading"><div><h2>All containers</h2><p>{{ filteredContainers.length }} of {{ containers.length }}</p></div><div class="table-tools"><input v-model="query" class="control search-input" type="search" placeholder="Search containers" aria-label="Search containers"><select v-model="statusFilter" class="control" aria-label="Filter containers"><option value="all">All states</option><option value="running">Running</option><option value="stopped">Stopped</option></select></div></div>
          <div class="table-scroll"><table class="data-table"><thead><tr><th>Name</th><th>Image</th><th>Status</th><th>Ports</th><th>Created</th><th>Actions</th></tr></thead>
            <tbody><tr v-for="item in filteredContainers" :key="containerId(item)">
              <td><button class="container-name-link" @click="openContainerPage(item)"><strong>{{ containerName(item) }}</strong><small class="sub-value">{{ containerId(item).slice(0, 12) }}</small></button></td>
              <td class="mono">{{ containerImage(item) }}</td><td><span class="status-label" :class="`container-${containerState(item)}`">{{ containerStatus(item) }}</span></td><td class="mono">{{ portList(item) }}</td><td>{{ createdAt(item) }}</td>
              <td class="row-actions"><button class="button button-secondary trail-item button-compact" @click="openContainerPage(item)">Управлять →</button></td>
            </tr></tbody></table>
            <div v-if="!filteredContainers.length" class="empty-state"><strong>{{ query ? 'No matching containers' : 'No containers' }}</strong><span>{{ query ? 'Try a different search.' : 'Create a container to get started.' }}</span><button v-if="!query" class="button button-secondary trail-item" @click="createOpen = true">Create container</button></div>
          </div>
        </section>

        <section v-else-if="activeTab === 'images'" class="panel">
          <div class="panel-heading"><div><h2>Images</h2><p>{{ images.length }} local images</p></div></div>
          <div class="table-scroll"><table class="data-table"><thead><tr><th>Image</th><th>ID</th><th>Size</th><th>Containers</th><th>Created</th><th></th></tr></thead><tbody>
            <tr v-for="image in images" :key="readField(image, 'Id', 'ID', 'id')"><td><strong>{{ imageName(image) }}</strong></td><td class="mono">{{ String(readField(image, 'Id', 'ID', 'id') || '').slice(0, 12) }}</td><td>{{ formatBytes(readField(image, 'Size', 'size')) }}</td><td>{{ readField(image, 'Containers', 'containers') ?? 0 }}</td><td>{{ readField(image, 'Created', 'created') ? new Date(Number(readField(image, 'Created', 'created')) * 1000).toLocaleDateString() : '-' }}</td><td><button class="text-button danger-text" :disabled="!!resourceBusy" @click="removeResource('images', image)">Remove</button></td></tr>
          </tbody></table><div v-if="!images.length" class="empty-state"><strong>No images</strong><span>Pull an image from a registry.</span><button class="button button-secondary trail-item" @click="openResourceModal('image')">Pull image</button></div></div>
        </section>

        <section v-else-if="activeTab === 'volumes'" class="panel">
          <div class="panel-heading"><div><h2>Volumes</h2><p>{{ volumes.length }} local volumes</p></div></div>
          <div class="table-scroll"><table class="data-table"><thead><tr><th>Name</th><th>Driver</th><th>Mount point</th><th>Created</th><th></th></tr></thead><tbody>
            <tr v-for="volume in volumes" :key="readField(volume, 'Name', 'name')"><td><strong>{{ readField(volume, 'Name', 'name') }}</strong></td><td>{{ readField(volume, 'Driver', 'driver') || 'local' }}</td><td class="mono">{{ readField(volume, 'Mountpoint', 'mountpoint') || '-' }}</td><td>{{ readField(volume, 'CreatedAt', 'createdAt') ? new Date(readField(volume, 'CreatedAt', 'createdAt')).toLocaleDateString() : '-' }}</td><td><button class="text-button danger-text" :disabled="!!resourceBusy" @click="removeResource('volumes', volume)">Remove</button></td></tr>
          </tbody></table><div v-if="!volumes.length" class="empty-state"><strong>No volumes</strong><span>Create persistent storage for containers.</span><button class="button button-secondary trail-item" @click="openResourceModal('volume')">New volume</button></div></div>
        </section>

        <section v-else-if="activeTab === 'networks'" class="panel">
          <div class="panel-heading"><div><h2>Networks</h2><p>{{ networks.length }} networks</p></div></div>
          <div class="table-scroll"><table class="data-table"><thead><tr><th>Name</th><th>ID</th><th>Driver</th><th>Subnets</th><th>Created</th><th></th></tr></thead><tbody>
            <tr v-for="network in networks" :key="readField(network, 'id', 'ID', 'name')"><td><strong>{{ readField(network, 'name', 'Name') }}</strong></td><td class="mono">{{ String(readField(network, 'id', 'ID') || '').slice(0, 12) }}</td><td>{{ readField(network, 'driver', 'Driver') || 'bridge' }}</td><td class="mono">{{ networkSubnets(network) }}</td><td>{{ readField(network, 'created', 'Created') ? new Date(readField(network, 'created', 'Created')).toLocaleDateString() : '-' }}</td><td class="row-actions"><button class="text-button" @click="openNetworkConnections(network)">Connections</button><button class="text-button danger-text" :disabled="!!resourceBusy" @click="removeResource('networks', network)">Remove</button></td></tr>
          </tbody></table><div v-if="!networks.length" class="empty-state"><strong>No custom networks</strong><span>Create an isolated network for workloads.</span><button class="button button-secondary trail-item" @click="openResourceModal('network')">New network</button></div></div>
        </section>

        <section v-else class="settings-grid">
          <article class="panel settings-panel"><div class="panel-heading"><div><h2>Connection</h2><p>Podman API credentials</p></div><span class="status-label" :class="`state-${connection}`">{{ connection === 'online' ? 'Connected' : connection === 'loading' ? 'Checking' : 'Disconnected' }}</span></div>
            <div class="setting-row"><div><strong>Bearer token</strong><span>{{ token ? 'Stored in this browser' : 'Not configured' }}</span></div><button class="button button-secondary trail-item" @click="tokenOpen = true">{{ token ? 'Change token' : 'Add token' }}</button></div>
            <div class="setting-row"><div><strong>API endpoint</strong><span class="mono">{{ apiBase || 'Same origin /api' }}</span></div></div>
            <div class="setting-row"><div><strong>Refresh interval</strong><span>15 seconds</span></div></div>
          </article>
          <article class="panel settings-panel"><div class="panel-heading"><div><h2>Instance</h2><p>Application details</p></div></div>
            <div class="setting-row"><div><strong>Project name</strong><span>{{ projectName }}</span></div></div>
            <div class="setting-row"><div><strong>Version</strong><span>v{{ displayVersion }}</span></div></div>
            <div class="setting-row"><div><strong>Storage</strong><span>Private SQLite database</span></div></div>
          </article>
        </section>

        <footer class="page-footer"><span>{{ projectName }} <span>v{{ displayVersion }}</span></span><a href="http://wiki.servlab.pro/CONTAINERED" target="_blank" rel="noopener noreferrer">Documentation</a></footer>
      </div>
    </main>

    <Transition name="fade"><div v-if="createOpen || resourceModal || tokenOpen || pendingRemoval || networkOpen" class="modal-backdrop" @click.self="createOpen = false; resourceModal = null; tokenOpen = false; pendingRemoval = null; closeLogs(); closeTerminal(); filesOpen = false; networkOpen = false; inspectOpen = false"></div></Transition>
    <Transition name="modal"><section v-if="createOpen" class="modal" role="dialog" aria-modal="true" aria-labelledby="create-title">
      <div class="modal-heading"><div><small>CONTAINERS</small><h2 id="create-title">Create container</h2></div><button class="close-button" aria-label="Close" @click="createOpen = false">×</button></div>
      <form class="form-stack" @submit.prevent="createContainer">
        <label class="field"><span>Image</span><input v-model="createForm.image" required placeholder="docker.io/library/nginx:latest"></label>
        <label class="field"><span>Name</span><input v-model="createForm.name" placeholder="my-container"></label>
        <label class="field"><span>Port mappings</span><input v-model="createForm.ports" placeholder="8080:80/tcp, 8443:443/tcp"></label>
        <div class="form-row"><label class="field"><span>Memory, MB</span><input v-model="createForm.memoryMb" type="number" min="1" placeholder="512"></label><label class="field"><span>CPU cores</span><input v-model="createForm.cpuCores" type="number" min="0.1" step="0.1" placeholder="1"></label></div>
        <div class="modal-actions"><button type="button" class="button button-secondary trail-item" @click="createOpen = false">Cancel</button><button type="submit" class="button button-primary trail-item">Create</button></div>
      </form>
    </section></Transition>

    <Transition name="modal"><section v-if="resourceModal" class="modal" role="dialog" aria-modal="true" aria-labelledby="resource-title">
      <div class="modal-heading"><div><small>{{ resourceModal === 'image' ? 'IMAGES' : 'PODMAN' }}</small><h2 id="resource-title">{{ resourceModal === 'image' ? 'Pull image' : resourceModal === 'volume' ? 'New volume' : 'New network' }}</h2></div><button class="close-button" aria-label="Close" @click="resourceModal = null">×</button></div>
      <form class="form-stack" @submit.prevent="createResource"><label class="field"><span>{{ resourceModal === 'image' ? 'Image reference' : 'Name' }}</span><input v-model="resourceName" required :placeholder="resourceModal === 'image' ? 'docker.io/library/nginx:latest' : resourceModal === 'volume' ? 'app-data' : 'app-network'"></label>
        <template v-if="resourceModal === 'network'"><label class="field"><span>Driver</span><select v-model="networkForm.driver" class="control"><option value="bridge">bridge</option><option value="macvlan">macvlan</option><option value="ipvlan">ipvlan</option></select></label><div class="form-row"><label class="field"><span>Subnet CIDR · optional</span><input v-model="networkForm.subnet" placeholder="10.89.0.0/24"></label><label class="field"><span>Gateway · optional</span><input v-model="networkForm.gateway" placeholder="10.89.0.1"></label></div><div class="network-options"><label><input v-model="networkForm.internal" type="checkbox"><span>Internal</span></label><label><input v-model="networkForm.ipv6Enabled" type="checkbox"><span>IPv6</span></label><label><input v-model="networkForm.dnsEnabled" type="checkbox"><span>DNS</span></label></div></template>
        <div class="modal-actions"><button type="button" class="button button-secondary trail-item" @click="resourceModal = null">Cancel</button><button type="submit" class="button button-primary trail-item" :disabled="!!resourceBusy">{{ resourceBusy ? 'Working…' : resourceModal === 'image' ? 'Pull' : 'Create' }}</button></div></form>
    </section></Transition>

    <Transition name="modal"><section v-if="tokenOpen" class="modal" role="dialog" aria-modal="true" aria-labelledby="token-title">
      <div class="modal-heading"><div><small>SETTINGS</small><h2 id="token-title">API token</h2></div><button class="close-button" aria-label="Close" @click="tokenOpen = false">×</button></div>
      <form class="form-stack" @submit.prevent="saveToken"><label class="field"><span>Bearer token</span><input v-model="token" type="password" autocomplete="off" placeholder="Paste token"></label><p class="form-hint">Stored in this browser. Requests use the same origin.</p><div class="modal-actions"><button type="button" class="button button-secondary trail-item" @click="tokenOpen = false">Cancel</button><button type="submit" class="button button-primary trail-item">Save</button></div></form>
    </section></Transition>

    <Transition name="modal"><section v-if="logsOpen && activeTab !== 'container'" class="modal logs-modal" role="dialog" aria-modal="true" aria-labelledby="logs-title">
      <div class="modal-heading"><div><small>CONTAINER LOGS</small><h2 id="logs-title">{{ logTarget ? containerName(logTarget) : 'Logs' }}</h2><p class="form-hint">{{ logState === 'connected' ? 'Streaming' : logState === 'connecting' ? 'Connecting' : 'Disconnected' }}</p></div><button class="close-button" aria-label="Close" @click="closeLogs">×</button></div>
      <div class="log-output"><pre v-if="logs.length">{{ logs.join('') }}</pre><span v-else>Waiting for output</span></div><div class="modal-actions"><button class="button button-secondary trail-item" @click="closeLogs">Close</button></div>
    </section></Transition>

    <Transition name="modal"><section v-if="pendingRemoval" class="modal remove-modal" role="dialog" aria-modal="true" aria-labelledby="remove-title">
      <div class="modal-heading"><div><small>CONFIRM ACTION</small><h2 id="remove-title">{{ pendingRemoval.kind === 'containers' ? 'Удалить контейнер?' : 'Удалить ресурс?' }}</h2></div><button class="close-button" aria-label="Закрыть" @click="pendingRemoval = null">×</button></div>
      <div class="remove-content"><strong>{{ pendingRemoval.display }}</strong><p>{{ pendingRemoval.kind === 'containers' ? 'Контейнер будет удалён без принудительной остановки; Podman volumes сохранятся.' : 'Это действие нельзя отменить.' }}</p></div>
      <div class="modal-actions"><button class="button button-secondary trail-item" :disabled="!!resourceBusy" @click="pendingRemoval = null">Отмена</button><button class="button button-danger trail-item" :disabled="!!resourceBusy" @click="confirmResourceRemoval">{{ resourceBusy ? 'Удаление…' : 'Удалить' }}</button></div>
    </section></Transition>
    <Transition name="modal"><section v-if="filesOpen" class="modal files-modal" role="dialog" aria-modal="true" aria-labelledby="files-title">
      <div class="modal-heading"><div><small>CONTAINER FILESYSTEM · VOLUMES · BIND MOUNTS</small><h2 id="files-title">{{ filesTarget ? containerName(filesTarget) : 'Files' }}</h2></div><button class="close-button" aria-label="Close" @click="filesOpen = false">×</button></div>
      <div class="file-toolbar"><button class="button button-secondary trail-item" :disabled="filePath === '/' || fileLoading" @click="loadContainerFiles(parentFilePath)">↑ Parent</button><code class="file-path">{{ filePath }}</code><select class="control mount-select" aria-label="Jump to mounted volume" @change="jumpToMount"><option value="">Mounts</option><option v-for="mount in fileMounts" :key="readField(mount, 'Destination', 'destination')" :value="readField(mount, 'Destination', 'destination')">{{ readField(mount, 'Destination', 'destination') }} · {{ readField(mount, 'Type', 'type') || 'mount' }}</option></select><button class="button button-secondary trail-item" :disabled="fileLoading" @click="loadContainerFiles()">Refresh</button><label class="button button-secondary trail-item upload-button">Upload<input type="file" :disabled="fileBusy" @change="uploadContainerFile"></label></div>
      <form class="file-new-folder" @submit.prevent="createContainerFolder"><input v-model="newFolderName" class="control" placeholder="New folder name"><button class="button button-secondary trail-item" :disabled="fileBusy">Create folder</button></form>
      <div class="file-list" aria-live="polite"><div v-if="fileLoading" class="empty-state">Loading files…</div><div v-else-if="!sortedFileEntries.length" class="empty-state">This directory is empty.</div>
        <div v-for="entry in sortedFileEntries" :key="entry.path" class="file-row">
          <template v-if="renameTarget === entry.path"><input v-model="renameValue" class="control" @keyup.enter="saveFileRename"><button class="text-button" :disabled="fileBusy" @click="saveFileRename">Save</button><button class="text-button" @click="renameTarget = ''">Cancel</button></template>
          <template v-else-if="fileDeleteTarget === entry.path"><span class="file-name">Delete <strong>{{ entry.name }}</strong>?</span><button class="text-button danger-text" :disabled="fileBusy" @click="deleteContainerFile">Confirm</button><button class="text-button" @click="fileDeleteTarget = ''">Cancel</button></template>
          <template v-else><button class="file-entry-name" :class="{ 'file-directory': entry.isDir }" @click="openFileEntry(entry)"><span>{{ entry.isDir ? '▸' : entry.isLink ? '↗' : '·' }}</span>{{ entry.name }}</button><small>{{ entry.isDir ? 'Directory' : formatBytes(entry.size) }}</small><div class="row-actions"><button v-if="!entry.isLink && !entry.isDir" class="text-button" @click="downloadContainerFile(entry.path)">Download</button><button class="text-button" @click="beginFileRename(entry)">Rename</button><button class="text-button danger-text" @click="fileDeleteTarget = entry.path; renameTarget = ''">Delete</button></div></template>
        </div>
      </div>
      <p class="form-hint mount-warning">Writes and deletes affect mounted volumes and host bind-mount paths inside this container.</p>
      <div class="modal-actions"><button class="button button-secondary trail-item" @click="filesOpen = false">Close</button></div>
    </section></Transition>

    <Transition name="modal"><section v-if="inspectOpen" class="modal inspect-modal" role="dialog" aria-modal="true" aria-labelledby="inspect-title">
      <div class="modal-heading"><div><small>CONTAINER INSPECT</small><h2 id="inspect-title">{{ inspectTarget ? containerName(inspectTarget) : 'Container' }}</h2></div><button class="close-button" aria-label="Close" @click="inspectOpen = false">×</button></div>
      <div v-if="inspectLoading" class="empty-state">Loading container details…</div>
      <template v-else-if="inspectData"><div class="inspect-grid"><div><span>State</span><strong>{{ readField(inspectState, 'Status', 'status') || '-' }}</strong></div><div><span>Image</span><strong>{{ readField(inspectConfig, 'Image', 'image') || containerImage(inspectTarget || {}) }}</strong></div><div><span>Created</span><strong>{{ readField(inspectData, 'Created', 'created') || '-' }}</strong></div><div><span>Working directory</span><strong>{{ readField(inspectConfig, 'WorkingDir', 'workingDir') || '/' }}</strong></div></div>
        <div class="inspect-block"><small>Command</small><code>{{ inspectCommand }}</code></div>
        <div class="inspect-block"><small>Networks</small><div v-for="networkEntry in inspectNetworkEntries" :key="networkEntry[0]"><code>{{ networkEntry[0] }}</code><span>{{ readField(networkEntry[1], 'IPAddress', 'ipAddress') || '-' }}</span></div><span v-if="!inspectNetworkEntries.length" class="form-hint">No networks</span></div>
        <div class="inspect-block"><small>Mounts · host paths are visible</small><div v-for="mount in inspectMounts" :key="readField(mount, 'Destination', 'destination')"><code>{{ readField(mount, 'Source', 'source') || '-' }} → {{ readField(mount, 'Destination', 'destination') || '-' }}</code><span>{{ readField(mount, 'RW', 'rw') ? 'read/write' : 'read-only' }}</span></div><span v-if="!inspectMounts.length" class="form-hint">No mounts</span></div>
      </template>
      <form class="form-stack inspect-rename" @submit.prevent="saveContainerName"><label class="field"><span>Rename container</span><input v-model="renameContainerName" required maxlength="128"></label><button class="button button-secondary trail-item" :disabled="renameContainerBusy">{{ renameContainerBusy ? 'Saving…' : 'Rename' }}</button></form>
      <div class="modal-actions"><button class="button button-secondary trail-item" @click="inspectOpen = false">Close</button></div>
    </section></Transition>

    <Transition name="modal"><section v-if="networkOpen" class="modal network-modal" role="dialog" aria-modal="true" aria-labelledby="network-title">
      <div class="modal-heading"><div><small>PODMAN NETWORK</small><h2 id="network-title">{{ networkTarget ? readField(networkTarget, 'name', 'Name') : 'Connections' }}</h2></div><button class="close-button" aria-label="Close" @click="networkOpen = false">×</button></div>
      <div class="network-connect-row"><select v-model="networkContainerId" class="control"><option value="">Choose a container…</option><option v-for="item in networkAvailableContainers" :key="containerId(item)" :value="containerId(item)">{{ containerName(item) }}</option></select><button class="button button-primary trail-item" :disabled="!networkContainerId || networkBusy" @click="changeNetworkConnection(true, networkContainerId)">Connect</button></div>
      <div class="file-list"><div v-if="networkBusy" class="empty-state">Loading network…</div><div v-else-if="!networkAttachedContainers.length" class="empty-state">No connected containers.</div><div v-for="item in networkAttachedContainers" :key="readField(item, 'id', 'ID', 'Id')" class="file-row"><span class="file-name"><strong>{{ readField(item, 'Name', 'name') || containerName(containers.find(c => containerId(c) === String(readField(item, 'id', 'ID', 'Id'))) || {}) }}</strong><small class="sub-value">{{ String(readField(item, 'id', 'ID', 'Id') || '').slice(0, 12) }} · {{ readField(item, 'IPv4Address', 'ipv4_address') || 'No IPv4' }}</small></span><button class="text-button danger-text" :disabled="networkBusy" @click="changeNetworkConnection(false, String(readField(item, 'id', 'ID', 'Id') || ''))">Disconnect</button></div></div>
      <div class="modal-actions"><button class="button button-secondary trail-item" @click="networkOpen = false">Close</button></div>
    </section></Transition>

    <Transition name="toast"><div v-if="toast" class="toast-message" role="status" aria-live="polite">{{ toast }}</div></Transition>
  </div>
</template>
