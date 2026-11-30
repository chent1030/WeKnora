import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { reactive } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

function setup(t: TestContext, enabled: boolean, isSystemAdmin = false, approvalPage = false) {
  const f = fixture(t)
  const auth = reactive({ user: { id: 'user' }, selectedTenantId: 2, isSystemAdmin })
  const listPlatformAgents = t.mock.fn(async () => [{ id: 'agent', name: '助手', description: '', authorized: false }])
  const requestPlatformAgent = t.mock.fn(async (_id: string, _reason: string) => {})
  const listAgentAccessRequests = t.mock.fn(async () => [])
  const reviewAgentAccessRequest = t.mock.fn(async (_id: string, _status: string, _note: string) => {})
  const revokeAgentAccessRequest = t.mock.fn(async (_id: string) => {})
  const page = f.component(new URL('./zhixunPlatformAgentAccess.vue', import.meta.url), {
    '@/stores/auth': { useAuthStore: () => auth },
    '@/stores/organization': { useOrganizationStore: () => ({ async fetchSharedAgents() {} }) },
    '@/api/zhixunPlatformAgents': {
      listAgentAccessRequests, listPlatformAgents, platformAgentsEnabled: async () => enabled,
      platformAgentStatus() {}, requestPlatformAgent, reviewAgentAccessRequest, revokeAgentAccessRequest,
    },
  }, { approvalPage })
  return { ...page, auth, listPlatformAgents, requestPlatformAgent, listAgentAccessRequests, reviewAgentAccessRequest, revokeAgentAccessRequest }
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
  auth.selectedTenantId = 3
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
  assert.deepEqual(Array.from(reviewAgentAccessRequest.mock.calls[0].arguments), ['requestId', 'approved', '已确认'])
  vm.revoke('requestId')
  await flush()
  assert.deepEqual(Array.from(revokeAgentAccessRequest.mock.calls[0].arguments), ['requestId'])
  assert.equal(listAgentAccessRequests.mock.callCount(), 3)
})

test('opening the approval page as a workspace user loads no requests', async t => {
  const { vm, listAgentAccessRequests } = setup(t, true, false, true)
  await flush()
  assert.equal(vm.mode, 'catalog')
  assert.equal(listAgentAccessRequests.mock.callCount(), 0)
})
