import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import i18n, { LANGS, setLang } from '../../../i18n/index.ts'
import { bn } from '../../../i18n/bn.ts'
import { en } from '../../../i18n/en.ts'
import { hi } from '../../../i18n/hi.ts'
import { store } from '../../../lib/store.ts'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import { setBranch } from '../branch.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { answers, starters, TOPICS, type Topic } from './help.ts'
import type { Notice } from './personal.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: false }, perms: [], branches: [main], branch: 'b1', modules: {}, terms: '', trustedUntil: null,
  subscription: null, contact: null, ...over })
const prefs = { lang: 'en', storage: 'device', folder: '', toured: true, saved: true }
const notice = (id: string, kind: string, params: Record<string, string>, link: string, read = false): Notice => ({ id, kind, params, link, at: '2026-12-14T09:30:00+05:30', read })

function open(who: Me, routes: Record<string, any> = {}, path = '/') {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /me/preferences': { body: prefs }, 'PUT /me/preferences': { status: 204 }, 'GET /me/notifications': { body: { list: [], unread: 0 } }, 'POST /me/notifications/read': { status: 204 }, ...routes })
  render(<HospitalApp />)
  return s
}
const sent = (s: ReturnType<typeof open>, route: string) => s.calls.filter((c) => c.route === route).map((c) => c.body)
const say = (x: Topic) => en.helper.topics[x]
const ask = (text: string, who: Me) => answers(text, who, say, (l) => en.hshell[l])

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })
afterEach(async () => { vi.unstubAllGlobals(); await setLang('en') })

test('the bell counts, words each kind, opens the page and marks it read', async () => {
  const list = [notice('n1', 'payslip_ready', { month: 'June 2026' }, '/me/payslips'), notice('n2', 'leave_decided', { from: '22 Jun', to: '23 Jun', status: 'approved' }, '/me/leave', true), notice('n3', 'from_the_future', {}, '/')]
  const s = open(me(), { 'GET /me/notifications': { body: { list, unread: 1 } } })
  await user.click(await screen.findByRole('button', { name: '1 unread notification' }))
  expect(screen.getByText('Your leave from 22 Jun to 23 Jun was approved')).toBeTruthy()
  expect(screen.queryByText(/from_the_future/)).toBeNull()
  await user.click(screen.getByText('Your payslip for June 2026 is ready'))
  await waitFor(() => expect(window.location.pathname).toBe('/me/payslips'))
  expect(sent(s, 'POST /me/notifications/read')).toEqual([{ id: 'n1' }])
})

test('mark all as read; every kind the API sends has words in each language', async () => {
  const s = open(me(), { 'GET /me/notifications': [{ body: { list: [notice('n1', 'low_stock', { items: '3' }, '/stock')], unread: 1 } }, { body: { list: [], unread: 0 } }] })
  await user.click(await screen.findByRole('button', { name: '1 unread notification' }))
  await user.click(screen.getByText('Mark all as read'))
  expect(await screen.findByText('Nothing new.')).toBeTruthy()
  expect(sent(s, 'POST /me/notifications/read')).toEqual([{ id: null }])
  for (const l of [hi, bn]) expect(Object.keys(l.me!.kinds!).sort()).toEqual(Object.keys(en.me.kinds).sort())
})

test('a new notice arrives by itself', async () => {
  const made: { url: string; on: Record<string, () => void> }[] = []
  vi.stubGlobal('EventSource', class { on: Record<string, () => void> = {}; url: string; constructor(url: string) { this.url = url; made.push(this) } addEventListener(k: string, f: () => void) { this.on[k] = f } close() {} })
  const s = open(me())
  await screen.findByRole('button', { name: 'Notifications' })
  s.set('GET /me/notifications', { body: { list: [notice('n1', 'lab_ready', { order: 'LAB-7' }, '/lab')], unread: 1 } })
  const bell = made.find((m) => m.url.includes('/me/notifications/stream'))!
  act(() => Object.values(bell.on).forEach((f) => f()))
  expect(await screen.findByRole('button', { name: '1 unread notification' })).toBeTruthy()
})

test('while the HMS team views as someone, that person’s bell and choices are not read', async () => {
  const s = open(me({ persona: { by: 'HMS', until: '2099-01-01T00:00:00Z' } as unknown as Me['persona'] }))
  await screen.findByRole('button', { name: 'Search' })
  expect(screen.queryByRole('button', { name: 'Notifications' })).toBeNull()
  expect(s.calls.filter((c) => c.route.includes('/me/'))).toEqual([])
})

