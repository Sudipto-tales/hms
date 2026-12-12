import { Check, CircleX, Clock, KeyRound, Lock, LogOut, PhoneCall, Timer, VenetianMask, X } from 'lucide-react'
import { useEffect, useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Segmented, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES, type Tone } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'
import { REJECT_REASONS, usePersonas, useReloadAccess, useResets, windowOpen, type PersonaRow, type ResetRow } from './access.ts'

type Tab = 'reset' | 'persona'

/** demo/assets/platform.js: PAGES.requests, reqTable. */
export default function AccessPage() {
  const { t } = useTranslation()
  const resets = useCan('reset:approve')
  const personas = useCan('persona:start')
  const [tab, setTab] = useState<Tab>(resets ? 'reset' : 'persona')
  const r = useResets(resets)
  const p = usePersonas(personas)
  const shown = tab === 'reset' ? r : p
  const waiting = r.data?.filter((x) => x.status === 'pending').length ?? 0
  const active = p.data?.filter((x) => x.status === 'active' || x.status === 'waiting').length ?? 0
  const tabs: [Tab, string, number][] = []
  if (resets) tabs.push(['reset', t('access.resets'), waiting])
  if (personas) tabs.push(['persona', t('access.personas'), active])

  return (
    <Page title={t('access.title')} sub={t('access.sub')} crumbs={[[t('shell.platform'), '/'], [t('access.title')]]}>
      {!tabs.length ? <div className={CARD}><NoAccess /></div> : (
        <div className="space-y-5">
          <section className={CARD}>
            <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
              <Segmented label={t('access.show')} value={tab} onChange={setTab} options={tabs} />
            </div>
            {!shown.data ? (shown.isError ? <Failed onRetry={() => void shown.refetch()} /> : <Loading />)
              : tab === 'reset' ? <Resets rows={r.data ?? []} /> : <Personas rows={p.data ?? []} />}
          </section>
          <div className="grid gap-4 md:grid-cols-2">
            <Note tone="sky" icon={KeyRound}><b>{t('access.windowNoteTitle')}</b> {t('access.windowNote')}</Note>
            <Note tone="amber" icon={VenetianMask}><b>{t('access.personaNoteTitle')}</b> {t('access.personaNote')}</Note>
          </div>
        </div>
      )}
    </Page>
  )
}

const RESET_BADGE: Record<ResetRow['status'], [Tone, typeof Clock | undefined]> = {
  pending: ['amber', Clock], approved: ['violet', Timer], otp_sent: ['violet', Timer], otp_ok: ['violet', Timer], done: ['emerald', Check],
  rejected: ['rose', undefined], expired: ['slate', undefined], replaced: ['slate', undefined], failed: ['rose', undefined],
}

function Row({ icon: Icon, tone, title, sub, badge, children }: { icon: typeof Clock; tone: Tone; title: ReactNode; sub: string; badge: ReactNode; children?: ReactNode }) {
  return (
    <li className="flex flex-wrap items-center gap-3 px-5 py-3.5">
      <span className={`grid h-10 w-10 shrink-0 place-items-center rounded-xl ${TONES[tone]}`}><Icon className="h-5 w-5" /></span>
      <div className="min-w-0 flex-1">
        <p className="text-sm font-semibold text-slate-900 dark:text-white">{title}</p>
        <p className="text-xs text-slate-500">{sub}</p>
      </div>
      {badge}
      <div className="flex items-center gap-2">{children}</div>
    </li>
  )
}

