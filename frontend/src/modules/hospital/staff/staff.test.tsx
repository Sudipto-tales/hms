import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { visible, MENU } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { makeUsername } from './staff.ts'

const main = { id: 'b1', name: 'Main', area: 'Park Street', main: true, active: true }
const north = { id: 'b2', name: 'North', area: '', main: false, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main, north], branch: 'b1',
  modules: {}, terms: '', trustedUntil: null, subscription: null, contact: null, ...over })
const roles = [
  { id: 'r0', name: 'Hospital Admin', systemKey: 'admin', description: '', perms: ADMIN_PERMS, people: 1 },
  { id: 'r1', name: 'Receptionist', systemKey: 'receptionist', description: 'Front desk', perms: ['patient:read', 'appointment:create'], people: 0 },
  { id: 'r2', name: 'Nurse', systemKey: 'nurse', description: '', perms: ['patient:read'], people: 2 },
]
const catalogue = [{ name: 'Patients & appointments', icon: 'calendar-check', perms: [{ key: 'patient:read', label: 'View patients', module: 'patients' }, { key: 'appointment:create', label: 'Book & reschedule', module: 'appointments' }] },
  { name: 'HR & payroll', icon: 'briefcase', perms: [{ key: 'payroll:read', label: 'View payroll', module: 'payroll' }] }]
const options = { jobTypes: { doctor: 'doctor', nurse: 'nurse', hr: 'hr_manager', receptionist: 'receptionist', accountant: 'accountant', pharmacist: 'pharmacist', lab_tech: 'lab_tech', administration: 'admin', support: 'employee' },
  branches: [main, north], departments: [{ id: 'd1', branchId: 'b1', name: 'Front Office', active: true }], roles, catalogue, slug: 'sun' }
const priya = { id: 's1', code: 'EMP-0002', name: 'Priya Das', email: '', phone: '+919830012345', username: 'priya.das', jobType: 'receptionist', departmentId: 'd1', branchId: 'b1', gender: '', joinedOn: '',
  employed: true, login: 'active', temporary: false, linkOpen: false, lastLogin: null, roles: [{ roleId: 'r1', name: 'Receptionist', admin: false, branchId: 'b1' }], self: false }
const bablu = { ...priya, id: 's2', code: 'EMP-0003', name: 'Bablu Mondal', username: '', jobType: 'support', login: 'none', roles: [] }

function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /staff': { body: { staff: [priya, bablu] } }, 'GET /staff/options': { body: options }, 'GET /roles': { body: { roles, catalogue, modules: { patients: true, appointments: true } } }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
// A toast from an earlier test may say the same name: the row's own button is wanted.
const row = (name: string) => waitFor(() => {
  const b = screen.getAllByText(name).map((n) => n.closest('tr button')).find(Boolean)
  if (!b) throw new Error(`no row for ${name}`)
  return b as HTMLElement
})
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })

test('usernames come from the name', () => {
  expect(makeUsername('Dr. Riya  Kapoor')).toBe('riya.kapoor')
  expect(makeUsername('Bablu Mondal-Das 2')).toBe('bablu.mondaldas')
})

test('the menu follows the permissions held at this branch', () => {
  const at = (perms: string[]) => visible(MENU, { ...me(), user: { ...me().user, admin: false }, perms }).map((e) => e.to)
  expect(at([])).toEqual(['/'])
  expect(at(['staff:read'])).toEqual(['/', '/staff'])
  expect(at(['role:manage', 'settings:manage'])).toEqual(['/', '/roles', '/departments', '/account', '/settings'])
})

test('every call carries the branch; a branch no longer theirs is forgotten and the call goes again', async () => {
  setBranch('gone')
  const s = open('/staff', { 'GET /auth/me': [fail(403, 'branch_forbidden'), { body: me({ branch: null }) }, { body: me() }] })
  await screen.findByText('Priya Das')
  const sent = vi.mocked(fetch).mock.calls.map(([url, init]) => [String(url), (init?.headers as Record<string, string>)?.['X-Branch-Id']])
  expect(sent[0]).toEqual(['/api/v1/app/tenant', undefined]) // the door needs no branch
  expect(s.count('GET /auth/me')).toBe(3) // refused, then without a branch, then with the first one
  expect(sent.find(([u]) => u.endsWith('/staff'))?.[1]).toBe('b1')
})

