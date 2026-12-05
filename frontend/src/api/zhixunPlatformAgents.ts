import { del, get, post, put } from '@/utils/request'

const base = '/api/v1/zhixun'

export interface PlatformAgent {
  id: string
  name: string
  description: string
  authorized: boolean
  request_status?: 'pending' | 'approved' | 'rejected'
}

export interface TenantPlatformAgent extends PlatformAgent {
  published: boolean
  role_grants: string[]
}

type AccessScope = 'admin' | 'tenant-admin'

export interface AgentAccessRequest {
  id: string
  user_id: string
  tenant_id: string
  agent_name: string
  agent_id: string
  reason: string
  status: 'pending' | 'approved' | 'rejected'
  review_note: string
  granted: boolean
}

export async function platformAgentsEnabled() {
  const config = await get<{ zhixun_platform_agents?: boolean }>('/api/v1/auth/config')
  return config.zhixun_platform_agents === true
}

export async function listPlatformAgents() {
  const response = await get<{ data: PlatformAgent[] }>(`${base}/platform-agents`)
  return response.data
}

export function requestPlatformAgent(agentId: string, reason: string) {
  return post(`${base}/platform-agents/${encodeURIComponent(agentId)}/access-requests`, { reason })
}

export async function listAgentAccessRequests(offset: number, limit: number, scope: AccessScope = 'admin') {
  const response = await get<{ data: AgentAccessRequest[] }>(`${base}/${scope}/agent-access-requests`, {
    params: { limit, offset },
  })
  return response.data
}

export function reviewAgentAccessRequest(id: string, status: 'approved' | 'rejected', note: string, scope: AccessScope = 'admin') {
  return put(`${base}/${scope}/agent-access-requests/${encodeURIComponent(id)}/review`, { status, note })
}

export function revokeAgentAccessRequest(id: string, scope: AccessScope = 'admin') {
  return del(`${base}/${scope}/agent-access-requests/${encodeURIComponent(id)}/grant`)
}

export function platformAgentStatus(agent: PlatformAgent) {
  if (agent.authorized) return '已授权'
  if (agent.request_status === 'pending') return '待审批'
  if (agent.request_status === 'rejected') return '已拒绝'
  if (agent.request_status === 'approved') return '授权已撤销'
  return '可申请'
}

export async function listTenantPlatformAgents() {
  const response = await get<{ data: TenantPlatformAgent[] }>(`${base}/tenant-admin/platform-agents`)
  return response.data
}

export interface TenantRole {
  key: string
  display_name: string
}

export async function listTenantRoles() {
  const response = await get<{ data: TenantRole[] }>(`${base}/tenant-admin/roles`)
  return response.data
}

export function changeTenantRoleGrant(id: string, roleKey: string, granted: boolean) {
  return put(`${base}/tenant-admin/platform-agents/${encodeURIComponent(id)}/role-grants`, {
    role_key: roleKey,
    granted,
  })
}
