import { del, get, post, put } from '@/utils/request'

const base = '/api/v1/zhixun'

export interface PlatformAgent {
  id: string
  name: string
  description: string
  authorized: boolean
  request_status?: 'pending' | 'approved' | 'rejected'
}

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

export async function listAgentAccessRequests(offset: number, limit: number) {
  const response = await get<{ data: AgentAccessRequest[] }>(`${base}/admin/agent-access-requests`, {
    params: { limit, offset },
  })
  return response.data
}

export function reviewAgentAccessRequest(id: string, status: 'approved' | 'rejected', note: string) {
  return put(`${base}/admin/agent-access-requests/${encodeURIComponent(id)}/review`, { status, note })
}

export function revokeAgentAccessRequest(id: string) {
  return del(`${base}/admin/agent-access-requests/${encodeURIComponent(id)}/grant`)
}

export function platformAgentStatus(agent: PlatformAgent) {
  if (agent.authorized) return '已授权'
  if (agent.request_status === 'pending') return '待审批'
  if (agent.request_status === 'rejected') return '已拒绝'
  if (agent.request_status === 'approved') return '授权已撤销'
  return '可申请'
}
