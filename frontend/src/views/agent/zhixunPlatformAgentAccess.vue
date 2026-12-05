<template>
  <div v-if="enabled && (!approvalPage || canReview)" :class="{ 'platform-review-page': approvalPage }">
    <div v-if="!approvalPage" class="platform-entry">
      <t-button class="platform-action" variant="outline" size="small" @click="open('catalog')">
        平台智能体
      </t-button>
      <RouterLink v-if="auth.isSystemAdmin" class="platform-link" to="/platform/system/agent-access">权限审批</RouterLink>
      <RouterLink v-if="canReview" class="platform-link" to="/platform/tenant/agent-access">智能体分配</RouterLink>
    </div>
    <h2 v-if="approvalPage">{{ mode === 'assignment' ? '智能体分配' : '智能体权限审批' }}</h2>
    <div v-if="tenantPage" class="platform-entry">
      <t-button variant="outline" :disabled="mode === 'assignment'" @click="open('assignment')">智能体分配</t-button>
      <t-button variant="outline" :disabled="mode === 'review'" @click="open('review')">权限审批</t-button>
    </div>
    <component :is="approvalPage ? 'section' : 't-dialog'" v-model:visible="visible"
      v-bind="approvalPage ? {} : { header: '平台智能体', width: '720px', footer: false }">
      <div class="platform-panel" :aria-busy="busy">
        <p v-if="error" role="alert">{{ error }}</p>
        <p v-if="busy && !agents.length && !requests.length" role="status">加载中</p>
        <template v-if="mode === 'catalog'">
          <p v-if="!busy && !agents.length && !error">暂无已发布的智能体</p>
          <section v-for="agent in agents" :key="agent.id" class="platform-row">
            <div class="platform-summary">
              <h3>{{ agent.name }}</h3>
              <p v-if="agent.description">{{ agent.description }}</p>
            </div>
            <span class="platform-status">{{ platformAgentStatus(agent) }}</span>
            <t-button v-if="!agent.authorized && agent.request_status !== 'pending'" class="platform-action"
              variant="outline" size="small" :disabled="busy" @click="selectRequest(agent.id)">申请使用</t-button>
            <form v-if="selected === agent.id" class="platform-form" @submit.prevent="submitRequest(agent.id)">
              <label :for="`platform-reason-${agent.id}`">申请理由（选填）</label>
              <t-textarea :id="`platform-reason-${agent.id}`" v-model="reason" :maxlength="1000" />
              <t-button class="platform-action" variant="outline" type="submit" :disabled="busy">提交申请</t-button>
            </form>
          </section>
        </template>
        <template v-else-if="mode === 'assignment'">
          <p v-if="!busy && !assignments.length && !error">暂无已发布的智能体</p>
          <section v-for="agent in assignments" :key="agent.id" class="platform-row">
            <div class="platform-summary">
              <h3>{{ agent.name }}</h3>
              <p v-if="agent.description">{{ agent.description }}</p>
            </div>
            <div class="platform-entry">
              <span v-if="!roles.length && !agent.role_grants.length">暂无可分配角色</span>
              <t-checkbox v-for="role in roleOptions(agent)" :key="role.key"
                :checked="agent.role_grants.includes(role.key)"
                :disabled="busy || (!agent.published && !agent.role_grants.includes(role.key))"
                @change="setGrant(agent.id, role.key, $event === true)">{{ role.label }}</t-checkbox>
            </div>
          </section>
        </template>
        <template v-else>
          <p v-if="!busy && !requests.length && !error">暂无申请</p>
          <section v-for="request in requests" :key="request.id" class="platform-row">
            <div class="platform-summary">
              <h3>{{ request.agent_name || request.agent_id }}</h3>
              <p>申请人 {{ request.user_id }} · 空间 {{ request.tenant_id }}</p>
              <p v-if="request.reason">{{ request.reason }}</p>
              <p v-if="request.review_note">审批意见 {{ request.review_note }}</p>
            </div>
            <span class="platform-status">{{ requestStatus(request) }}</span>
            <div v-if="request.status === 'pending'" class="platform-form">
              <label :for="`platform-note-${request.id}`">审批意见（选填）</label>
              <t-textarea :id="`platform-note-${request.id}`" v-model="notes[request.id]" :maxlength="1000" />
              <div class="platform-entry">
                <t-button class="platform-action" variant="outline" :disabled="busy"
                  @click="review(request.id, 'approved')">通过</t-button>
                <t-button class="platform-action" variant="outline" :disabled="busy"
                  @click="review(request.id, 'rejected')">拒绝</t-button>
              </div>
            </div>
            <t-button v-if="request.granted" class="platform-action" variant="outline" :disabled="busy"
              @click="revoke(request.id)">撤销授权</t-button>
          </section>
          <div v-if="offset || hasMore" class="platform-entry platform-pages">
            <t-button class="platform-action" variant="outline" :disabled="busy || offset === 0"
              @click="load(offset - pageSize)">上一页</t-button>
            <t-button class="platform-action" variant="outline" :disabled="busy || !hasMore"
              @click="load(offset + pageSize)">下一页</t-button>
          </div>
        </template>
      </div>
    </component>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { useOrganizationStore } from '@/stores/organization'
import {
  listAgentAccessRequests, listPlatformAgents, platformAgentsEnabled, platformAgentStatus,
  requestPlatformAgent, reviewAgentAccessRequest, revokeAgentAccessRequest,
  changeTenantRoleGrant, listTenantPlatformAgents, listTenantRoles,
  type AgentAccessRequest, type PlatformAgent, type TenantPlatformAgent, type TenantRole,
} from '@/api/zhixunPlatformAgents'

