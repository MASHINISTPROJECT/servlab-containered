<script setup lang="ts">
type ContainerRecord = Record<string, any>
type ConnectionState = 'loading' | 'online' | 'offline'
type TabKey = 'overview' | 'containers' | 'images' | 'volumes' | 'networks' | 'settings'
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
const containers = ref<ContainerRecord[]>([])
const images = ref<ContainerRecord[]>([])
const volumes = ref<ContainerRecord[]>([])
const networks = ref<ContainerRecord[]>([])
const resourceLoading = ref(false)
const resourceModal = ref<ResourceModalKind | null>(null)
const pendingRemoval = ref<{ kind: 'images' | 'volumes' | 'networks'; id: string; display: string } | null>(null)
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

function removeResource(kind: 'images' | 'volumes' | 'networks', item: ContainerRecord) {
  const id = String(readField(item, kind === 'images' ? 'Id' : 'Name', kind === 'images' ? 'ID' : 'name', 'id') || '')
  const display = kind === 'images' ? imageName(item) : id
  if (!id) return notify('Не удалось определить ресурс')
  pendingRemoval.value = { kind, id, display }
}

async function confirmResourceRemoval() {
  const pending = pendingRemoval.value
  if (!pending) return
  resourceBusy.value = `${pending.kind}:${pending.id}`
  try {
    await apiRequest(`/api/${pending.kind}/${encodeURIComponent(pending.id)}`, { method: 'DELETE' })
    pendingRemoval.value = null
    notify('Ресурс удалён')
    await refreshResources(pending.kind, true)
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

        <template v-if="activeTab === 'overview'">
          <section class="metric-grid" aria-label="Container summary">
            <article class="metric"><span>Total containers</span><strong>{{ containers.length }}</strong></article>
            <article class="metric"><span>Running</span><strong>{{ runningCount }}</strong></article>
            <article class="metric"><span>Stopped</span><strong>{{ stoppedCount }}</strong></article>
            <article class="metric"><span>Engine</span><strong class="metric-status">{{ connection === 'online' ? 'Online' : connection === 'loading' ? 'Checking' : 'Offline' }}</strong></article>
          </section>
          <section class="panel">
            <div class="panel-heading"><div><h2>Containers</h2><p>{{ containers.length }} managed</p></div><button class="text-button" @click="selectTab('containers')">View all</button></div>
            <div v-if="containers.length" class="table-scroll">
              <table class="data-table"><thead><tr><th>Name</th><th>Image</th><th>Status</th><th>Ports</th><th>Actions</th></tr></thead>
                <tbody><tr v-for="item in containers.slice(0, 6)" :key="containerId(item)">
                  <td><strong>{{ containerName(item) }}</strong><small class="sub-value">{{ containerId(item).slice(0, 12) }}</small></td>
                  <td class="mono">{{ containerImage(item) }}</td>
                  <td><span class="status-label" :class="`container-${containerState(item)}`">{{ containerStatus(item) }}</span></td>
                  <td class="mono">{{ portList(item) }}</td>
                  <td class="row-actions"><button v-if="!['running', 'paused'].includes(containerState(item))" class="text-button" :disabled="busyId === containerId(item)" @click="runAction(item, 'start')">Start</button><button v-else class="text-button" :disabled="busyId === containerId(item)" @click="runAction(item, 'stop')">Stop</button><button class="text-button" @click="openLogs(item)">Logs</button></td>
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
              <td><strong>{{ containerName(item) }}</strong><small class="sub-value">{{ containerId(item).slice(0, 12) }}</small></td>
              <td class="mono">{{ containerImage(item) }}</td><td><span class="status-label" :class="`container-${containerState(item)}`">{{ containerStatus(item) }}</span></td><td class="mono">{{ portList(item) }}</td><td>{{ createdAt(item) }}</td>
              <td class="row-actions"><button v-if="!['running', 'paused'].includes(containerState(item))" class="text-button" :disabled="busyId === containerId(item)" @click="runAction(item, 'start')">Start</button><button v-else class="text-button" :disabled="busyId === containerId(item)" @click="runAction(item, 'stop')">Stop</button><button class="text-button" :disabled="busyId === containerId(item)" @click="runAction(item, 'restart')">Restart</button><button class="text-button" @click="openLogs(item)">Logs</button></td>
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
            <tr v-for="network in networks" :key="readField(network, 'id', 'ID', 'name')"><td><strong>{{ readField(network, 'name', 'Name') }}</strong></td><td class="mono">{{ String(readField(network, 'id', 'ID') || '').slice(0, 12) }}</td><td>{{ readField(network, 'driver', 'Driver') || 'bridge' }}</td><td class="mono">{{ networkSubnets(network) }}</td><td>{{ readField(network, 'created', 'Created') ? new Date(readField(network, 'created', 'Created')).toLocaleDateString() : '-' }}</td><td><button class="text-button danger-text" :disabled="!!resourceBusy" @click="removeResource('networks', network)">Remove</button></td></tr>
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

    <Transition name="fade"><div v-if="createOpen || resourceModal || tokenOpen || logsOpen || pendingRemoval" class="modal-backdrop" @click.self="createOpen = false; resourceModal = null; tokenOpen = false; pendingRemoval = null; closeLogs()"></div></Transition>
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
      <form class="form-stack" @submit.prevent="createResource"><label class="field"><span>{{ resourceModal === 'image' ? 'Image reference' : 'Name' }}</span><input v-model="resourceName" required :placeholder="resourceModal === 'image' ? 'docker.io/library/nginx:latest' : resourceModal === 'volume' ? 'app-data' : 'app-network'"></label><div class="modal-actions"><button type="button" class="button button-secondary trail-item" @click="resourceModal = null">Cancel</button><button type="submit" class="button button-primary trail-item" :disabled="!!resourceBusy">{{ resourceBusy ? 'Working…' : 'Create' }}</button></div></form>
    </section></Transition>

    <Transition name="modal"><section v-if="tokenOpen" class="modal" role="dialog" aria-modal="true" aria-labelledby="token-title">
      <div class="modal-heading"><div><small>SETTINGS</small><h2 id="token-title">API token</h2></div><button class="close-button" aria-label="Close" @click="tokenOpen = false">×</button></div>
      <form class="form-stack" @submit.prevent="saveToken"><label class="field"><span>Bearer token</span><input v-model="token" type="password" autocomplete="off" placeholder="Paste token"></label><p class="form-hint">Stored in this browser. Requests use the same origin.</p><div class="modal-actions"><button type="button" class="button button-secondary trail-item" @click="tokenOpen = false">Cancel</button><button type="submit" class="button button-primary trail-item">Save</button></div></form>
    </section></Transition>

    <Transition name="modal"><section v-if="logsOpen" class="modal logs-modal" role="dialog" aria-modal="true" aria-labelledby="logs-title">
      <div class="modal-heading"><div><small>CONTAINER LOGS</small><h2 id="logs-title">{{ logTarget ? containerName(logTarget) : 'Logs' }}</h2><p class="form-hint">{{ logState === 'connected' ? 'Streaming' : logState === 'connecting' ? 'Connecting' : 'Disconnected' }}</p></div><button class="close-button" aria-label="Close" @click="closeLogs">×</button></div>
      <div class="log-output"><pre v-if="logs.length">{{ logs.join('') }}</pre><span v-else>Waiting for output</span></div><div class="modal-actions"><button class="button button-secondary trail-item" @click="closeLogs">Close</button></div>
    </section></Transition>

    <Transition name="modal"><section v-if="pendingRemoval" class="modal remove-modal" role="dialog" aria-modal="true" aria-labelledby="remove-title">
      <div class="modal-heading"><div><small>CONFIRM ACTION</small><h2 id="remove-title">Удалить ресурс?</h2></div><button class="close-button" aria-label="Закрыть" @click="pendingRemoval = null">×</button></div>
      <div class="remove-content"><strong>{{ pendingRemoval.display }}</strong><p>Это действие нельзя отменить.</p></div>
      <div class="modal-actions"><button class="button button-secondary trail-item" :disabled="!!resourceBusy" @click="pendingRemoval = null">Отмена</button><button class="button button-danger trail-item" :disabled="!!resourceBusy" @click="confirmResourceRemoval">{{ resourceBusy ? 'Удаление…' : 'Удалить' }}</button></div>
    </section></Transition>
    <Transition name="toast"><div v-if="toast" class="toast-message" role="status" aria-live="polite">{{ toast }}</div></Transition>
  </div>
</template>
