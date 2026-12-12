import assert from 'node:assert/strict'
import { test } from 'vitest'
import { apiBaseURL } from './apiBaseURL.ts'

test('default API uses the host and protocol of the UI', () => {
  assert.equal(apiBaseURL('', 'http://localhost:5173/projects'), 'http://localhost:8080/api/v1')
  assert.equal(apiBaseURL(undefined, 'https://[::1]/projects'), 'https://[::1]:8080/api/v1')
})

test('deployment can use a reverse proxy or a separate API domain', () => {
  assert.equal(apiBaseURL('/api/v1/', 'https://ui.example/projects'), 'https://ui.example/api/v1')
  assert.equal(apiBaseURL('https://api.example/v1/', 'https://ui.example/'), 'https://api.example/v1')
})

test('a blank setting uses the UI origin with the default API port', () => {
  assert.equal(apiBaseURL('   ', 'https://mock.example:9443/projects?tab=stubs'), 'https://mock.example:8080/api/v1')
})
