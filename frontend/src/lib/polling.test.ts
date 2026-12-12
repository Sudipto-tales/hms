import { expect, test } from 'vitest'

// A poll counts as activity, so a signed-in page that polls keeps an idle session awake forever.
// Allowed: the hospital's public /tenant check (no session) and provisioning, which stops when done.
const allowed = ['modules/hospital/HospitalApp.tsx', 'modules/platform/tenants/TenantPage.tsx']

test('signed-in pages don’t poll the server', () => {
  const files = import.meta.glob(['../**/*.ts', '../**/*.tsx', '!../**/*.test.*'], { query: '?raw', import: 'default', eager: true }) as Record<string, string>
  const polling = Object.entries(files).filter(([, src]) => /refetchInterval\s*:/.test(src)).map(([path]) => path.replace('../', ''))
  expect(polling.sort()).toEqual(allowed)
})