function Resets({ rows }: { rows: ResetRow[] }) {
  const { t } = useTranslation()
  const [approving, setApproving] = useState<ResetRow | null>(null)
  const [rejecting, setRejecting] = useState<ResetRow | null>(null)
  return (
    <>
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {rows.map((r) => {
          const [tone, icon] = RESET_BADGE[r.status]
          const open = windowOpen(r.status)
          return (
            <Row key={r.id} icon={KeyRound} tone="violet"
              title={<>{r.userName} <span className="font-normal text-slate-500">· {t('access.tenantAdmin')} · <Link to={`/tenants/${r.tenantId}`} className="hover:text-teal-700 hover:underline">{r.hospital}</Link></span></>}
              sub={`${t('access.resetLine', { n: r.attempt })} · ${fmtDateTime(r.requestedAt)}${r.decidedBy ? ' · ' + t('access.by', { name: r.decidedBy }) : ''}${r.status === 'rejected' && r.reason ? ' · ' + r.reason : ''}`}
              badge={<Badge tone={tone} icon={icon}>{t(`access.status.${r.status}`)}</Badge>}>
              {r.status === 'pending' && (
                <>
                  <Button icon={X} size="h-8 px-2.5" onClick={() => setRejecting(r)}>{t('access.reject')}</Button>
                  <Button kind="primary" icon={KeyRound} size="h-8 px-3" onClick={() => setApproving(r)}>{t('access.approve')}</Button>
                </>
              )}
              {open && r.windowEnds && <Countdown ends={r.windowEnds} />}
            </Row>
          )
        })}
        {!rows.length && <li className="px-5 py-10 text-center text-sm text-slate-500">{t('access.none')}</li>}
      </ul>
      {approving && <ApproveDialog row={approving} onClose={() => setApproving(null)} />}
      {rejecting && <RejectDialog row={rejecting} onClose={() => setRejecting(null)} />}
    </>
  )
}

export function Countdown({ ends }: { ends: string }) {
  const { t } = useTranslation()
  const [now, setNow] = useState(() => Date.now())
  const left = Math.max(0, Math.round((new Date(ends).getTime() - now) / 1000))
  useEffect(() => {
    if (left <= 0) return
    const timer = setTimeout(() => setNow(Date.now()), 1000)
    return () => clearTimeout(timer)
  }, [left])
  const time = `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`
  return <span className="rounded-lg bg-violet-50 px-2.5 py-1 font-mono text-sm font-bold text-violet-700 dark:bg-violet-500/10 dark:text-violet-300" role="timer" aria-label={t('access.left', { time })}>{time}</span>
}

