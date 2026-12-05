import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { reactive } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

function setup(t: TestContext, enabled: boolean, isSystemAdmin = false, approvalPage = false, tenantPage = false, tenantAdmin = false) {
  const f = fixture(t)
  const auth = reactive({ user: { id: 'user' }, effectiveTenantId: 2, isSystemAdmin, hasRole: () => tenantAdmin })
  const listPlatformAgents = t.mock.fn(async () => [{ id: 'agent', name: '助手', description: '', authorized: false }])
  const requestPlatformAgent = t.mock.fn(async (_id: string, _reason: string) => {})
  const listAgentAccessRequests = t.mock.fn(async () => [])
  const reviewAgentAccessRequest = t.mock.fn(async (_id: string, _status: string, _note: string) => {})
  const revokeAgentAccessRequest = t.mock.fn(async (_id: string) => {})
  const listTenantPlatformAgents = t.mock.fn(async () => [{ id: 'agent', role_grants: ['legacy'] }])
  const listTenantRoles = t.mock.fn(async () => [{ key: 'quality', display_name: '质量' }])
  const changeTenantRoleGrant = t.mock.fn(async (_id: string, _role: string, _grant: boolean) => {})
  const page = f.component(new URL('./zhixunPlatformAgentAccess.vue', import.meta.url), {
    '@/stores/auth': { useAuthStore: () => auth },
    '@/stores/organization': { useOrganizationStore: () => ({ async fetchSharedAgents() {} }) },
    '@/api/zhixunPlatformAgents': {
      listAgentAccessRequests, listPlatformAgents, platformAgentsEnabled: async () => enabled,
      listTenantPlatformAgents, listTenantRoles, changeTenantRoleGrant,
      platformAgentStatus() {}, requestPlatformAgent, reviewAgentAccessRequest, revokeAgentAccessRequest,
    },
  }, { approvalPage, tenantPage })
  return { ...page, auth, listTenantPlatformAgents, changeTenantRoleGrant, listPlatformAgents, requestPlatformAgent, listAgentAccessRequests, reviewAgentAccessRequest, revokeAgentAccessRequest }
}

test('disabled configuration hides entry and fetches no catalog', async t => {
  const { vm, listPlatformAgents, listAgentAccessRequests } = setup(t, false)
  await flush()
  assert.equal(vm.enabled, false)
  assert.equal(listPlatformAgents.mock.callCount(), 0)
  assert.equal(listAgentAccessRequests.mock.callCount(), 0)
})

test('submitting a catalog request refreshes status and switching workspace clears it', async t => {
  const { vm, auth, listPlatformAgents, requestPlatformAgent } = setup(t, true)
  await flush()
  assert.equal(vm.enabled, true)
  vm.open('catalog')
  await flush()
  assert.equal(vm.agents[0].id, 'agent')
  vm.selectRequest('agent')
  vm.reason = '  质量检查  '
  vm.submitRequest('agent')
  await flush()
  assert.deepEqual(Array.from(requestPlatformAgent.mock.calls[0].arguments), ['agent', '质量检查'])
  assert.equal(listPlatformAgents.mock.callCount(), 2)
  assert.equal(vm.selected, '')
  auth.effectiveTenantId = 3
  await flush()
  assert.equal(vm.visible, false)
  assert.equal(vm.agents.length, 0)
})

test('admin approval and revocation refresh the review queue', async t => {
  const { vm, listAgentAccessRequests, reviewAgentAccessRequest, revokeAgentAccessRequest } = setup(t, true, true, true)
  await flush()
  assert.equal(vm.mode, 'review')
  vm.notes.requestId = '  已确认 '
  vm.review('requestId', 'approved')
  await flush()
  assert.deepEqual(Array.from(reviewAgentAccessRequest.mock.calls[0].arguments), ['requestId', 'approved', '已确认', 'admin'])
  vm.revoke('requestId')
  await flush()
  assert.deepEqual(Array.from(revokeAgentAccessRequest.mock.calls[0].arguments), ['requestId', 'admin'])
  assert.equal(listAgentAccessRequests.mock.callCount(), 3)
})

test('opening the approval page as a workspace user loads no requests', async t => {
  const { vm, listAgentAccessRequests } = setup(t, true, false, true)
  await flush()
  assert.equal(vm.mode, 'catalog')
  assert.equal(listAgentAccessRequests.mock.callCount(), 0)
})

test('tenant admin opens assignments, grants a role, and reviews via the tenant endpoint', async t => {
  const { vm, changeTenantRoleGrant, listAgentAccessRequests, reviewAgentAccessRequest } =
    setup(t, true, false, true, true, true)
  await flush()
  assert.equal(vm.mode, 'assignment')
  assert.deepEqual(JSON.parse(JSON.stringify(vm.roles)), [{ key: 'quality', display_name: '质量' }])
  assert.deepEqual(JSON.parse(JSON.stringify(vm.roleOptions(vm.assignments[0]))), [
    { key: 'quality', label: '质量' },
    { key: 'legacy', label: 'legacy' },
  ])
  assert.equal(vm.assignments[0].id, 'agent')
  vm.setGrant('agent', 'quality', true)
  await flush()
  assert.deepEqual(Array.from(changeTenantRoleGrant.mock.calls[0].arguments), ['agent', 'quality', true])
  vm.open('review')
  await flush()
  assert.deepEqual(Array.from(listAgentAccessRequests.mock.calls[0].arguments), [0, 21, 'tenant-admin'])
  vm.review('local', 'approved')
  await flush()
  assert.deepEqual(Array.from(reviewAgentAccessRequest.mock.calls[0].arguments), ['local', 'approved', '', 'tenant-admin'])
})

test('workspace members can request access and cannot open assignment or review', async t => {
  const { vm, requestPlatformAgent, listTenantPlatformAgents, listAgentAccessRequests } = setup(t, true)
  await flush()
  vm.open('assignment')
  vm.open('review')
  assert.equal(listTenantPlatformAgents.mock.callCount(), 0)
  assert.equal(listAgentAccessRequests.mock.callCount(), 0)
  vm.open('catalog')
  await flush()
  vm.submitRequest('agent')
  await flush()
  assert.deepEqual(Array.from(requestPlatformAgent.mock.calls[0].arguments), ['agent', ''])
})