test('someone without staff rights sees no access', async () => {
  open('/staff', {}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: [] }))
  await screen.findByText('No access')
})

test('list: tiles, filters and the row menu', async () => {
  open('/staff')
  await screen.findByText('Priya Das')
  expect(screen.getByText('Bablu Mondal')).toBeTruthy()
  fireEvent.change(screen.getByLabelText('Access status'), { target: { value: 'none' } })
  expect(screen.queryByText('Priya Das')).toBeNull()
  fireEvent.change(screen.getByLabelText('Access status'), { target: { value: 'all' } })
  await user.type(screen.getByLabelText('Search employees'), 'priya.d')
  expect(screen.queryByText('Bablu Mondal')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Actions for Priya Das' }))
  expect(screen.getByRole('menuitem', { name: 'Reset password' })).toBeTruthy()
  expect(screen.getByRole('menuitem', { name: 'Disable login' })).toBeTruthy()
})

async function toLogin() {
  await user.click(await screen.findByRole('button', { name: 'Add employee' }))
  await user.click(screen.getByRole('button', { name: /Receptionist/ }))
  await user.click(screen.getByRole('button', { name: /Continue/ }))
}

test('add employee: checks each step, refusals go to their step, typed data stays, saves once', async () => {
  let release = () => {}
  const s = open('/staff', {
    'POST /staff': [
      fail(422, 'invalid_input', 'Check', { phone: 'Enter a valid Indian mobile number.' }),
      () => new Promise((done) => { release = () => done({ status: 201, body: { id: 's9', code: 'EMP-0009', login: { username: 'riya.kapoor', password: 'abcd-efgh-jkmn' } } }) }),
    ],
  })
  await toLogin()
  await user.click(screen.getByRole('button', { name: /Continue/ }))
  expect(screen.getByLabelText(/Full name/).getAttribute('aria-invalid')).toBe('true')
  await user.type(screen.getByLabelText(/Full name/), 'Riya Kapoor')
  await user.type(screen.getByLabelText(/Mobile number/), '12345')
  await user.click(screen.getByRole('button', { name: /Continue/ }))
  expect((screen.getByLabelText('Role') as HTMLSelectElement).value).toBe('r1') // suggested for the job
  await user.click(screen.getByRole('button', { name: /Continue/ }))
  expect((screen.getByLabelText(/Username/) as HTMLInputElement).value).toBe('riya.kapoor')
  expect(screen.getByRole('button', { name: /Email a link/ }).hasAttribute('disabled')).toBe(true) // no email given
  await user.click(screen.getByRole('button', { name: /Continue/ }))
  await user.click(screen.getByRole('button', { name: /Create employee/ }))
  // The server refused the mobile: back on the details step, with what was typed.
  await screen.findByText('Enter a valid Indian mobile number.')
  expect((screen.getByLabelText(/Full name/) as HTMLInputElement).value).toBe('Riya Kapoor')
  await user.clear(screen.getByLabelText(/Mobile number/))
  await user.type(screen.getByLabelText(/Mobile number/), '98300 12345')
  for (let i = 0; i < 3; i++) await user.click(screen.getByRole('button', { name: /Continue/ }))
  const create = screen.getByRole('button', { name: /Create employee/ })
  await user.click(create)
  await waitFor(() => expect(create.hasAttribute('disabled')).toBe(true))
  fireEvent.click(create)
  release()
  await screen.findByText('Riya Kapoor added')
  expect(s.count('POST /staff')).toBe(2)
  expect(s.calls.findLast((c) => c.route === 'POST /staff')?.body).toEqual({ jobType: 'receptionist', name: 'Riya Kapoor', phone: '98300 12345', email: '', gender: '', joinedOn: '',
    departmentId: '', branchId: 'b1', roleId: 'r1', login: { mode: 'slip', username: 'riya.kapoor' } })
  expect(screen.getByText('abcd-efgh-jkmn')).toBeTruthy()
  expect(screen.getByText(/Shown only once/)).toBeTruthy()
})

test('someone who may add but not assign or issue: told so, and nothing of the kind is sent', async () => {
  const s = open('/staff', { 'POST /staff': { status: 201, body: { id: 's9', code: 'EMP-0009', login: {} } } },
    me({ user: { id: 'u2', name: 'Neha', email: '', admin: false }, perms: ['staff:read', 'staff:create'] }))
  await toLogin()
  await user.type(screen.getByLabelText(/Full name/), 'Riya Kapoor')
  await user.type(screen.getByLabelText(/Mobile number/), '9830012345')
  await user.click(screen.getByRole('button', { name: /Continue/ }))
  expect(screen.getByText(/can add employees but not assign roles/)).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /Continue/ }))
  expect(screen.getByText(/Only someone allowed to create logins/)).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /Continue/ }))
  await user.click(screen.getByRole('button', { name: /Create employee/ }))
  await screen.findByText('Riya Kapoor added')
  const sent = s.calls.findLast((c) => c.route === 'POST /staff')?.body
  expect([sent.roleId, sent.login]).toEqual(['', { mode: 'none', username: '' }])
})

