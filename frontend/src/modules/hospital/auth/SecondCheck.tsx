import { Calculator, ChevronRight, Clock, LifeBuoy, ListRestart, LoaderCircle, Mail, MessageCircleQuestion, RefreshCw, ScanQrCode, Smartphone, TimerOff, type LucideIcon } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { emptyCode } from '../../../ui/otp.ts'
import { OtpInput } from '../../../ui/OtpInput.tsx'
import { Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import type { Me } from '../session.ts'
import { AccountChip } from './AccountChip.tsx'
import { Back, ErrorBox, INPUT, LINK, Primary, Resend, SECONDARY, Strong, Title } from './parts.tsx'

/** email is masked; question is its key. */
export type CheckInfo = { ticket: string; name: string; email: string; question: '' | 'birth_city' | 'first_school' | 'childhood_friend' | 'first_job_city' | 'favourite_teacher' }
type View = { at: 'qr' | 'another' | 'question' | 'email' } | { at: 'sum'; sum: string }
type Props = { check: CheckInfo; onBack: (why?: string) => void; onDone: (me: Me) => void; onCaptcha: (on: boolean) => void }
type Part = Omit<Props, 'onCaptcha'> & { go: (v: View) => void }

/** The check is over on the server: only the password can start a new one. */
const over = (e: ApiError) => e.code === 'ticket_expired' || e.code === 'sign_in_denied'

export function SecondCheck({ onCaptcha, ...props }: Props) {
  const [view, setView] = useState<View>({ at: 'qr' })
  const go = (v: View) => {
    onCaptcha(v.at === 'email' || v.at === 'sum')
    setView(v)
  }
  const part = { ...props, go }
  return (
    <div key={view.at} className="step-in">
      {view.at === 'qr' && <Qr {...part} />}
      {view.at === 'another' && <Another {...part} />}
      {view.at === 'question' && <Question {...part} />}
      {view.at === 'email' && <Email {...part} />}
      {view.at === 'sum' && <Sum {...part} first={view.sum} />}
    </div>
  )
}

/** A form of the check: when the check is over, it returns to the password. */
function useCheck(onBack: Props['onBack']) {
  const submit = useSubmit()
  const work = (job: () => Promise<void>, onError?: () => void) => submit.run(job, (e) => {
    onError?.()
    if (!over(e)) return false
    onBack(e.message)
    return true
  })
  return { ...submit, work }
}

const POLL_MS = 2000
type Qr = { url: string; image: string; seconds: number }

function Qr({ check, onBack, onDone, go }: Part) {
  const { t } = useTranslation()
  const [qr, setQr] = useState<Qr | null>(null)
  const [state, setState] = useState<'waiting' | 'scanned' | 'expired'>('waiting')
  const [left, setLeft] = useState(0)
  const [problem, setProblem] = useState('')
  const [nth, setNth] = useState(0)
  const calls = useRef({ onBack, onDone })
  useEffect(() => { calls.current = { onBack, onDone } })

  useEffect(() => {
    let gone = false
    let timer: ReturnType<typeof setTimeout>
    const failed = (e: unknown) => {
      if (gone) return true
      if (e instanceof ApiError && over(e)) {
        calls.current.onBack(e.message)
        return true
      }
      return false
    }
    async function poll() {
      try {
        const r = await hospital.post<{ me?: Me; state?: typeof state }>('/auth/check/status', { ticket: check.ticket })
        if (r.me) return calls.current.onDone(r.me) // even if this view has gone: the cookie is set
        if (gone) return
        setState(r.state!)
        if (r.state === 'expired') return
      } catch (e) {
        if (failed(e)) return
      }
      timer = setTimeout(() => void poll(), POLL_MS)
    }
    async function start() {
      try {
        const q = await hospital.post<Qr>('/auth/check/qr', { ticket: check.ticket })
        if (gone) return
        setQr(q)
        setState('waiting')
        setLeft(q.seconds)
        timer = setTimeout(() => void poll(), POLL_MS)
      } catch (e) {
        if (!failed(e)) setProblem((e as ApiError).message)
      }
    }
    void start()
    return () => {
      gone = true
      clearTimeout(timer)
    }
  }, [check.ticket, nth])

  useEffect(() => {
    if (left <= 0) return
    const timer = setTimeout(() => setLeft(left - 1), 1000)
    return () => clearTimeout(timer)
  }, [left])

  const again = useCallback(() => {
    setQr(null)
    setProblem('')
    setNth((n) => n + 1)
  }, [])

  const overlay = (Icon: LucideIcon, tone: string, text: string, button?: ReactNode) => (
    <div className="fade-in absolute inset-0 grid place-items-center bg-white/90 backdrop-blur-[2px]"><div className="flex flex-col items-center gap-2 px-3 text-center">
      <span className={`grid h-11 w-11 place-items-center rounded-full ${tone}`}><Icon className="h-5 w-5" /></span><span className="text-xs font-semibold text-slate-700">{text}</span>{button}</div></div>
  )
  const steps: ReactNode[] = [t('hlogin.scan1'), t('hlogin.scan2'), <Trans key="3" i18nKey="hlogin.scan3" values={{ email: check.email }} components={{ b: <Strong /> }} shouldUnescape />]

  return (
    <div>
      <Back onClick={() => onBack()}>{t('hlogin.otherAccount')}</Back>
      <Title sub={t('hlogin.verifySub')}>{t('hlogin.verifyTitle')}</Title>
      <div className="mt-5"><AccountChip name={check.name} email={check.email} /></div>
      <div className="flex flex-col items-center gap-6">
        <div className="relative shrink-0">
          <div className="relative grid h-48 w-48 place-items-center overflow-hidden rounded-2xl bg-white p-3 ring-1 ring-slate-200 dark:ring-slate-700">
            {qr ? <img src={qr.image} alt={t('hlogin.qrAlt')} className="h-full w-full" /> : !problem && <Loading />}
            {qr && state === 'waiting' && <span className="qr-scan" />}
            {state === 'scanned' && overlay(Smartphone, 'bg-sky-100 text-sky-600', t('hlogin.opened'))}
            {state === 'expired' && qr && overlay(TimerOff, 'bg-slate-100 text-slate-500', t('hlogin.expired'), <button type="button" onClick={again} className="mt-1 rounded-lg bg-teal-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-teal-700">{t('hlogin.getNew')}</button>)}
          </div>
          <span className="qr-corner -left-1.5 -top-1.5 rounded-tl-lg border-l-[3px] border-t-[3px]" /><span className="qr-corner -right-1.5 -top-1.5 rounded-tr-lg border-r-[3px] border-t-[3px]" />
          <span className="qr-corner -bottom-1.5 -left-1.5 rounded-bl-lg border-b-[3px] border-l-[3px]" /><span className="qr-corner -bottom-1.5 -right-1.5 rounded-br-lg border-b-[3px] border-r-[3px]" />
        </div>
        <ol className="w-full min-w-0 space-y-2.5 rounded-2xl border border-slate-200 p-4 text-sm text-slate-600 dark:border-slate-800 dark:text-slate-400">
          {steps.map((s, i) => <li key={i} className="flex items-start gap-2.5"><span className="grid h-5 w-5 shrink-0 place-items-center rounded-full bg-teal-50 text-[11px] font-bold text-teal-700 dark:bg-teal-500/15 dark:text-teal-300">{i + 1}</span><span className="min-w-0 flex-1 leading-5">{s}</span></li>)}
        </ol>
      </div>
      {problem ? <div className="mt-5"><ErrorBox>{problem}</ErrorBox></div> : (
        <div className="mt-5 flex items-center gap-2.5 rounded-xl bg-slate-50 px-3 py-2.5 text-sm text-slate-600 dark:bg-slate-950/60 dark:text-slate-400">
          {state === 'waiting' && <><span className="relative flex h-2.5 w-2.5 shrink-0"><span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-teal-400 opacity-60" /><span className="relative inline-flex h-2.5 w-2.5 rounded-full bg-teal-500" /></span>{t('hlogin.waiting')}</>}
          {state === 'scanned' && <><LoaderCircle className="h-4 w-4 shrink-0 animate-spin text-sky-500" />{t('hlogin.scanned')}</>}
          {state === 'expired' && <><Clock className="h-4 w-4 shrink-0 text-slate-400" />{t('hlogin.expiredText')}</>}
        </div>
      )}
      <div className="mt-2 flex items-center justify-between text-xs text-slate-500">
        <span>{state === 'waiting' && left > 0 && <Trans i18nKey="hlogin.expiresIn" values={{ time: `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}` }} components={{ b: <b className="font-mono font-semibold text-slate-700 dark:text-slate-300" /> }} />}</span>
        <button type="button" className={LINK} onClick={again}>{t('hlogin.newCode')}</button>
      </div>
      <div className="my-5 flex items-center gap-3 text-xs text-slate-400"><span className="h-px flex-1 bg-slate-200 dark:bg-slate-800" />{t('hlogin.cantScan')}<span className="h-px flex-1 bg-slate-200 dark:bg-slate-800" /></div>
      <button type="button" onClick={() => go({ at: 'another' })} className={SECONDARY}><ListRestart className="h-4 w-4" />{t('hlogin.another')}</button>
      {/* A phone can't open *.localhost. */}
      {import.meta.env.DEV && qr && <p className="mt-4 text-center text-xs"><a href={qr.url} target="_blank" rel="noopener noreferrer" className={LINK}>{t('hlogin.openPhone')}</a></p>}
    </div>
  )
}

function Another({ check, go }: Part) {
  const { t } = useTranslation()
  const option = (at: 'question' | 'email' | 'qr', Icon: LucideIcon, tone: string, title: string, sub: string) => (
    <button type="button" onClick={() => go({ at })} className="group flex w-full items-center gap-3.5 rounded-2xl border border-slate-200 p-3.5 text-left transition hover:border-teal-300 hover:bg-teal-50/40 dark:border-slate-800 dark:hover:border-teal-700 dark:hover:bg-teal-500/5">
      <span className={`grid h-10 w-10 shrink-0 place-items-center rounded-xl ${tone}`}><Icon className="h-5 w-5" /></span>
      <span className="min-w-0 flex-1"><span className="block text-sm font-semibold text-slate-900 dark:text-white">{title}</span><span className="block truncate text-xs text-slate-500">{sub}</span></span>
      <ChevronRight className="h-4 w-4 text-slate-400 transition group-hover:translate-x-0.5 group-hover:text-teal-600" />
    </button>
  )
  return (
    <div>
      <Back onClick={() => go({ at: 'qr' })}>{t('hlogin.backToQr')}</Back>
      <Title sub={t('hlogin.chooseSub')}>{t('hlogin.chooseTitle')}</Title>
      <div className="mt-6 space-y-2.5">
        {check.question && option('question', MessageCircleQuestion, 'bg-violet-50 text-violet-600 dark:bg-violet-500/15 dark:text-violet-300', t('hlogin.byQuestion'), t('hlogin.byQuestionSub'))}
        {option('email', Mail, 'bg-sky-50 text-sky-600 dark:bg-sky-500/15 dark:text-sky-300', t('hlogin.byEmail'), check.email)}
        {option('qr', ScanQrCode, 'bg-teal-50 text-teal-600 dark:bg-teal-500/15 dark:text-teal-300', t('hlogin.byQr'), t('hlogin.byQrSub'))}
      </div>
      <p className="mt-5 flex items-start gap-2 text-xs text-slate-500"><LifeBuoy className="mt-px h-3.5 w-3.5 shrink-0" />{t('hlogin.lost')}</p>
    </div>
  )
}

function Question({ check, onBack, onDone, go }: Part) {
  const { t } = useTranslation()
  const { form, busy, error, fields, work, fail } = useCheck(onBack)
  const [answer, setAnswer] = useState('')

  const send = () => {
    if (!answer.trim()) return fail({ answer: t('hlogin.answerFirst') })
    void work(async () => onDone((await hospital.post<{ me: Me }>('/auth/check/question', { ticket: check.ticket, answer })).me))
  }

  return (
    <div>
      <Back onClick={() => go({ at: 'another' })}>{t('hlogin.otherWays')}</Back>
      <span className="grid h-11 w-11 place-items-center rounded-2xl bg-violet-50 text-violet-600 dark:bg-violet-500/15 dark:text-violet-300"><MessageCircleQuestion className="h-5 w-5" /></span>
      <div className="mt-4"><Title sub={t('hlogin.questionSub')}>{t('hlogin.question')}</Title></div>
      <form ref={form} className="mt-6 space-y-4" noValidate onSubmit={(e) => { e.preventDefault(); send() }}>
        <div className="rounded-xl border-l-4 border-violet-400 bg-violet-50/60 px-4 py-3 text-[15px] font-medium text-slate-800 dark:bg-violet-500/10 dark:text-slate-100">{check.question && t(`questions.${check.question}`)}</div>
        <div>
          <label htmlFor="answer" className="mb-1.5 block text-sm font-medium text-slate-700 dark:text-slate-300">{t('hlogin.answer')}</label>
          <input id="answer" autoComplete="off" autoFocus maxLength={100} aria-invalid={!!(fields.answer || error)} value={answer} onChange={(e) => setAnswer(e.target.value)} className={`${INPUT} ${fields.answer ? 'invalid' : ''}`} />
        </div>
        <ErrorBox>{fields.answer || error}</ErrorBox>
        <Primary busy={busy}>{t('hlogin.verify')}</Primary>
      </form>
    </div>
  )
}

function Email({ check, onBack, go }: Part) {
  const { t } = useTranslation()
  const { busy, error, fields, work, fail } = useCheck(onBack)
  const [digits, setDigits] = useState(emptyCode)
  const [sent, setSent] = useState<{ nth: number; wait: number } | null>(null)
  const begun = useRef(false)

  const order = (again: boolean) => work(async () => {
    const { wait } = await hospital.post<{ wait: number }>('/auth/check/email', { ticket: check.ticket })
    setSent((was) => ({ nth: (was?.nth ?? 0) + 1, wait }))
    if (again) toast(t('hlogin.sent'), t('hlogin.sentText'))
  })
  useEffect(() => {
    if (begun.current) return
    begun.current = true
    void order(false)
    // oxlint-disable-next-line react/exhaustive-deps -- once, on opening
  }, [])

  const send = (code: string) => {
    if (!/^\d{6}$/.test(code)) return fail({}, t('login.sixDigits'))
    void work(async () => go({ at: 'sum', sum: (await hospital.post<{ sum: string }>('/auth/check/code', { ticket: check.ticket, code })).sum }), () => setDigits(emptyCode))
  }
  const problem = fields.code || error

  return (
    <div>
      <Back onClick={() => go({ at: 'another' })}>{t('hlogin.otherWays')}</Back>
      <span className="grid h-11 w-11 place-items-center rounded-2xl bg-sky-50 text-sky-600 dark:bg-sky-500/15 dark:text-sky-300"><Mail className="h-5 w-5" /></span>
      <div className="mt-4"><Title sub={<Trans i18nKey="hlogin.codeSub" values={{ email: check.email }} components={{ b: <Strong /> }} shouldUnescape />}>{t('hlogin.codeTitle')}</Title></div>
      <form className="mt-6 space-y-4" noValidate onSubmit={(e) => { e.preventDefault(); send(digits.join('')) }}>
        <OtpInput digits={digits} onChange={setDigits} onComplete={send} disabled={busy} invalid={!!problem} />
        <ErrorBox>{problem}</ErrorBox>
        <Primary busy={busy}>{t('hlogin.verifyCode')}</Primary>
      </form>
      <div className="mt-5 flex items-center justify-between text-sm">
        <span className="text-slate-500">{t('hlogin.noCode')}</span><Resend key={sent?.nth ?? 0} wait={sent?.wait ?? 0} onClick={() => void order(true)} />
      </div>
    </div>
  )
}

function Sum({ check, onBack, onDone, first }: Part & { first: string }) {
  const { t } = useTranslation()
  const { form, busy, error, fields, work, fail } = useCheck(onBack)
  const [sum, setSum] = useState(first)
  const [answer, setAnswer] = useState('')

  const ask = (typed: string) => work(async () => {
    const r = await hospital.post<{ me?: Me; sum?: string }>('/auth/check/sum', { ticket: check.ticket, answer: typed })
    if (r.me) return onDone(r.me)
    setSum(r.sum!)
    setAnswer('')
    if (typed) fail({}, t('hlogin.sumWrong'))
  })

  return (
    <div>
      <span className="grid h-11 w-11 place-items-center rounded-2xl bg-teal-50 text-teal-600 dark:bg-teal-500/15 dark:text-teal-300"><Calculator className="h-5 w-5" /></span>
      <div className="mt-4"><Title sub={t('hlogin.sumSub')}>{t('hlogin.sumTitle')}</Title></div>
      <form ref={form} className="mt-6 space-y-4" noValidate onSubmit={(e) => {
        e.preventDefault()
        if (!answer.trim()) return fail({}, t('hlogin.sumFirst'))
        void ask(answer.trim())
      }}>
        <div className="flex items-stretch gap-2">
          <Puzzle text={sum} />
          <button type="button" disabled={busy} onClick={() => void ask('')} aria-label={t('hlogin.newSum')} className="grid w-12 shrink-0 place-items-center rounded-xl border border-slate-200 text-slate-500 transition hover:bg-slate-50 hover:text-teal-600 dark:border-slate-700 dark:hover:bg-slate-800"><RefreshCw className="h-4 w-4" /></button>
        </div>
        <div>
          <label htmlFor="sum" className="mb-1.5 block text-sm font-medium text-slate-700 dark:text-slate-300">{t('hlogin.answer')}</label>
          <input id="sum" inputMode="numeric" autoComplete="off" autoFocus maxLength={5} placeholder="?" value={answer} onChange={(e) => setAnswer(e.target.value)} className={`${INPUT} font-mono text-lg`} />
        </div>
        <ErrorBox>{fields.answer || error}</ErrorBox>
        <Primary busy={busy}>{t('hlogin.next')}</Primary>
      </form>
    </div>
  )
}

const between = (a: number, b: number) => a + Math.random() * (b - a)

export function Puzzle({ text }: { text: string }) {
  const { t } = useTranslation()
  const canvas = useRef<HTMLCanvasElement>(null)

  useEffect(() => {
    const cv = canvas.current!
    const ctx = cv.getContext('2d')
    if (!ctx) return
    const { width: W, height: H } = cv
    const dark = document.documentElement.classList.contains('dark')
    const g = ctx.createLinearGradient(0, 0, W, H)
    g.addColorStop(0, dark ? '#0f172a' : '#f0fdfa')
    g.addColorStop(1, dark ? '#1e293b' : '#ecfeff')
    ctx.fillStyle = g
    ctx.fillRect(0, 0, W, H)
    for (let i = 0; i < 60; i++) {
      ctx.fillStyle = `rgba(${dark ? '148,163,184' : '15,118,110'},${Math.random() * 0.25})`
      ctx.beginPath()
      ctx.arc(Math.random() * W, Math.random() * H, Math.random() * 1.8, 0, 7)
      ctx.fill()
    }
    const chars = [...`${text} = ?`]
    ctx.font = '700 30px ui-monospace, SFMono-Regular, Menlo, monospace'
    ctx.textBaseline = 'middle'
    const widths = chars.map((c) => ctx.measureText(c).width + (c === ' ' ? -4 : 2))
    const palette = dark ? ['#5eead4', '#67e8f9', '#e2e8f0', '#fcd34d'] : ['#0f766e', '#155e75', '#334155', '#b45309']
    let x = (W - widths.reduce((s, w) => s + w, 0)) / 2
    chars.forEach((c, i) => {
      ctx.save()
      ctx.translate(x + widths[i] / 2, H / 2 + between(-6, 6))
      ctx.rotate(between(-0.25, 0.25))
      ctx.fillStyle = palette[i % palette.length]
      ctx.fillText(c, -ctx.measureText(c).width / 2, 0)
      ctx.restore()
      x += widths[i]
    })
    for (let i = 0; i < 4; i++) {
      ctx.strokeStyle = `rgba(${dark ? '148,163,184' : '71,85,105'},.35)`
      ctx.lineWidth = 1.2
      ctx.beginPath()
      ctx.moveTo(0, between(10, H - 10))
      ctx.bezierCurveTo(W / 3, between(0, H), (2 * W) / 3, between(0, H), W, between(10, H - 10))
      ctx.stroke()
    }
  }, [text])

  const [a, op, b] = text.split(' ')
  return <canvas ref={canvas} width={300} height={84} role="img" aria-label={t('hlogin.sumLabel', { a, b, op: t(`hlogin.ops.${op === '−' ? 'minus' : op === '×' ? 'times' : 'plus'}`) })} className="h-[84px] w-full min-w-0 flex-1 rounded-xl border border-slate-200 dark:border-slate-700" />
}