const props = defineProps<{ approvalPage?: boolean; tenantPage?: boolean }>()
const auth = useAuthStore()
const canReview = computed(() => auth.isSystemAdmin || auth.hasRole('admin'))
const reviewScope = computed(() => auth.isSystemAdmin ? 'admin' : 'tenant-admin')
const organization = useOrganizationStore()
const enabled = ref(false)
const visible = ref(false)
type Mode = 'catalog' | 'review' | 'assignment'
const mode = ref<Mode>('catalog')
const assignments = ref<TenantPlatformAgent[]>([])
const roles = ref<TenantRole[]>([])
const busy = ref(false)
const error = ref('')
const agents = ref<PlatformAgent[]>([])
const requests = ref<AgentAccessRequest[]>([])
const notes = reactive<Record<string, string>>({})
const selected = ref('')
const reason = ref('')
const pageSize = 20
const offset = ref(0)
const hasMore = ref(false)
let generation = 0

onMounted(async () => {
  if (!auth.isLiteMode) enabled.value = await platformAgentsEnabled().catch(() => false)
  if (enabled.value && props.approvalPage && canReview.value) open(props.tenantPage ? 'assignment' : 'review')
})

watch(() => [auth.user?.id, auth.effectiveTenantId, reviewScope.value, canReview.value, props.approvalPage, props.tenantPage], () => {
  visible.value = false
  reset()
  if (enabled.value && props.approvalPage && canReview.value) open(props.tenantPage ? 'assignment' : 'review')
})

function reset() {
  generation++
  busy.value = false
  agents.value = []
  assignments.value = []
  roles.value = []
  requests.value = []
  offset.value = 0
  hasMore.value = false
  selected.value = ''
  reason.value = ''
  error.value = ''
  for (const id of Object.keys(notes)) delete notes[id]
}

function open(nextMode: Mode) {
  if (nextMode !== 'catalog' && !canReview.value) return
  reset()
  mode.value = nextMode
  visible.value = true
  void load()
  if (nextMode === 'catalog') void organization.fetchSharedAgents({ force: true }).catch(() => undefined)
}

function selectRequest(id: string) {
  selected.value = id
  reason.value = ''
}

function requestStatus(request: AgentAccessRequest) {
  if (request.status === 'pending') return '待审批'
  if (request.status === 'rejected') return '已拒绝'
  return request.granted ? '已通过' : '授权已撤销'
}

async function load(nextOffset = offset.value, action?: () => Promise<unknown>) {
  const current = ++generation
  busy.value = true
  error.value = ''
  try {
    if (action) await action()
    if (current !== generation) return
    if (mode.value === 'catalog') {
      if (action) selectRequest('')
      const list = await listPlatformAgents()
      if (current === generation) agents.value = list
    } else if (mode.value === 'assignment') {
      const [catalog, tenantRoles] = await Promise.all([listTenantPlatformAgents(), listTenantRoles()])
      if (current !== generation) return
      assignments.value = catalog
      roles.value = tenantRoles
    } else {
      const list = await listAgentAccessRequests(nextOffset, pageSize + 1, reviewScope.value)
      if (current !== generation) return
      requests.value = list.slice(0, pageSize)
      hasMore.value = list.length > pageSize
      offset.value = nextOffset
    }
  } catch (failure) {
    if (current === generation) {
      const message = (failure as { message?: string } | null)?.message
      error.value = message || '操作失败，请重试'
    }
  } finally {
    if (current === generation) busy.value = false
  }
}

function submitRequest(id: string) {
  const explanation = reason.value.trim()
  void load(0, () => requestPlatformAgent(id, explanation))
}

function review(id: string, status: 'approved' | 'rejected') {
  void load(offset.value, () => reviewAgentAccessRequest(id, status, notes[id]?.trim() || '', reviewScope.value))
}

function roleOptions(agent: TenantPlatformAgent) {
  const options = new Map(roles.value.map(role => [role.key, role.display_name || role.key]))
  for (const key of agent.role_grants) {
    if (!options.has(key)) options.set(key, key)
  }
  return Array.from(options, ([key, label]) => ({ key, label }))
}

function setGrant(id: string, role: string, granted: boolean) {
  void load(0, () => changeTenantRoleGrant(id, role, granted))
}

function revoke(id: string) {
  void load(offset.value, () => revokeAgentAccessRequest(id, reviewScope.value))
}
</script>

<style scoped>
.platform-review-page { padding: 24px; max-width: 960px; margin-inline: auto; }
.platform-review-page .platform-panel { max-height: none; }
.platform-link { color: #1F7A85; padding: 4px 10px; }
.platform-link:hover { background: #E6F6F8; }
.platform-entry { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.platform-panel { display: grid; gap: 12px; max-height: 65vh; overflow-y: auto; }
.platform-row { display: flex; align-items: flex-start; gap: 12px; flex-wrap: wrap; border-bottom: 1px solid #41B5C2; padding: 12px 0; }
.platform-summary { flex: 1; min-width: min(180px, 100%); overflow-wrap: anywhere; }
.platform-summary h3, .platform-summary p { margin: 0 0 4px; }
.platform-status { background: #E6F6F8; color: #1F7A85; border-radius: 4px; padding: 2px 7px; white-space: nowrap; }
.platform-action { color: #1F7A85; border-color: #1F7A85; }
.platform-action:hover:not(:disabled) { background: #E6F6F8; color: #1F7A85; border-color: #1F7A85; }
.platform-form { flex: 0 0 100%; display: grid; justify-items: start; gap: 8px; }
.platform-pages { justify-content: end; }
</style>
