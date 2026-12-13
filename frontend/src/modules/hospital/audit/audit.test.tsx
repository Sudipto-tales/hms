import { render, screen, within } from '@testing-library/react'
import { beforeEach, expect, test, vi } from 'vitest'
import { server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import type { Me } from '../session.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'

const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, modules: {}, terms: '', trustedUntil: null, subscription: null, contact: null, ...over })
const visit = { seq: 7, at: '2026-12-12T09:00:00Z', userId: 'u1', by: 'Asha Rao', action: 'support_session.started', targetType: 'user', targetId: 'u1', ip: '10.0.0.1', details: { by: 'Riya', reason: 'Ticket 42' } }

function open(who: Me) {
  window.history.replaceState(null, '', '/audit')
  server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who }, 'GET /audit': { body: { rows: [visit], next: '', people: [{ id: 'u1', name: 'Asha Rao' }] } } })
  render(<HospitalApp />)
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('the admin sees support visits in the log, and can export it', async () => {
  open(me())
  const r = await screen.findByRole('row', { name: /support_session.started/ })
  within(r).getByText(/by: Riya · reason: Ticket 42/)
  screen.getByRole('button', { name: 'Export CSV' })
  screen.getByRole('link', { name: 'Audit Log' })
})

test('staff have no audit log', async () => {
  open(me({ user: { id: 'u2', name: 'Ravi', email: 'r@sun.example', admin: false }, perms: [] }))
  await screen.findByText('No access')
  expect(screen.queryByRole('link', { name: 'Audit Log' })).toBeNull()
})

test('a support session reads the log but can’t take it away', async () => {
  open(me({ persona: { by: 'Riya', write: false, ends: new Date(Date.now() + 600_000).toISOString() } }))
  await screen.findByRole('row', { name: /support_session.started/ })
  expect(screen.queryByRole('button', { name: 'Export CSV' })).toBeNull()
})