test('profile: roles per branch, saved together', async () => {
  const s = open('/staff', { 'PUT /staff/s1/roles': { status: 204 } })
  await user.click(await row('Priya Das'))
  const dialog = screen.getByRole('dialog', { name: 'Priya Das' })
  fireEvent.change(within(dialog).getByLabelText('Role'), { target: { value: 'r2' } })
  fireEvent.change(within(dialog).getByLabelText('At'), { target: { value: '' } })
  await user.click(within(dialog).getByRole('button', { name: 'Add' }))
  // An admin is one everywhere: the branch can't be chosen.
  fireEvent.change(within(dialog).getByLabelText('Role'), { target: { value: 'r0' } })
  expect(within(dialog).getByLabelText('At').hasAttribute('disabled')).toBe(true)
  await user.click(within(dialog).getByRole('button', { name: 'Save roles' }))
  await waitFor(() => expect(s.count('PUT /staff/s1/roles')).toBe(1))
  expect(s.calls.find((c) => c.route === 'PUT /staff/s1/roles')?.body).toEqual({ roles: [{ roleId: 'r1', branchId: 'b1' }, { roleId: 'r2', branchId: '' }] })
})

test('reset password: a new slip, shown once', async () => {
  const s = open('/staff', { 'POST /staff/s1/login': { body: { login: { username: 'priya.das', password: 'wxyz-2345-6789' } } } })
  await user.click(await screen.findByRole('button', { name: 'Actions for Priya Das' }))
  await user.click(screen.getByRole('menuitem', { name: 'Reset password' }))
  expect(screen.getByText(/stop working at once/)).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'Make slip' }))
  await screen.findByText('wxyz-2345-6789')
  expect(s.calls.find((c) => c.route === 'POST /staff/s1/login')?.body).toEqual({ login: { mode: 'slip', username: 'priya.das' } })
})

test('roles: tick, save; the admin role is locked; a taken name is caught', async () => {
  const s = open('/roles', { 'PUT /roles/r1': { status: 204 }, 'POST /roles': fail(409, 'role_exists', 'A role with this name exists.', { name: 'A role with this name exists.' }) })
  await user.click(await screen.findByRole('button', { name: /Receptionist/ }))
  const save = screen.getByRole('button', { name: 'Save changes' })
  expect(save.hasAttribute('disabled')).toBe(true)
  await user.click(screen.getByRole('checkbox', { name: /Book & reschedule/ }))
  expect(screen.getByText(/unsaved changes/)).toBeTruthy()
  await user.click(save)
  await waitFor(() => expect(s.count('PUT /roles/r1')).toBe(1))
  expect(s.calls.find((c) => c.route === 'PUT /roles/r1')?.body).toEqual({ name: 'Receptionist', description: 'Front desk', perms: ['patient:read'] })
  // A module the plan lacks can't be ticked.
  expect(screen.getByRole('checkbox', { name: /View payroll/ }).hasAttribute('disabled')).toBe(true)

  await user.click(screen.getByRole('button', { name: /Hospital Admin/ }))
  expect(screen.getByText(/Admin always has every permission/)).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Save changes' })).toBeNull()

  await user.click(screen.getByRole('button', { name: 'New role' }))
  await user.type(screen.getByLabelText(/Role name/), 'nurse')
  await user.click(screen.getByRole('button', { name: 'Create role' }))
  expect(screen.getByText('A role with this name exists.')).toBeTruthy() // caught before sending
  await user.clear(screen.getByLabelText(/Role name/))
  await user.type(screen.getByLabelText(/Role name/), 'Reception Lead')
  await user.click(screen.getByRole('button', { name: 'Create role' }))
  await screen.findByText('A role with this name exists.')
  expect((screen.getByLabelText(/Role name/) as HTMLInputElement).value).toBe('Reception Lead')
})