function ApproveDialog({ row, onClose }: { row: ResetRow; onClose: () => void }) {
  const { t } = useTranslation()
  const id = useId()
  const submit = useSubmit()
  const reload = useReloadAccess()
  const [called, setCalled] = useState(false)
  const send = () => {
    if (!called) return submit.fail({ confirmed: t('access.confirmFirst') })
    void submit.run(async () => {
      await platform.post(`/tenants/${row.tenantId}/resets/${row.id}/approve`, { confirmed: true })
      toast(t('access.approved'), t('access.approvedText'), 'violet', Timer)
      reload()
      onClose()
    }, (e) => { if (e.code === 'already_decided') reload() })
  }
  return (
    <Modal title={t('access.approveTitle')} icon={KeyRound} tone="violet" size="max-w-md" sub={`${row.userName} · ${row.hospital}`} ok={t('access.approveOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <Note tone="amber" icon={PhoneCall}>{t('access.callFirst')} <span className="font-mono">{row.phone || t('access.noPhone')}</span></Note>
      <label className="mt-4 flex items-start gap-2 text-sm">
        <input type="checkbox" checked={called} onChange={(e) => setCalled(e.target.checked)} aria-describedby={submit.fields.confirmed ? `${id}-err` : undefined} className="mt-0.5 h-4 w-4 rounded border-slate-300 text-teal-600" /> {t('access.confirmed')}
      </label>
      {submit.fields.confirmed && <span id={`${id}-err`} className="text-xs font-medium text-rose-600">{submit.fields.confirmed}</span>}
      <p className="mt-3 text-xs text-slate-500">{t('access.onlyThere', { email: row.email })}</p>
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function RejectDialog({ row, onClose }: { row: ResetRow; onClose: () => void }) {
  const { t } = useTranslation()
  const id = useId()
  const submit = useSubmit()
  const reload = useReloadAccess()
  const [why, setWhy] = useState<(typeof REJECT_REASONS)[number] | ''>('')
  const [note, setNote] = useState('')
  const send = () => {
    const bad: Record<string, string> = {}
    if (!why) bad.why = t('tenants.chooseReason')
    if (why === 'other' && note.trim().length < 3) bad.reason = t('tenants.noteNeeded')
    if (Object.keys(bad).length) return submit.fail(bad)
    const reason = [why !== 'other' && why !== '' ? t(`access.reasons.${why}`) : '', note.trim()].filter(Boolean).join(' — ')
    void submit.run(async () => {
      await platform.post(`/tenants/${row.tenantId}/resets/${row.id}/reject`, { reason })
      toast(t('access.rejected'), row.userName, 'rose', X)
      reload()
      onClose()
    }, (e) => { if (e.code === 'already_decided') reload() })
  }
  return (
    <Modal title={t('access.rejectTitle')} icon={X} tone="rose" size="max-w-md" danger sub={`${row.userName} · ${row.hospital}`} ok={t('access.reject')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <fieldset aria-describedby={submit.fields.why ? `${id}-err` : undefined}>
          <legend className="mb-1.5 text-[13px] font-medium text-slate-700 dark:text-slate-300">{t('tenants.reason')} <span className="text-rose-500" aria-hidden>*</span></legend>
          <div className="grid gap-2 sm:grid-cols-2">
            {REJECT_REASONS.map((r) => (
              <label key={r} className="flex cursor-pointer items-center gap-2 rounded-xl border border-slate-200 px-3 py-2 text-[13px] has-[:checked]:border-teal-500 has-[:checked]:bg-teal-50/60 dark:border-slate-700 dark:has-[:checked]:bg-teal-500/10">
                <input type="radio" name="why" value={r} checked={why === r} onChange={() => setWhy(r)} className="h-4 w-4 text-teal-600" />{t(`access.reasons.${r}`)}
              </label>
            ))}
          </div>
          {submit.fields.why && <span id={`${id}-err`} className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{submit.fields.why}</span>}
        </fieldset>
        <TextArea label={t('tenants.note')} rows={2} maxLength={250} hint={t('access.reasonHint')} value={note} onChange={(e) => setNote(e.target.value)} error={submit.fields.reason} />
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}

const PERSONA_BADGE: Record<PersonaRow['status'], [Tone, typeof Clock | undefined]> = {
  waiting: ['amber', Clock], active: ['violet', VenetianMask], ended: ['slate', undefined], expired: ['slate', undefined], unused: ['slate', Lock],
}

function Personas({ rows }: { rows: PersonaRow[] }) {
  const { t } = useTranslation()
  const reload = useReloadAccess()
  const work = useSubmit()
  const end = (p: PersonaRow) => void work.run(async () => {
    await platform.post(`/tenants/${p.tenantId}/personas/${p.id}/end`)
    toast(t('access.ended'), t('access.endedText'), 'slate', LogOut)
    reload()
  }, (e) => { if (e.code === 'not_found') reload() })
  return (
    <>
      {work.error && <div className="px-5 pt-4"><Note tone="rose" icon={CircleX}>{work.error}</Note></div>}
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {rows.map((p) => {
          const [tone, icon] = PERSONA_BADGE[p.status]
          return (
            <Row key={p.id} icon={VenetianMask} tone="sky"
              title={<>{p.userName} <span className="font-normal text-slate-500">· <Link to={`/tenants/${p.tenantId}/users`} className="hover:text-teal-700 hover:underline">{p.hospital}</Link></span></>}
              sub={`${t('access.reasonLine', { reason: p.reason })} · ${t(p.write ? 'access.write' : 'access.readOnly')} · ${fmtDateTime(p.started)} · ${t('access.by', { name: p.by })}`}
              badge={<Badge tone={tone} icon={icon}>{t(`access.pstatus.${p.status}`)}</Badge>}>
              {p.status === 'active' && <Countdown ends={p.expires} />}
              {(p.status === 'active' || p.status === 'waiting') && <Button icon={LogOut} size="h-8 px-2.5" disabled={work.busy} onClick={() => end(p)}>{t('access.end')}</Button>}
            </Row>
          )
        })}
        {!rows.length && <li className="px-5 py-10 text-center text-sm text-slate-500">{t('access.nonePersona')}</li>}
      </ul>
    </>
  )
}
