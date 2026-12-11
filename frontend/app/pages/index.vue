<script setup lang="ts">
type ContainerRecord = Record<string, any>
type ConnectionState = 'loading' | 'online' | 'offline'
type TabKey = 'overview' | 'containers' | 'images' | 'volumes' | 'networks' | 'settings'
type ResourceModalKind = 'image' | 'volume' | 'network'

const config = useRuntimeConfig()
const apiBase = String(config.public.apiBase || '').replace(/\/$/, '')
const token = ref('')
const activeTab = ref<TabKey>('overview')
const containers = ref<ContainerRecord[]>([])
const images = ref<ContainerRecord[]>([])
const volumes = ref<ContainerRecord[]>([])
const networks = ref<ContainerRecord[]>([])
const resourceLoading = ref(false)
const resourceModal = ref<ResourceModalKind | null>(null)
const resourceName = ref('')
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
  return String(readField(item, 'Image', 'image') || '—')
}
function containerStatus(item: ContainerRecord) {
  return String(readField(item, 'Status', 'status') || containerState(item))
}
function portList(item: ContainerRecord) {
  const ports = readField(item, 'Ports', 'ports')
  if (!Array.isArray(ports) || !ports.length) return '—'
  return ports.map((p: any) => {
    const host = p.HostPort ?? p.host_port
    const target = p.ContainerPort ?? p.container_port
    const protocol = p.Protocol ?? p.protocol ?? 'tcp'
    return host ? `${host}:${target}/${protocol}` : `${target}/${protocol}`
  }).join(', ')
}
function createdAt(item: ContainerRecord) {
  return String(readField(item, 'CreatedAt', 'createdAt', 'Created', 'created') || '—')
}

