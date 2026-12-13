import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, CircleX, Ellipsis, LockOpen, Mail, ShieldAlert, ShieldCheck, Smartphone, UserCheck, UserPlus, UserX, UsersRound } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note, Table, type Column } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Menu, MenuItem } from '../../../ui/Menu.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, initials, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { ROLE_TONE, ROLES } from '../roles.ts'
import { useCan, useMe, type Role } from '../session.ts'

export type Member = { id: string; name: string; email: string; role: Role; status: 'invited' | 'active' | 'disabled'; locked: boolean; mfa: boolean; lastLoginAt: string | null }

const useTeam = () => useQuery({ queryKey: ['team'], queryFn: async () => (await platform.get<{ members: Member[] }>('/team')).members })

// Doc 08 §3.1 with the Developer role (G5); the same matrix as platformauth/roles.go.
const MATRIX: [string, string][] = [
  ['tenants', 'o'], ['deactivate', 'o'], ['plans', 'o'], ['payments', 'of'], ['subscriptions', 'of'], ['kyc', 'of'], ['accounts', 'o'],
  ['resets', 'os'], ['persona', 'os'], ['system', 'od'], ['health', 'osvd'], ['deploys', 'od'], ['team', 'o'], ['view', 'ofsdv'],
]
const MATRIX_ROLES: Role[] = ['owner', 'finance', 'support', 'developer', 'viewer']

export default function TeamPage() {
  const { t } = useTranslation()
  const allowed = useCan('team:manage')
  const [inviting, setInviting] = useState(false)
  const crumbs: [string, string?][] = [[t('shell.platform'), '/'], [t('team.title')]]
  if (!allowed) return <Page title={t('team.title')} crumbs={crumbs}><NoAccess /></Page>
  return (
    <Page title={t('team.title')} sub={t('team.sub')} crumbs={crumbs} actions={<Button kind="primary" icon={UserPlus} size="h-10 px-4" onClick={() => setInviting(true)}>{t('team.invite')}</Button>}>
      <div className="space-y-5">
        <Members />
        <section className={CARD}>
          <CardHead title={t('team.matrix')} />
          <Table minWidth="640px" rowKey={(r) => r[0]} rows={MATRIX} columns={[
            { head: t('team.permission'), cell: ([k]) => t(`team.perms.${k as 'view'}`) },
            ...MATRIX_ROLES.map((role): Column<[string, string]> => ({ head: t(`roles.${role}`), cell: ([, who]) => who.includes(role[0]) ? <Check className="h-4 w-4 text-emerald-600" aria-label={t('team.yes')} /> : <span className="text-slate-300" aria-label={t('team.no')}>—</span> })),
          ]} />
        </section>
      </div>
      {inviting && <InviteDialog onClose={() => setInviting(false)} />}
    </Page>
  )
}