test('Ctrl K finds pages, patients and staff; arrows and Enter open one', async () => {
  const s = open(me({ perms: ['patient:read', 'staff:read'], modules: { patients: 'on' } }), { 'GET /patients?q=priya&filter=all': { body: { patients: [{ id: 'p1', name: 'Priya Sen', mrn: 'MRN-1', phone: '98300' }] } },
    'GET /staff': { body: { staff: [{ id: 's1', name: 'Priya Das', code: 'EMP-2', jobType: 'nurse' }, { id: 's2', name: 'Bablu', code: 'EMP-3', jobType: 'nurse' }] } } })
  await screen.findByRole('button', { name: 'Search' })
  fireEvent.keyDown(document, { key: 'k', ctrlKey: true })
  const box = await screen.findByRole('combobox')
  await waitFor(() => expect(document.activeElement).toBe(box))
  expect(screen.queryByRole('option', { name: 'Billing' })).toBeNull()
  await user.type(box, 'priya')
  expect((await screen.findByRole('option', { name: /Priya Sen/ })).getAttribute('aria-selected')).toBe('true')
  expect(await screen.findByRole('option', { name: /Priya Das/ })).toBeTruthy()
  expect(screen.queryByRole('option', { name: /Bablu/ })).toBeNull()
  await user.keyboard('{ArrowDown}')
  expect(screen.getByRole('option', { name: /Priya Das/ }).getAttribute('aria-selected')).toBe('true')
  await user.keyboard('{ArrowUp}{Enter}')
  await waitFor(() => expect(window.location.pathname + window.location.search).toBe('/patients?open=p1'))
  expect(screen.queryByRole('combobox', { name: /Search pages/ })).toBeNull()
  expect(s.count('GET /patients?q=priya&filter=all')).toBe(1)
})

test('the palette asks for nothing the person may not see, and says so when a search fails', async () => {
  const s = open(me({ modules: { patients: 'on' } }))
  await user.click(await screen.findByRole('button', { name: 'Search' }))
  await user.type(screen.getByRole('combobox'), 'priya')
  expect(await screen.findByText(/Nothing found/)).toBeTruthy()
  expect(s.calls.some((c) => /patients|staff/.test(c.route))).toBe(false)
})

test('a failed patient search is told', async () => {
  open(me({ perms: ['patient:read'], modules: { patients: 'on' } }), { 'GET /patients?q=priya&filter=all': fail(500, 'internal') })
  await user.click(await screen.findByRole('button', { name: 'Search' }))
  await user.type(screen.getByRole('combobox'), 'priya')
  expect(await screen.findByText('Patients and staff could not be searched.')).toBeTruthy()
})

test('the tour runs once, shows only what is there, and can be replayed', async () => {
  const s = open(me(), { 'GET /me/preferences': { body: { ...prefs, toured: false, saved: false } } })
  const tour = await screen.findByRole('dialog', { name: 'Your menu' })
  expect(within(tour).getByText(/Step 1 of/)).toBeTruthy()
  let box = tour
  for (let i = 0; i < 9 && !within(box).queryByRole('button', { name: 'Finish' }); i++) { await user.click(within(box).getByRole('button', { name: 'Next' })); box = screen.getByRole('dialog') }
  await user.click(within(box).getByRole('button', { name: 'Finish' }))
  expect(screen.queryByRole('dialog')).toBeNull()
  await waitFor(() => expect(sent(s, 'PUT /me/preferences')).toEqual([{ lang: 'en', storage: 'device', folder: '', toured: true }]))
  await user.click(screen.getByRole('button', { name: /Your account/ }))
  await user.click(screen.getByText('Take the tour'))
  fireEvent.keyDown(await screen.findByRole('dialog', { name: 'Your menu' }), { key: 'Escape' })
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(s.count('PUT /me/preferences')).toBe(1)
})