test('a printed slip: own password first; an admin then signs in again', async () => {
  const s = open('/', { 'POST /auth/password': [fail(422, 'invalid_input', 'Check', { password: 'Choose a new password, not the one on the slip.' }), { body: { signInAgain: true } }], 'POST /auth/logout': { status: 204 } },
    me({ user: { id: 'u1', name: 'Asha Rao', email: '', admin: true, mustChangePassword: true } }))
  await screen.findByText('Choose your own password')
  await user.type(screen.getByLabelText('New password'), 'a long password 1')
  await user.type(screen.getByLabelText('Repeat the password'), 'a long password 1')
  fireEvent.change(screen.getByLabelText('Security question'), { target: { value: 'birth_city' } })
  await user.type(screen.getByLabelText('Your answer'), 'Kolkata')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  await screen.findByText('Choose a new password, not the one on the slip.')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  await waitFor(() => expect(s.count('POST /auth/logout')).toBe(1))
  expect(s.calls.find((c) => c.route === 'POST /auth/password')?.body).toEqual({ password: 'a long password 1', question: 'birth_city', answer: 'Kolkata' })
})

test('an expired password: only a new one is asked for', async () => {
  const s = open('/', { 'POST /auth/password': { body: { signInAgain: false } } }, me({ user: { id: 'u1', name: 'Asha Rao', email: '', admin: true, mustChangePassword: true, passwordExpired: true } }))
  await screen.findByText('Your password has expired')
  expect(screen.queryByLabelText('Security question')).toBeNull()
  await user.type(screen.getByLabelText('New password'), 'a long password 2')
  await user.type(screen.getByLabelText('Repeat the password'), 'a long password 2')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))
  await screen.findByText('Dashboard', { selector: 'h1' })
  expect(s.calls.find((c) => c.route === 'POST /auth/password')?.body).toEqual({ password: 'a long password 2' })
})

test('an admin allows HMS support for a staff member, for a limited time', async () => {
  const s = open('/staff', { 'GET /staff/s1': [{ body: { ...priya, support: false, supportUntil: null } }, { body: { ...priya, support: true, supportUntil: '2026-12-14T10:00:00Z' } }], 'PUT /staff/s1/support-access': { status: 204 } })
  await user.click(await row('Priya Das'))
  await user.click(await screen.findByRole('button', { name: 'Allow for 24 hours' }))
  await screen.findByRole('button', { name: 'Turn off now' })
  expect(s.calls.find((c) => c.route === 'PUT /staff/s1/support-access')?.body).toEqual({ allow: true, hours: 24 })
})

test('someone who may add but not give logins asks the admin for one', async () => {
  const hr = me({ user: { id: 'u2', name: 'Neha', email: '', admin: false }, perms: ['staff:read', 'staff:create', 'staff:update'] })
  const s = open('/staff', { 'POST /staff': { status: 201, body: { id: 's9', code: 'EMP-0009', login: {} } }, 'POST /staff/s2/login/request': { status: 204 } }, hr)
  await user.click(await screen.findByRole('button', { name: 'Actions for Bablu Mondal' }))
  await user.click(screen.getByRole('menuitem', { name: 'Request login from admin' }))
  await waitFor(() => expect(s.count('POST /staff/s2/login/request')).toBe(1))
  await toLogin()
  await user.type(screen.getByLabelText(/Full name/), 'Riya Kapoor')
  await user.type(screen.getByLabelText(/Mobile number/), '9830012345')
  for (let i = 0; i < 2; i++) await user.click(screen.getByRole('button', { name: /Continue/ }))
  await user.click(screen.getByRole('checkbox', { name: /Request a login from the admin/ }))
  await user.click(screen.getByRole('button', { name: /Continue/ }))
  await user.click(screen.getByRole('button', { name: /Create employee/ }))
  await screen.findByText(/the admin has been told/)
  expect(s.calls.findLast((c) => c.route === 'POST /staff')?.body.requestLogin).toBe(true)
})