const runningCount = computed(() => containers.value.filter(c => ['running', 'paused'].includes(containerState(c))).length)
const stoppedCount = computed(() => containers.value.filter(c => !['running', 'paused'].includes(containerState(c))).length)
const pageTitle = computed(() => ({ overview: 'Overview', containers: 'Containers', images: 'Images', volumes: 'Volumes', networks: 'Networks', settings: 'Settings' })[activeTab.value])
const pageDescription = computed(() => ({
  overview: 'A clear view of your local container environment.',
  containers: 'Monitor and manage your container workloads.',
  images: 'Browse local images and pull from a registry.',
  volumes: 'Manage persistent storage for your workloads.',
  networks: 'Inspect and configure container networks.',
  settings: 'Configure the connection to your Podman engine.',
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
  if (init.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
  const response = await fetch(`${apiBase}${path}`, { ...init, headers })
  if (!response.ok) {
    const body = await response.json().catch(() => ({}))
    const message = body.error || `${response.status} ${response.statusText}`
    throw new Error(message)
  }
  if (response.status === 204) return null
  return response.json()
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
  activeTab.value = tab
  refreshActive()
}

function refreshActive() {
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
}

async function createResource() {
  const kind = resourceModal.value
  const value = resourceName.value.trim()
  if (!kind || !value) return notify(kind === 'image' ? 'Укажите образ' : 'Укажите имя')
  resourceBusy.value = `create:${kind}`
  try {
    if (kind === 'image') {
      await apiRequest('/api/images/pull', { method: 'POST', body: JSON.stringify({ image: value }) })
    } else {
      await apiRequest(`/api/${kind}s`, { method: 'POST', body: JSON.stringify({ name: value }) })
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

async function removeResource(kind: 'images' | 'volumes' | 'networks', item: ContainerRecord) {
  const id = String(readField(item, kind === 'images' ? 'Id' : 'Name', kind === 'images' ? 'ID' : 'name', 'id') || '')
  const display = kind === 'images' ? imageName(item) : id
  if (!id || !window.confirm(`Удалить ${display}?`)) return
  resourceBusy.value = `${kind}:${id}`
  try {
    await apiRequest(`/api/${kind}/${encodeURIComponent(id)}`, { method: 'DELETE' })
    notify('Удалено')
    await refreshResources(kind, true)
  } catch (error: any) {
    notify(error?.message || 'Не удалось удалить')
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
  if (!Array.isArray(values) || !values.length) return '—'
  return values.map((subnet: any) => subnet.Subnet ?? subnet.subnet ?? subnet.CIDR ?? subnet.cidr ?? '—').join(', ')
}
function formatBytes(value: any) {
  const bytes = Number(value || 0)
  if (!bytes) return '—'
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

async function runAction(item: ContainerRecord, action: 'start' | 'stop' | 'restart') {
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

onMounted(() => {
  token.value = localStorage.getItem('servlab-token') || ''
  refreshActive()
  refreshTimer = window.setInterval(() => refreshActive(), 15000)
})
onBeforeUnmount(() => {
  if (toastTimer) clearTimeout(toastTimer)
  if (refreshTimer) window.clearInterval(refreshTimer)
  if (socket) socket.close()
})
</script>

<template>
  <div class="app-shell">
    <aside class="sidebar">
      <div class="brand-lockup">
        <img class="brand-logo" src="/servnix-logo.png" alt="Servnix logo">
        <div class="brand-copy"><strong>servlab</strong><small>CONTAINERED</small></div>
      </div>

      <div class="workspace-label">WORKSPACE</div>
      <nav class="main-nav" aria-label="Main navigation">
        <a class="nav-link" :class="{ active: activeTab === 'overview' }" href="#overview" @click.prevent="selectTab('overview')"><AppIcon name="dashboard" /><span>Overview</span></a>
        <a class="nav-link" :class="{ active: activeTab === 'containers' }" href="#containers" @click.prevent="selectTab('containers')"><AppIcon name="box" /><span>Containers</span><span class="nav-count">{{ containers.length }}</span></a>
        <a class="nav-link" :class="{ active: activeTab === 'images' }" href="#images" @click.prevent="selectTab('images')"><AppIcon name="photo" /><span>Images</span><span class="nav-count">{{ images.length || '' }}</span></a>
        <a class="nav-link" :class="{ active: activeTab === 'volumes' }" href="#volumes" @click.prevent="selectTab('volumes')"><AppIcon name="database" /><span>Volumes</span><span class="nav-count">{{ volumes.length || '' }}</span></a>
        <a class="nav-link" :class="{ active: activeTab === 'networks' }" href="#networks" @click.prevent="selectTab('networks')"><AppIcon name="network" /><span>Networks</span><span class="nav-count">{{ networks.length || '' }}</span></a>
        <button class="nav-link nav-button" :class="{ active: activeTab === 'settings' }" type="button" @click="selectTab('settings')"><AppIcon name="settings" /><span>Settings</span></button>
      </nav>

      <div class="sidebar-bottom">
        <div class="sidebar-help"><div class="help-icon"><AppIcon name="info" /></div><div><strong>Need a hand?</strong><span>Read the quick guide</span></div><AppIcon name="chevron" /></div>
        <button class="profile-button" type="button" @click="tokenOpen = true">
          <div class="profile-avatar">SL</div>
          <div class="profile-text"><strong>Local instance</strong><span>Administrator</span></div>
          <AppIcon name="dots" class="profile-more" />
        </button>
      </div>
    </aside>

    <main class="main-content">
      <header class="topbar">
        <div class="breadcrumbs"><span>Workspace</span><AppIcon name="chevron" /><strong>{{ pageTitle }}</strong></div>
        <div class="topbar-right">
          <div class="connection-pill" :class="`connection-${connection}`"><span class="status-dot"></span><span>{{ connection === 'online' ? 'Podman connected' : connection === 'loading' ? 'Connecting…' : 'API disconnected' }}</span></div>
          <button class="icon-button" title="Refresh containers" aria-label="Refresh containers" @click="refreshContainers()"><AppIcon name="refresh" :class="{ spinning: loading }" /></button>
          <button class="icon-button" title="API token" aria-label="API token settings" @click="tokenOpen = true"><AppIcon name="key" /></button>
          <div class="topbar-avatar">S</div>
        </div>
      </header>

      <div class="page-wrap">
        <section class="page-heading">
          <div>
            <div class="eyebrow"><span class="eyebrow-line"></span> INFRASTRUCTURE</div>
            <h1>{{ pageTitle }}<span class="title-period">.</span></h1>
            <p class="page-subtitle">{{ pageDescription }}</p>
          </div>
          <button v-if="activeTab === 'overview' || activeTab === 'containers'" class="primary-button" @click="createOpen = true"><AppIcon name="plus" /><span>New container</span></button>
          <button v-else-if="activeTab === 'images'" class="primary-button" @click="openResourceModal('image')"><AppIcon name="plus" /><span>Pull image</span></button>
          <button v-else-if="activeTab === 'volumes'" class="primary-button" @click="openResourceModal('volume')"><AppIcon name="plus" /><span>New volume</span></button>
          <button v-else-if="activeTab === 'networks'" class="primary-button" @click="openResourceModal('network')"><AppIcon name="plus" /><span>New network</span></button>
        </section>

        <div v-if="connection === 'offline'" class="connection-banner"><span class="banner-icon"><AppIcon name="alert" /></span><div><strong>Podman API is not connected</strong><p>Check the server and API token to load your resources.</p></div><button class="small-outline-button" @click="tokenOpen = true">Configure connection</button></div>

        <section v-if="activeTab === 'overview' || activeTab === 'containers'" class="stats-grid" aria-label="Container summary">
          <article class="stat-card">
            <div class="stat-top"><span class="stat-label">TOTAL CONTAINERS</span><span class="stat-icon blue-icon"><AppIcon name="box" /></span></div>
            <div class="stat-value">{{ containers.length.toString().padStart(2, '0') }}</div>
            <div class="stat-foot"><span class="stat-foot-dot blue-dot"></span><span>Managed by ServLab</span></div>
          </article>
          <article class="stat-card">
            <div class="stat-top"><span class="stat-label">RUNNING</span><span class="stat-icon green-icon"><AppIcon name="play" /></span></div>
            <div class="stat-value">{{ runningCount.toString().padStart(2, '0') }}</div>
            <div class="stat-foot"><span class="stat-foot-dot green-dot"></span><span>Active workloads</span></div>
          </article>
          <article class="stat-card">
            <div class="stat-top"><span class="stat-label">STOPPED</span><span class="stat-icon gray-icon"><AppIcon name="stop" /></span></div>
            <div class="stat-value">{{ stoppedCount.toString().padStart(2, '0') }}</div>
            <div class="stat-foot"><span class="stat-foot-dot gray-dot"></span><span>Ready to start</span></div>
          </article>
          <article class="stat-card health-card">
            <div class="stat-top"><span class="stat-label">ENGINE STATUS</span><span class="stat-icon" :class="connection === 'online' ? 'green-icon' : 'gray-icon'"><AppIcon name="check" /></span></div>
            <div class="health-value"><span class="health-orb" :class="`orb-${connection}`"></span>{{ connection === 'online' ? 'Operational' : connection === 'loading' ? 'Connecting' : 'Unavailable' }}</div>
            <div class="stat-foot"><span>Podman API · local socket</span></div>
          </article>
        </section>

        <section v-if="activeTab === 'overview'" class="overview-grid">
          <article class="overview-card engine-overview">
            <div class="overview-card-head"><div><div class="section-eyebrow">ENGINE CONNECTION</div><h2>Podman engine</h2></div><span class="engine-state"><i :class="`orb-${connection}`"></i>{{ connection === 'online' ? 'Connected' : connection === 'loading' ? 'Checking' : 'Disconnected' }}</span></div>
            <div class="engine-detail"><span class="engine-detail-icon"><AppIcon name="server" /></span><div><strong>Local Podman socket</strong><small>API health check {{ connection === 'online' ? 'passed' : 'not available' }}</small></div></div>
            <div class="engine-divider"></div>
            <div class="overview-mini-stats"><div><span>Images</span><strong>{{ images.length || '—' }}</strong></div><div><span>Volumes</span><strong>{{ volumes.length || '—' }}</strong></div><div><span>Networks</span><strong>{{ networks.length || '—' }}</strong></div></div>
            <button class="overview-link" @click="selectTab('settings')">Connection settings <AppIcon name="arrow" /></button>
          </article>
          <article class="overview-card recent-card">
            <div class="overview-card-head"><div><div class="section-eyebrow">YOUR WORKLOADS</div><h2>Recent containers</h2></div><button class="subtle-link" @click="selectTab('containers')">View all <AppIcon name="arrow" /></button></div>
            <div v-if="containers.length" class="recent-list"><div v-for="item in containers.slice(0, 4)" :key="containerId(item)" class="recent-row"><span class="recent-cube"><AppIcon name="box" /></span><div class="recent-name"><strong>{{ containerName(item) }}</strong><span>{{ containerImage(item) }}</span></div><span class="state-badge compact-state" :class="`state-${containerState(item)}`"><span></span>{{ containerState(item) }}</span></div></div>
            <div v-else class="recent-empty"><span>No managed workloads yet</span><button @click="createOpen = true">Create your first container <AppIcon name="arrow" /></button></div>
          </article>
          <article class="overview-quick-card"><div><div class="section-eyebrow">QUICK ACTION</div><h3>Start with an image</h3><p>Pull a container image from a registry, then launch it in your homelab.</p></div><button class="secondary-button" @click="selectTab('images')">Browse images <AppIcon name="arrow" /></button></article>
        </section>

        <section v-if="activeTab === 'images'" class="container-panel resource-panel">
          <div class="panel-heading"><div><h2>Local images <span class="table-count">{{ images.length }}</span></h2><p>Images available to create containers.</p></div><button class="text-button" @click="refreshResources('images')"><AppIcon name="refresh" :class="{ spinning: resourceLoading }" />Refresh</button></div>
          <div class="table-scroll"><table class="container-table resource-table"><thead><tr><th>IMAGE</th><th>IMAGE ID</th><th>SIZE</th><th>CONTAINERS</th><th>CREATED</th><th></th></tr></thead><tbody><tr v-for="image in images" :key="readField(image, 'Id', 'ID', 'id')"><td><div class="resource-title"><span class="resource-symbol"><AppIcon name="photo" /></span><strong>{{ imageName(image) }}</strong></div></td><td><span class="mono-value">{{ String(readField(image, 'Id', 'ID', 'id') || '').slice(0, 12) }}</span></td><td>{{ formatBytes(readField(image, 'Size', 'size')) }}</td><td>{{ readField(image, 'Containers', 'containers') ?? 0 }}</td><td>{{ readField(image, 'Created', 'created') ? new Date(Number(readField(image, 'Created', 'created')) * 1000).toLocaleDateString() : '—' }}</td><td><button class="row-action danger-action" title="Remove image" :disabled="!!resourceBusy" @click="removeResource('images', image)"><AppIcon name="trash" /></button></td></tr></tbody></table><div v-if="!images.length" class="resource-empty"><span class="empty-resource-icon"><AppIcon name="photo" /></span><h3>No local images</h3><p>Pull an image from a registry to get started.</p><button class="primary-button" @click="openResourceModal('image')">Pull image</button></div></div>
          <div class="table-footer"><span>{{ images.length }} local image{{ images.length === 1 ? '' : 's' }}</span><span>Storage managed by Podman</span></div>
        </section>

        <section v-if="activeTab === 'volumes'" class="container-panel resource-panel">
          <div class="panel-heading"><div><h2>Persistent volumes <span class="table-count">{{ volumes.length }}</span></h2><p>Storage that persists beyond a container's lifecycle.</p></div><button class="text-button" @click="refreshResources('volumes')"><AppIcon name="refresh" :class="{ spinning: resourceLoading }" />Refresh</button></div>
          <div class="table-scroll"><table class="container-table resource-table"><thead><tr><th>VOLUME</th><th>DRIVER</th><th>MOUNT POINT</th><th>MOUNTS</th><th>CREATED</th><th></th></tr></thead><tbody><tr v-for="volume in volumes" :key="readField(volume, 'Name', 'name')"><td><div class="resource-title"><span class="resource-symbol"><AppIcon name="database" /></span><strong>{{ readField(volume, 'Name', 'name') }}</strong></div></td><td>{{ readField(volume, 'Driver', 'driver') || 'local' }}</td><td><span class="mono-value mountpoint">{{ readField(volume, 'Mountpoint', 'mountpoint') || '—' }}</span></td><td>{{ readField(volume, 'MountCount', 'mountCount') ?? 0 }}</td><td>{{ readField(volume, 'CreatedAt', 'createdAt') ? new Date(readField(volume, 'CreatedAt', 'createdAt')).toLocaleDateString() : '—' }}</td><td><button class="row-action danger-action" title="Remove volume" :disabled="!!resourceBusy" @click="removeResource('volumes', volume)"><AppIcon name="trash" /></button></td></tr></tbody></table><div v-if="!volumes.length" class="resource-empty"><span class="empty-resource-icon"><AppIcon name="database" /></span><h3>No volumes created</h3><p>Create persistent storage for your containers.</p><button class="primary-button" @click="openResourceModal('volume')">New volume</button></div></div>
          <div class="table-footer"><span>{{ volumes.length }} volumes</span><span>Volumes are not removed with containers</span></div>
        </section>

        <section v-if="activeTab === 'networks'" class="container-panel resource-panel">
          <div class="panel-heading"><div><h2>Container networks <span class="table-count">{{ networks.length }}</span></h2><p>Connectivity between containers and external networks.</p></div><button class="text-button" @click="refreshResources('networks')"><AppIcon name="refresh" :class="{ spinning: resourceLoading }" />Refresh</button></div>
          <div class="table-scroll"><table class="container-table resource-table"><thead><tr><th>NETWORK</th><th>ID</th><th>DRIVER</th><th>SUBNETS</th><th>CREATED</th><th></th></tr></thead><tbody><tr v-for="network in networks" :key="readField(network, 'id', 'ID', 'name')"><td><div class="resource-title"><span class="resource-symbol"><AppIcon name="network" /></span><strong>{{ readField(network, 'name', 'Name') }}</strong></div></td><td><span class="mono-value">{{ String(readField(network, 'id', 'ID') || '').slice(0, 12) }}</span></td><td>{{ readField(network, 'driver', 'Driver') || 'bridge' }}</td><td><span class="mono-value">{{ networkSubnets(network) }}</span></td><td>{{ readField(network, 'created', 'Created') ? new Date(readField(network, 'created', 'Created')).toLocaleDateString() : '—' }}</td><td><button class="row-action danger-action" title="Remove network" :disabled="!!resourceBusy" @click="removeResource('networks', network)"><AppIcon name="trash" /></button></td></tr></tbody></table><div v-if="!networks.length" class="resource-empty"><span class="empty-resource-icon"><AppIcon name="network" /></span><h3>No custom networks</h3><p>Create an isolated network for your workloads.</p><button class="primary-button" @click="openResourceModal('network')">New network</button></div></div>
          <div class="table-footer"><span>{{ networks.length }} networks</span><span>Default Podman networks are included</span></div>
        </section>

        <section v-if="activeTab === 'settings'" class="settings-grid">
          <article class="settings-card"><div class="settings-card-heading"><div><div class="section-eyebrow">CONNECTION</div><h2>Podman API</h2><p>Manage the credentials used by this browser.</p></div><span class="engine-state"><i :class="`orb-${connection}`"></i>{{ connection === 'online' ? 'Connected' : connection === 'loading' ? 'Checking' : 'Disconnected' }}</span></div><div class="setting-row"><div><strong>Bearer token</strong><span>{{ token ? 'Token stored in this browser' : 'No token configured' }}</span></div><button class="secondary-button" @click="tokenOpen = true">{{ token ? 'Change token' : 'Add token' }}</button></div><div class="setting-row"><div><strong>API endpoint</strong><span class="mono-value">{{ apiBase || 'Same origin · /api' }}</span></div><span class="setting-tag">LOCAL</span></div><div class="setting-row"><div><strong>Auto refresh</strong><span>Resource data refreshes every 15 seconds.</span></div><span class="setting-tag">15 SEC</span></div><div class="settings-note"><span><AppIcon name="info" /></span><p>Containers created here are labeled <code>io.servlab.managed=true</code> and appear in the managed container list.</p></div></article>
          <article class="settings-card appearance-card"><div class="section-eyebrow">APPEARANCE</div><h2>Interface theme</h2><p>ServLab uses a low-glare dark palette with a blue accent.</p><div class="theme-preview"><div class="theme-swatch"><span></span><span></span><span></span></div><div><strong>Midnight</strong><small>Background #0A0A0A · Accent #1E8AFF</small></div><span class="selected-check"><AppIcon name="check" /></span></div><div class="settings-note"><span><AppIcon name="check" /></span><p>Theme colors follow the current Servnix visual identity.</p></div></article>
          <article class="settings-card api-card"><div class="section-eyebrow">API REFERENCE</div><h2>Available endpoints</h2><div class="endpoint-list"><div><b>GET</b><code>/api/containers</code></div><div><b>POST</b><code>/api/containers</code></div><div><b>GET</b><code>/api/images</code></div><div><b>POST</b><code>/api/images/pull</code></div><div><b>GET</b><code>/api/volumes</code></div><div><b>GET</b><code>/api/networks</code></div></div></article>
        </section>

        <section v-if="activeTab === 'containers'" class="container-panel">
          <div class="panel-heading">
            <div><h2>All containers <span class="table-count">{{ filteredContainers.length }}</span></h2><p>A live view of your managed containers.</p></div>
            <button class="text-button" @click="refreshContainers()"><AppIcon name="refresh" :class="{ spinning: loading }" />Refresh</button>
          </div>
          <div class="table-toolbar">
            <label class="search-field"><AppIcon name="search" /><input v-model="query" type="search" placeholder="Search containers…"><kbd>⌘ K</kbd></label>
            <div class="toolbar-right"><span class="filter-caption">Filter</span><select v-model="statusFilter" aria-label="Filter by status"><option value="all">All statuses</option><option value="running">Running</option><option value="stopped">Stopped</option></select><button class="filter-button" title="More filters"><AppIcon name="adjustments" /></button></div>
          </div>

          <div v-if="connection === 'offline' && !token" class="inline-notice"><span class="notice-symbol">!</span><div><strong>API token required</strong><p>Connect to your local ServLab API to load containers.</p></div><button class="small-outline-button" @click="tokenOpen = true">Configure token</button></div>
          <div class="table-scroll">
            <table class="container-table">
              <thead><tr><th>CONTAINER</th><th>IMAGE</th><th>STATUS</th><th>PORTS</th><th>CREATED</th><th><span class="sr-only">Actions</span></th></tr></thead>
              <tbody v-if="filteredContainers.length">
                <tr v-for="item in filteredContainers" :key="containerId(item)">
                  <td><div class="container-cell"><div class="container-glyph"><AppIcon name="box" /></div><div class="container-info"><strong>{{ containerName(item) }}</strong><span>{{ containerId(item).slice(0, 12) }}</span></div></div></td>
                  <td><span class="image-name"><span class="image-cube"><AppIcon name="photo" /></span>{{ containerImage(item) }}</span></td>
                  <td><span class="state-badge" :class="`state-${containerState(item)}`"><span></span>{{ containerStatus(item) }}</span></td>
                  <td><span class="port-value">{{ portList(item) }}</span></td>
                  <td><span class="created-value">{{ createdAt(item) }}</span></td>
                  <td><div class="row-actions">
                    <button v-if="!['running', 'paused'].includes(containerState(item))" class="row-action play-action" title="Start" :disabled="busyId === containerId(item)" @click="runAction(item, 'start')"><AppIcon name="play" /></button>
                    <button v-else class="row-action" title="Stop" :disabled="busyId === containerId(item)" @click="runAction(item, 'stop')"><AppIcon name="stop" /></button>
                    <button class="row-action" title="Restart" :disabled="busyId === containerId(item)" @click="runAction(item, 'restart')"><AppIcon name="refresh" /></button>
                    <button class="row-action" title="View logs" @click="openLogs(item)"><AppIcon name="file" /></button>
                  </div></td>
                </tr>
              </tbody>
            </table>
            <div v-if="!filteredContainers.length" class="empty-state">
              <div class="empty-visual"><div class="empty-ring ring-one"></div><div class="empty-ring ring-two"></div><div class="empty-cube"><AppIcon name="box" /></div></div>
              <h3>{{ query || statusFilter !== 'all' ? 'No matching containers' : 'Nothing running yet' }}</h3>
              <p>{{ query || statusFilter !== 'all' ? 'Try adjusting your search or filter.' : 'Create your first managed container to see it here.' }}</p>
              <button v-if="!query && statusFilter === 'all'" class="primary-button empty-create" @click="createOpen = true"><AppIcon name="plus" />New container</button>
            </div>
          </div>
          <div class="table-footer"><span>Showing <strong>{{ filteredContainers.length }}</strong> of <strong>{{ containers.length }}</strong> containers</span><span class="live-label"><span class="live-dot"></span> Live updates every 15 sec</span></div>
        </section>

        <footer class="page-footer"><span>ServLab Containered <span class="footer-version">v0.1.0</span></span><span>Built for your homelab <span class="footer-heart">♥</span></span></footer>
      </div>
    </main>

    <Transition name="fade"><div v-if="createOpen || resourceModal || tokenOpen || logsOpen" class="modal-backdrop" @click.self="createOpen = false; resourceModal = null; tokenOpen = false; closeLogs()"></div></Transition>
    <Transition name="modal"><section v-if="createOpen" class="modal-card create-modal" role="dialog" aria-modal="true" aria-labelledby="create-title">
      <div class="modal-header"><div><div class="modal-kicker">NEW WORKLOAD</div><h2 id="create-title">Create container</h2><p>Configure an image and basic resource limits.</p></div><button class="modal-close" aria-label="Close" @click="createOpen = false">×</button></div>
      <form class="modal-form" @submit.prevent="createContainer">
        <label class="form-field"><span>Container image <b>*</b></span><input v-model="createForm.image" required placeholder="e.g. docker.io/library/nginx:latest"><small>Use a fully qualified image name when possible.</small></label>
        <label class="form-field"><span>Name</span><input v-model="createForm.name" placeholder="my-container"></label>
        <label class="form-field"><span>Port mappings</span><input v-model="createForm.ports" placeholder="8080:80/tcp, 8443:443/tcp"><small>Host:container/protocol · comma separated</small></label>
        <div class="form-grid"><label class="form-field"><span>Memory limit <i>MB</i></span><input v-model="createForm.memoryMb" type="number" min="1" placeholder="512"></label><label class="form-field"><span>CPU limit <i>cores</i></span><input v-model="createForm.cpuCores" type="number" min="0.1" step="0.1" placeholder="1.0"></label></div>
        <div class="managed-note"><span><AppIcon name="check" /></span><p>This container will be marked as managed by <strong>ServLab</strong>.</p></div>
        <div class="modal-actions"><button type="button" class="secondary-button" @click="createOpen = false">Cancel</button><button type="submit" class="primary-button">Create container <AppIcon name="arrow" /></button></div>
      </form>
    </section></Transition>

    <Transition name="modal"><section v-if="resourceModal" class="modal-card token-modal" role="dialog" aria-modal="true" aria-labelledby="resource-title">
      <div class="modal-header"><div><div class="modal-kicker">{{ resourceModal === 'image' ? 'IMAGE REGISTRY' : 'PODMAN RESOURCE' }}</div><h2 id="resource-title">{{ resourceModal === 'image' ? 'Pull image' : resourceModal === 'volume' ? 'Create volume' : 'Create network' }}</h2><p>{{ resourceModal === 'image' ? 'Download an image from a container registry.' : 'Add a resource to your local Podman engine.' }}</p></div><button class="modal-close" aria-label="Close" @click="resourceModal = null">×</button></div>
      <form class="modal-form" @submit.prevent="createResource"><label class="form-field"><span>{{ resourceModal === 'image' ? 'Image reference' : 'Name' }} <b>*</b></span><input v-model="resourceName" required :placeholder="resourceModal === 'image' ? 'docker.io/library/nginx:latest' : resourceModal === 'volume' ? 'app-data' : 'app-network'"></label><div v-if="resourceModal === 'network'" class="settings-note modal-hint"><span><AppIcon name="info" /></span><p>Creates a bridge network using Podman's default network settings.</p></div><div class="modal-actions"><button type="button" class="secondary-button" @click="resourceModal = null">Cancel</button><button type="submit" class="primary-button" :disabled="!!resourceBusy">{{ resourceBusy ? 'Working…' : resourceModal === 'image' ? 'Pull image' : 'Create resource' }} <AppIcon name="arrow" /></button></div></form>
    </section></Transition>

    <Transition name="modal"><section v-if="tokenOpen" class="modal-card token-modal" role="dialog" aria-modal="true" aria-labelledby="token-title">
      <div class="modal-header"><div><div class="modal-kicker">CONNECTION</div><h2 id="token-title">API access token</h2><p>Paste the Bearer token printed when ServLab started.</p></div><button class="modal-close" aria-label="Close" @click="tokenOpen = false">×</button></div>
      <form class="modal-form" @submit.prevent="saveToken"><label class="form-field"><span>Bearer token</span><input v-model="token" type="password" autocomplete="off" placeholder="Paste token…"></label><div class="managed-note blue-note"><span><AppIcon name="info" /></span><p>Saved in this browser only. API requests stay on the same origin.</p></div><div class="modal-actions"><button type="button" class="secondary-button" @click="tokenOpen = false">Cancel</button><button type="submit" class="primary-button">Save &amp; connect <AppIcon name="arrow" /></button></div></form>
    </section></Transition>

    <Transition name="modal"><section v-if="logsOpen" class="modal-card logs-modal" role="dialog" aria-modal="true" aria-labelledby="logs-title">
      <div class="modal-header logs-header"><div><div class="modal-kicker">CONTAINER OUTPUT</div><h2 id="logs-title">{{ logTarget ? containerName(logTarget) : 'Logs' }}</h2><p><span class="log-connection-dot" :class="`log-${logState}`"></span>{{ logState === 'connected' ? 'Streaming live' : logState === 'connecting' ? 'Connecting to log stream…' : 'Stream disconnected' }}</p></div><button class="modal-close" aria-label="Close" @click="closeLogs">×</button></div>
      <div class="log-output"><pre v-if="logs.length">{{ logs.join('') }}</pre><div v-else class="log-empty">Waiting for log output<span class="cursor-blink">_</span></div></div>
      <div class="log-footer"><span>WebSocket stream</span><button class="secondary-button" @click="closeLogs">Close</button></div>
    </section></Transition>

    <Transition name="toast"><div v-if="toast" class="toast-message"><span class="toast-check"><AppIcon name="check" /></span>{{ toast }}</div></Transition>
  </div>
</template>
