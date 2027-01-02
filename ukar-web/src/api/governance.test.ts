// Run: npm test (node --test). CD-WEB-01.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  apiKeyStatus,
  buildDecisionTrailFilename,
  parseScopeCsv,
  previewTsvLines,
  resolveScopedWorkspaces,
  shortSha,
  summarizeLandingGates,
  type ApiKeyRecord,
} from './governance-model.ts'

const BASE_KEY: ApiKeyRecord = {
  id: 'key_1',
  name: 'remote-agent',
  key_prefix: 'ukar_live_abc',
  allowed_workspaces: ['ukar'],
  allowed_profiles: ['core'],
  created_at: '2026-12-01T00:00:00Z',
}

test('parseScopeCsv trims, drops empties, and deduplicates preserving order', () => {
  assert.deepEqual(parseScopeCsv('core, code  core,, kanban\nsecurity'), ['core', 'code', 'kanban', 'security'])
  assert.deepEqual(parseScopeCsv('   , ,  '), [])
  assert.deepEqual(parseScopeCsv(''), [])
})

test('resolveScopedWorkspaces fails closed to fallback workspace on blank or delimiter-only input', () => {
  assert.deepEqual(resolveScopedWorkspaces('', 'ukar'), ['ukar'])
  assert.deepEqual(resolveScopedWorkspaces('   ', 'ukar'), ['ukar'])
  assert.deepEqual(resolveScopedWorkspaces(', , ', 'ukar'), ['ukar'])
  assert.deepEqual(resolveScopedWorkspaces('ws1, ws2', 'ukar'), ['ws1', 'ws2'])
})

test('apiKeyStatus classifies active, revoked, and expired keys accurately', () => {
  const now = Date.parse('2026-12-23T12:00:00Z')
  assert.equal(apiKeyStatus(BASE_KEY, now), 'active')
  assert.equal(apiKeyStatus({ ...BASE_KEY, expires_at: '2026-12-24T00:00:00Z' }, now), 'active')
  assert.equal(apiKeyStatus({ ...BASE_KEY, expires_at: '2026-12-23T12:00:00Z' }, now), 'expired')
  assert.equal(apiKeyStatus({ ...BASE_KEY, expires_at: '2026-12-01T00:00:00Z' }, now), 'expired')
  assert.equal(
    apiKeyStatus({ ...BASE_KEY, revoked_at: '2026-12-20T00:00:00Z', expires_at: '2026-12-01T00:00:00Z' }, now),
    'revoked',
  )
})

test('shortSha returns bounded prefix or em-dash fallback', () => {
  assert.equal(shortSha('9e7e1007dbf99c8198de6e32379bc169590a71ca'), '9e7e100')
  assert.equal(shortSha('abcdef123456', 10), 'abcdef1234')
  assert.equal(shortSha(''), '—')
  assert.equal(shortSha(undefined), '—')
})

test('buildDecisionTrailFilename sanitizes unsafe chars and defaults empty session', () => {
  assert.equal(
    buildDecisionTrailFilename('ukar/prod', 'SES 42:open!'),
    'decision-trail-ukar-prod-SES-42-open.tsv',
  )
  assert.equal(buildDecisionTrailFilename('ukar'), 'decision-trail-ukar-latest.tsv')
  assert.equal(buildDecisionTrailFilename('   ', ''), 'decision-trail-workspace-latest.tsv')
})

test('previewTsvLines limits output and reports truncation', () => {
  const short = 'ts\tphase\n2026-12-23\tstart\n'
  assert.deepEqual(previewTsvLines(short, 5), {
    lines: ['ts\tphase', '2026-12-23\tstart'],
    truncated: false,
  })
  const many = Array.from({ length: 20 }, (_, i) => `row-${i}`).join('\n')
  const preview = previewTsvLines(many, 15)
  assert.equal(preview.lines.length, 15)
  assert.equal(preview.lines[0], 'row-0')
  assert.equal(preview.lines[14], 'row-14')
  assert.equal(preview.truncated, true)
})

test('summarizeLandingGates lists passing flags or pending', () => {
  assert.equal(
    summarizeLandingGates({
      integrated: true,
      review_pass: true,
      edges_clean: true,
      formal_clean: true,
      measured_benchmark: true,
    }),
    'integrated · review · edges · formal · bench',
  )
  assert.equal(
    summarizeLandingGates({
      integrated: false,
      review_pass: false,
      edges_clean: false,
      formal_clean: false,
    }),
    'pending',
  )
})
