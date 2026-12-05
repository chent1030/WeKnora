import assert from 'node:assert/strict'
import test from 'node:test'

import {
  SETTINGS_MANAGEMENT_SHORTCUT_MIN_ROLE,
  SETTINGS_SECTION_MIN_ROLE,
  SYSTEM_ADMIN_SETTINGS_SECTIONS,
} from './settingsAccess'

test('workspace infrastructure requires system administrator access', () => {
  for (const section of [
    'models', 'ollama', 'weknoracloud', 'defaults', 'skills', 'sandbox', 'mcp',
    'integration-im', 'integration-embed', 'integration-mcpserver',
    'websearch', 'vectorstore', 'parser', 'storage',
  ]) {
    assert.ok(SYSTEM_ADMIN_SETTINGS_SECTIONS.has(section), section)
  }
})

test('personal skill variables and membership retain their workspace visibility', () => {
  assert.equal(SETTINGS_SECTION_MIN_ROLE.envvars, 'viewer')
  assert.equal(SETTINGS_SECTION_MIN_ROLE.members, 'viewer')
  assert.equal(SETTINGS_MANAGEMENT_SHORTCUT_MIN_ROLE.members, 'owner')
  assert.equal(SYSTEM_ADMIN_SETTINGS_SECTIONS.has('envvars'), false)
})

test('platform settings require system administrator access', () => {
  for (const section of ['system-global', 'model-catalog', 'runtime-queues', 'platform-api-keys', 'system-audit-log']) {
    assert.ok(SYSTEM_ADMIN_SETTINGS_SECTIONS.has(section), section)
  }
})