test('media storage: a cloud folder needs its link, the API’s answer shows on the field, and the menu opens the folder', async () => {
  const folder = 'https://drive.google.com/drive/folders/1AbCdEfGhIjK'
  const s = open(me(), { 'PUT /me/preferences': [fail(422, 'invalid_input', 'x', { folder: 'That isn’t a Google Drive folder link.' }), { status: 204 }] })
  const account = await screen.findByRole('button', { name: /Your account/ })
  await user.click(account)
  await user.click(await screen.findByText('Media storage'))
  await user.click(screen.getByRole('radio', { name: 'Google Drive' }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(await screen.findByText('This is required.')).toBeTruthy()
  expect(s.count('PUT /me/preferences')).toBe(0)
  await user.type(screen.getByLabelText(/Link of your folder/), 'https://evil.example/x')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(await screen.findByText('That isn’t a Google Drive folder link.')).toBeTruthy()
  await user.clear(screen.getByLabelText(/Link of your folder/))
  await user.type(screen.getByLabelText(/Link of your folder/), folder)
  await user.dblClick(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(sent(s, 'PUT /me/preferences').slice(1)).toEqual([{ lang: 'en', storage: 'gdrive', folder, toured: true }])
  const opened = vi.spyOn(window, 'open').mockReturnValue(null)
  await user.click(account)
  await user.click(screen.getByText('Open my Google Drive folder'))
  expect(opened).toHaveBeenCalledWith(folder, '_blank', 'noopener,noreferrer')
})

test('the language changes the menu, is kept with the login, and untranslated text stays English', async () => {
  const s = open(me({ user: { id: 'u1', name: 'Asha Rao', email: '', admin: true }, perms: ADMIN_PERMS }))
  await user.click(await screen.findByRole('button', { name: 'Language' }))
  await user.click(screen.getByText(LANGS.bn))
  expect((await screen.findAllByText('কর্মী ও ব্যবহারকারী')).length).toBeGreaterThan(0)
  expect(document.documentElement.lang).toBe('bn')
  expect(store.get('hms-lang')).toBe('bn')
  await waitFor(() => expect(sent(s, 'PUT /me/preferences')).toEqual([{ lang: 'bn', storage: 'device', folder: '', toured: true }]))
  expect(i18n.t('bills.issue', { amount: '₹5' })).toBe('Issue bill · ₹5')
})

test('the language kept with the login wins on another computer; the sign-in page can change it too', async () => {
  open(me(), { 'GET /me/preferences': { body: { ...prefs, lang: 'hi' } } })
  expect((await screen.findAllByText('डैशबोर्ड')).length).toBeGreaterThan(0)
})

test('the sign-in page has the language button', async () => {
  open(me(), { 'GET /auth/me': fail(401, 'not_signed_in') }, '/login')
  await user.click(await screen.findByRole('button', { name: 'Language' }))
  await user.click(screen.getByText(LANGS.hi))
  expect((await screen.findAllByText('साइन इन')).length).toBeGreaterThan(0)
})

test('translations keep every {{value}} and every <b>', () => {
  const marks = (s: string) => (s.match(/\{\{\w+\}\}|<\/?b>/g) ?? []).sort().join()
  const walk = (a: any, b: any, at: string): void => {
    for (const k of Object.keys(b)) {
      if (typeof b[k] === 'string') { expect(marks(b[k]), `${at}${k}`).toBe(marks(a[k])); expect(b[k].trim(), `${at}${k}`).not.toBe('') } else walk(a[k], b[k], `${at}${k}.`)
    }
  }
  walk(en, hi, 'hi.')
  walk(en, bn, 'bn.')
})

test('the helper finds the answer and knows who may do it', () => {
  const admin = me({ user: { id: 'u1', name: 'A', email: '', admin: true }, perms: [...new Set(MENU.flatMap((e) => e.perm ?? []))] as string[], modules: Object.fromEntries(MENU.flatMap((e) => (e.module ? [[e.module, 'on']] : []))) as Me['modules'] })
  for (const [q, topic] of [['add doctor', 'addDoctor'], ['how do I add a doctor?', 'addDoctor'], ['export revenue', 'report'], ['register a new patient', 'registerPatient'], ['refund a bill', 'refund'], ['apply for leave', 'leave'], ['where is my payslip', 'payslip'], ['x-ray report', 'radiology'], ['discharge', 'admit'], ['change language to hindi', 'language'], ['close the day', 'closeDay']] as const) {
    expect(ask(q, admin)[0], q).toMatchObject({ topic, access: 'open' })
  }
  expect(ask('add doctor', me())[0]).toMatchObject({ topic: 'addDoctor', access: 'role' })
  expect(ask('export revenue', me())[0]).toMatchObject({ topic: 'report', access: 'off' })
  expect(ask('the weather on mars', admin)).toEqual([])
  expect(ask('how do I', admin)).toEqual([])
  for (const { to } of Object.values(TOPICS)) if (to) expect(MENU.map((e) => e.to)).toContain(to)
  for (const x of starters(me())) expect(!TOPICS[x].to || visible(MENU, me()).some((e) => e.to === TOPICS[x].to)).toBe(true)
})

test('nothing typed in the helper leaves the browser', async () => {
  const s = open(me({ perms: ['staff:read'] }))
  await user.click(await screen.findByRole('button', { name: 'Open the helper' }))
  await waitFor(() => expect(s.count('GET /me/notifications')).toBe(1))
  const before = s.calls.length
  await user.type(screen.getByLabelText('Ask a question'), 'add doctor Priya Sen 9830012345{Enter}')
  expect(await screen.findByText(/with the job type Doctor/)).toBeTruthy()
  expect(s.calls.length).toBe(before)
  expect(JSON.stringify({ ...localStorage, ...sessionStorage })).not.toContain('Priya')
  await user.click(screen.getByRole('button', { name: /^Open Staff/ }))
  await waitFor(() => expect(window.location.pathname).toBe('/staff'))
})
