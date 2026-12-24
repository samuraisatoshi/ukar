// Run: npm test (node --test). CD-SEC-CONSOLE-LOGIN-SESSION.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readCookie, csrfHeaderFrom, CSRF_HEADER } from './csrf.ts'

test('readCookie finds the exact cookie name and trims spaces', () => {
  const jar = 'a=1; x__Host-ukar_csrf=evil; __Host-ukar_csrf=abc123 '
  assert.equal(readCookie(jar, '__Host-ukar_csrf'), 'abc123')
  assert.equal(readCookie(jar, 'missing'), undefined)
  assert.equal(readCookie('', '__Host-ukar_csrf'), undefined)
})

test('readCookie decodes the value and ignores a part with no =', () => {
  assert.equal(readCookie('junk; k=a%20b', 'k'), 'a b')
})

test('csrfHeaderFrom sends the header only when the CSRF cookie exists', () => {
  assert.deepEqual(csrfHeaderFrom('__Host-ukar_csrf=v1'), { [CSRF_HEADER]: 'v1' })
  assert.deepEqual(csrfHeaderFrom('other=1'), {})
})
