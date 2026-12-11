import { expect, test } from 'vitest'
import { subdomain } from './host.ts'

test.each([
  ['localhost', 'localhost', null],
  ['sun.localhost', 'localhost', 'sun'],
  ['SUN.localhost', 'localhost', 'sun'],
  ['127.0.0.1', 'localhost', null],
  ['.localhost', 'localhost', null],
  ['evil-hms.com', 'hms.com', null],
  ['sun.hms.com', 'hms.com', 'sun'],
])('%s on %s', (host, base, want) => {
  expect(subdomain(host, base)).toBe(want)
})