function Members() {
  const { t } = useTranslation()
  const me = useMe()
  const queries = useQueryClient()
  const { data, isError, refetch } = useTeam()
  const work = useSubmit()
  if (!data) return <section className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</section>
  const act = (m: Member, path: string, body: unknown, done: string) => void work.run(async () => {
    const r = path === 'role' ? await platform.put<{ member: Member; emailSent?: boolean }>(`/team/${m.id}/role`, body) : await platform.post<{ member: Member; emailSent?: boolean }>(`/team/${m.id}/${path}`)
    queries.setQueryData<Member[]>(['team'], (old) => old?.map((x) => (x.id === m.id ? r.member : x)))
    toast(done, m.name, 'teal', Check)
    if (r.emailSent === false) toast(t('team.mailFailed'), m.email, 'amber', Mail)
  }, (e) => {
    toast(t('team.notChanged'), e.message, 'rose', CircleX)
    void refetch()
    return true
  })
  const status = (m: Member) => m.status === 'active' ? (m.locked ? <Badge tone="rose" icon={ShieldAlert}>{t('team.locked')}</Badge> : <Badge tone="emerald">{t('team.active')}</Badge>) : m.status === 'invited' ? <Badge tone="amber">{t('team.invited')}</Badge> : <Badge>{t('team.disabled')}</Badge>
  return (
    <section className={CARD}>
      <Table minWidth="820px" rowKey={(m) => m.id} rows={data} empty={<Empty icon={UsersRound} title={t('team.none')} />} rowClass={() => 'hover:bg-slate-50 dark:hover:bg-slate-800/40'} columns={[
        { head: t('team.member'), cell: (m) => (
          <div className="flex items-center gap-3"><span className={`grid h-9 w-9 place-items-center rounded-full text-xs font-bold ${TONES[ROLE_TONE[m.role]]}`}>{initials(m.name)}</span><div><p className="font-medium">{m.name}{m.id === me.user.id && <span className="text-xs text-slate-400"> {t('team.you')}</span>}</p><p className="text-xs text-slate-500">{m.email}</p></div></div>
        ) },
        { head: t('team.role'), cell: (m) => m.id === me.user.id ? <Badge tone={ROLE_TONE[m.role]}>{t(`roles.${m.role}`)}</Badge> : (
          <select className="adm-select" value={m.role} disabled={work.busy} aria-label={t('team.roleOf', { name: m.name })} onChange={(e) => act(m, 'role', { role: e.target.value }, t('team.roleChanged'))}>
            {ROLES.map((r) => <option key={r} value={r}>{t(`roles.${r}`)}</option>)}
          </select>
        ) },
        { head: t('team.twoStep'), cell: (m) => m.mfa ? <Badge tone="emerald" icon={ShieldCheck}>{t('team.mfaOn')}</Badge> : <Badge tone="amber" icon={ShieldAlert}>{t('team.mfaOff')}</Badge> },
        { head: t('team.lastSignIn'), cell: (m) => m.lastLoginAt ? fmtDateTime(m.lastLoginAt) : '—' },
        { head: t('team.status'), cell: status },
        { head: t('team.actions'), right: true, className: 'pr-4', cell: (m) => m.id === me.user.id ? null : (
          <div className="flex justify-end gap-1">
            <Button icon={m.status === 'disabled' ? UserCheck : UserX} size="h-8 px-2.5" disabled={work.busy} onClick={() => act(m, m.status === 'disabled' ? 'enable' : 'disable', undefined, t(m.status === 'disabled' ? 'team.enabled' : 'team.disabledDone'))}>{t(m.status === 'disabled' ? 'team.enable' : 'team.disable')}</Button>
            {(m.status === 'invited' || m.locked || m.status === 'active') && (
              <Menu label={t('team.more', { name: m.name })} width="w-60" trigger={<Ellipsis className="h-4 w-4" />}>
                {(close) => <>
                  {m.status === 'invited' && <MenuItem icon={Mail} onClick={() => { close(); act(m, 'invite', undefined, t('team.resent')) }}>{t('team.resend')}</MenuItem>}
                  {m.locked && <MenuItem icon={LockOpen} onClick={() => { close(); act(m, 'unlock', undefined, t('team.unlocked')) }}>{t('team.unlock')}</MenuItem>}
                  {m.status === 'active' && <MenuItem icon={Smartphone} danger onClick={() => { close(); act(m, 'reset-mfa', undefined, t('team.mfaReset')) }}>{t('team.resetMfa')}</MenuItem>}
                </>}
              </Menu>
            )}
          </div>
        ) },
      ]} />
    </section>
  )
}

function InviteDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('support')
  const send = () => {
    const bad: Record<string, string> = {}
    if (!name.trim()) bad.name = t('common.required')
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim())) bad.email = t('team.validEmail')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await platform.post<{ member: Member; emailSent: boolean }>('/team', { name: name.trim(), email: email.trim(), role })
      queries.setQueryData<Member[]>(['team'], (old) => old && [...old, r.member].sort((a, b) => a.name.localeCompare(b.name)))
      if (r.emailSent) toast(t('team.sent'), r.member.email, 'teal', Mail)
      else toast(t('team.mailFailed'), r.member.email, 'amber', Mail)
      onClose()
    })
  }
  return (
    <Modal title={t('team.inviteTitle')} icon={UserPlus} size="max-w-md" ok={t('team.send')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4">
        <Field label={t('team.name')} required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} />
        <Field label={t('team.email')} required type="email" maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)} error={submit.fields.email} />
        <Select label={t('team.role')} value={role} onChange={(e) => setRole(e.target.value as Role)} error={submit.fields.role} options={ROLES.map((r) => [r, `${t(`roles.${r}`)} — ${t(`team.roleText.${r}`)}`])} />
      </div>
      <div className="mt-4"><Note tone="sky" icon={ShieldCheck}>{t('team.mfaNote')}</Note></div>
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
