import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { batchCodes, checkBatch, occupancy, type Board, type Ward } from './beds.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { ipd: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const bed = (code: string, status = 'available', blockReason = '') => ({ id: `bed-${code}`, code, status, blockReason, active: true })
const wardB: Ward = { id: 'w1', name: 'Ward B', kind: 'general', floor: '2nd', tariffId: 't1', pricePaise: 150000, active: true,
  beds: [bed('B-1'), bed('B-2', 'occupied'), bed('B-3', 'cleaning'), bed('B-4', 'blocked', 'Oxygen line repair')] } as Ward
const board: Board = { branch: main, wards: [wardB], kinds: ['general', 'icu'], canSetUp: true, canBoard: true }
const admissions = { branch: main, admitted: [], discharged: [], doctors: [{ id: 'd1', name: 'Dr Rao', specialty: 'General Medicine' }], canSign: true }
const setup: Board = { ...board, prices: [{ id: 't1', code: 'ROOM-GEN', name: 'General bed-day', pricePaise: 150000, active: true }] }

function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /beds': { body: board }, 'GET /wards': { body: setup }, 'GET /admissions?branch=b1': { body: admissions }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('batch codes and checks match the server', () => {
  expect(batchCodes('b-', 9, 3)).toEqual(['B-9', 'B-10', 'B-11'])
  expect(checkBatch('', '1', '10')).toEqual({})
  expect(checkBatch('a b', '0', '101')).toEqual({ prefix: 'beds.err.prefix', from: 'beds.err.from', count: 'beds.err.count' })
  expect(checkBatch('A', '9990', '20')).toEqual({ count: 'beds.err.last' })
  expect(occupancy(wardB)).toEqual({ occ: 1, total: 4, pct: 25 })
})

test('menu: the board needs bed:manage, the setup ward:manage, both the ipd module', () => {
  const at = (perms: string[], modules: Me['modules'] = { ipd: 'on' }) => visible(MENU, { ...me(), user: { ...me().user, admin: false }, perms, modules }).map((e) => e.to)
  expect(at(['bed:manage'])).toEqual(['/', '/beds'])
  expect(at(['ward:manage'])).toEqual(['/', '/beds/setup'])
  expect(at(['bed:manage', 'ward:manage'], {})).toEqual(['/'])
})

test('no access without bed:manage', async () => {
  open('/beds', {}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: [] }))
  await screen.findByText('No access')
})

test('board: tiles, beds by status, empty and failed states', async () => {
  open('/beds', { 'GET /beds': [fail(500, 'server_error'), { body: board }] })
  await user.click(await screen.findByText('Try again'))
  expect(await screen.findByText('B-1')).toBeTruthy()
  expect(screen.getByText('1/4 occupied · ₹1,500/day')).toBeTruthy()
  expect(screen.getByText('Oxygen line repair')).toBeTruthy()
})

test('empty board links to the setup', async () => {
  open('/beds', { 'GET /beds': { body: { ...board, wards: [] } } })
  await screen.findByText('No wards configured')
  expect(screen.getByRole('link', { name: /Set up wards/ }).getAttribute('href')).toBe('/beds/setup')
})

test('blocking a bed needs a reason and sends it once', async () => {
  let release = () => {}
  const s = open('/beds', { 'PUT /beds/bed-B-1/status': () => new Promise((r) => { release = () => r({ body: { saved: true } }) }) })
  await user.click(await screen.findByText('B-1'))
  await user.click(await screen.findByRole('button', { name: 'Block bed' }))
  const form = await screen.findByRole('dialog', { name: /Block B-1/ })
  const ok = within(form).getByRole('button', { name: 'Block bed' })
  await user.click(ok)
  expect(within(form).getByText('This is required.')).toBeTruthy()
  await user.type(within(form).getByLabelText(/Reason/), 'Bed rail broken')
  await user.click(ok)
  await waitFor(() => expect((ok as HTMLButtonElement).disabled).toBe(true))
  await user.click(ok)
  release()
  await waitFor(() => expect(s.count('PUT /beds/bed-B-1/status')).toBe(1))
  expect(s.calls.find((c) => c.route === 'PUT /beds/bed-B-1/status')?.body).toEqual({ status: 'blocked', reason: 'Bed rail broken' })
})

test('a cleaning bed is marked ready', async () => {
  const s = open('/beds', { 'PUT /beds/bed-B-3/status': { body: { saved: true } } })
  await user.click(await screen.findByText('B-3'))
  await user.click(await screen.findByRole('button', { name: 'Mark ready' }))
  await waitFor(() => expect(s.calls.find((c) => c.route === 'PUT /beds/bed-B-3/status')?.body).toEqual({ status: 'available', reason: '' }))
})

test('adding beds: errors under the field, a preview, the server clash kept with the typed data', async () => {
  const s = open('/beds/setup', { 'POST /wards/w1/beds': [fail(409, 'bed_exists', 'These bed numbers are already used at this branch: B-5.'), { status: 201, body: { codes: [] } }] })
  await user.click(await screen.findByRole('button', { name: 'Add beds' }))
  const form = await screen.findByRole('dialog', { name: /Add beds/ })
  fireEvent.change(within(form).getByLabelText('How many'), { target: { value: '0' } })
  await user.click(within(form).getByRole('button', { name: 'Add beds' }))
  expect(within(form).getByText('Add 1 to 100 beds at a time.')).toBeTruthy()
  expect(s.count('POST /wards/w1/beds')).toBe(0)
  fireEvent.change(within(form).getByLabelText('How many'), { target: { value: '3' } })
  await user.type(within(form).getByLabelText(/Prefix/), 'b-')
  expect(within(form).getByText('Adds 3 beds: B-5 to B-7.')).toBeTruthy()
  await user.click(within(form).getByRole('button', { name: 'Add beds' }))
  await within(form).findByText(/already used at this branch: B-5/)
  expect((within(form).getByLabelText(/Prefix/) as HTMLInputElement).value).toBe('b-')
  await user.click(within(form).getByRole('button', { name: 'Add beds' }))
  await waitFor(() => expect(s.count('POST /wards/w1/beds')).toBe(2))
  expect(s.calls.filter((c) => c.route === 'POST /wards/w1/beds')[1].body).toEqual({ prefix: 'B-', from: 5, count: 3 })
})

test('adding a ward: name required, a duplicate shown under the name, price from the list', async () => {
  const s = open('/beds/setup', { 'POST /wards': [fail(409, 'ward_exists', 'This branch already has a ward with this name.'), { status: 201, body: { id: 'w2' } }] })
  await user.click(await screen.findByRole('button', { name: 'Add ward' }))
  const form = await screen.findByRole('dialog', { name: /Add ward/ })
  await user.click(within(form).getByRole('button', { name: 'Add ward' }))
  expect(within(form).getByText('This is required.')).toBeTruthy()
  await user.type(within(form).getByLabelText(/Ward name/), 'Ward B')
  fireEvent.change(within(form).getByLabelText(/Price per bed-day/), { target: { value: 't1' } })
  await user.click(within(form).getByRole('button', { name: 'Add ward' }))
  await within(form).findByText('This branch already has a ward with this name.')
  await user.clear(within(form).getByLabelText(/Ward name/))
  await user.type(within(form).getByLabelText(/Ward name/), 'ICU')
  await user.click(within(form).getByRole('button', { name: 'Add ward' }))
  await waitFor(() => expect(s.count('POST /wards')).toBe(2))
  expect(s.calls.filter((c) => c.route === 'POST /wards')[1].body).toEqual({ name: 'ICU', kind: 'general', floor: '', tariffId: 't1', branchId: 'b1' })
})
