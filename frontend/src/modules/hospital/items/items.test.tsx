import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { bodyOf, checkForm, formOf, packsOf, queryOf, type Item, type List } from './items.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { inventory: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const dolo: Item = { id: 'i1', code: 'DOLO650', name: 'Dolo 650', kind: 'medicine', generic: 'Paracetamol', manufacturer: 'Micro Labs', form: 'Tablet', strength: '650 mg',
  hsn: '30049099', gstBp: 500, schedule: 'h', barcode: '', baseUnit: 'tablet', batchTracked: true, chargeable: true, categoryId: 'c1', active: true, version: 3,
  units: [{ name: 'strip', perBase: 15 }] }
const list: List = { items: [dolo], more: false, canEdit: true, counts: { active: 1, medicines: 1, rx: 1, inactive: 0 } }
const cats = { categories: [{ id: 'c1', name: 'Analgesics' }] }

function open(routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', '/items')
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /items': { body: list }, 'GET /items/categories': { body: cats }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('form checks match the server', () => {
  expect(checkForm(formOf(dolo))).toEqual({})
  const bad = { ...formOf(null), code: 'a b', name: ' ', hsn: '123', gst: '1200', schedule: 'none' as const, barcode: 'x', units: [{ name: 'strip', perBase: '1' }] }
  expect(checkForm(bad)).toEqual({ code: 'items.err.code', name: 'common.required', hsn: 'items.err.hsn', gstBp: 'items.err.gst', schedule: 'items.err.schedule', barcode: 'items.err.barcode', units: 'items.err.unitSize' })
  expect(checkForm({ ...formOf(null), code: 'X', name: 'X', units: [{ name: 'Tablet', perBase: '10' }] }).units).toBe('items.err.unitSame')
  expect(checkForm({ ...formOf(null), code: 'X', name: 'Gloves', kind: 'consumable', schedule: 'none' })).toEqual({})
  expect(bodyOf({ ...formOf(dolo), kind: 'linen', code: ' sheet-1 ' })).toMatchObject({ code: 'SHEET-1', schedule: 'none', gstBp: 500, units: [{ name: 'strip', perBase: 15 }] })
  expect(queryOf(' dolo ', 'rx')).toBe('?q=dolo&rx=rx')
  expect(queryOf('', 'inactive')).toBe('?status=inactive')
  expect(queryOf('', 'reagent')).toBe('?kind=reagent')
  expect(queryOf('', 'all')).toBe('')
  expect(packsOf(dolo)).toBe('1 strip = 15 tablet')
})

test('menu: the list needs stock:view and the inventory module', () => {
  const at = (perms: string[], modules: Me['modules'] = { inventory: 'on' }) => visible(MENU, { ...me(), user: { ...me().user, admin: false }, perms, modules }).map((e) => e.to)
  expect(at(['stock:view'])).toEqual(['/', '/items', '/stock', '/purchase', '/suppliers', '/stock/places'])
  expect(at(['item:manage'])).toEqual(['/'])
  expect(at(['stock:view'], {})).toEqual(['/'])
})

test('no access without stock:view', async () => {
  open({}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: [] }))
  await screen.findByText('No access')
})

test('list: failed then loaded, search and filter ask the server', async () => {
  const s = open({ 'GET /items': [fail(500, 'server_error'), { body: list }, { body: list }] })
  await user.click(await screen.findByText('Try again'))
  expect(await screen.findByText('Dolo 650')).toBeTruthy()
  expect(screen.getByText('Sch H')).toBeTruthy()
  expect(screen.getByText('1 strip = 15 tablet')).toBeTruthy()
  expect(screen.getByText('Analgesics')).toBeTruthy()
  fireEvent.change(screen.getByLabelText('Filter'), { target: { value: 'rx' } })
  await waitFor(() => expect(s.calls.some((c) => c.route === 'GET /items?rx=rx')).toBe(true))
})

test('empty list, and view-only staff get no edit buttons', async () => {
  open({ 'GET /items': { body: { ...list, items: [], canEdit: false, counts: { active: 0, medicines: 0, rx: 0, inactive: 0 } } } },
    me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: ['stock:view'] }))
  expect(await screen.findByText('No items yet')).toBeTruthy()
  expect(screen.queryByText('Add item')).toBeNull()
  expect(screen.queryByText('Upload CSV')).toBeNull()
})

test('add: checks first, then one POST with a key; a taken code shows on its field', async () => {
  let posts = 0
  const s = open({ 'POST /items': () => (++posts === 1 ? fail(409, 'code_taken', 'Another item has this code.') : { status: 201, body: { id: 'i2' } }) })
  await user.click(await screen.findByText('Add item'))
  const dialog = screen.getByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Add item' }))
  expect(within(dialog).getByText('Use up to 20 capital letters, digits or -.')).toBeTruthy()
  expect(posts).toBe(0)
  await user.type(within(dialog).getByLabelText(/^Name/), 'Pan 40')
  await user.type(within(dialog).getByLabelText(/^Code/), 'pan40')
  await user.click(within(dialog).getByRole('button', { name: 'Add item' }))
  expect(await within(dialog).findByText('Another item has this code.')).toBeTruthy()
  await user.click(within(dialog).getByRole('button', { name: 'Add item' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  const sent = s.calls.filter((c) => c.route === 'POST /items').map((c) => c.body)
  expect(sent).toHaveLength(2)
  expect(sent[0].code).toBe('PAN40')
  expect(sent[0].key).toBe(sent[1].key)
})

test('edit sends the version; a stale version shows the message', async () => {
  const s = open({ 'PUT /items/i1': fail(409, 'stale', 'Someone changed this item meanwhile. Reload and try again.') })
  await user.click(await screen.findByLabelText('Edit Dolo 650'))
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save' }))
  expect(await screen.findByText('Someone changed this item meanwhile. Reload and try again.')).toBeTruthy()
  expect(s.calls.find((c) => c.route === 'PUT /items/i1')?.body).toMatchObject({ version: 3, code: 'DOLO650', units: [{ name: 'strip', perBase: 15 }] })
})

test('stop an item', async () => {
  const s = open({ 'PUT /items/i1/active': { status: 204 } })
  await user.click(await screen.findByLabelText('Stop using Dolo 650'))
  await waitFor(() => expect(s.calls.find((c) => c.route === 'PUT /items/i1/active')?.body).toEqual({ active: false }))
})

test('upload: a refused file lists each row problem', async () => {
  open({ 'POST /items.csv': fail(422, 'csv_invalid', 'Nothing was imported: 2 problems to fix.', { '3.hsn': 'Use 4, 6 or 8 digits.', '2.code': 'Use up to 20 capital letters, digits or -.' }) })
  await screen.findByLabelText('Edit Dolo 650')
  await user.upload(document.querySelector<HTMLInputElement>('input[type=file]')!, new File(['code,name\n'], 'items.csv', { type: 'text/csv' }))
  const alert = await screen.findByRole('alert')
  expect(within(alert).getByText('Nothing was imported: 2 problems to fix.')).toBeTruthy()
  const rows = within(alert).getAllByRole('listitem').map((li) => li.textContent)
  expect(rows).toEqual(['Row 2, code: Use up to 20 capital letters, digits or -.', 'Row 3, hsn: Use 4, 6 or 8 digits.'])
})
