import { ArrowRight, Bot, SendHorizontal, ShieldCheck, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { IconButton } from '../../../ui/Button.tsx'
import { MENU } from '../menu.ts'
import { useMe } from '../session.ts'
import { answers, starters, TOPICS, type Answer, type Topic } from './help.ts'

type Said = { id: number; text: string; found: Answer[] }

/** demo assistant.js, v1: it answers from its own list and opens pages. Nothing typed here leaves the browser. */
export function Helper() {
  const { t } = useTranslation()
  const me = useMe()
  const go = useNavigate()
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const [said, setSaid] = useState<Said[]>([])
  const end = useRef<HTMLDivElement>(null)
  const fab = useRef<HTMLButtonElement>(null)
  const say = (topic: Topic) => t(`helper.topics.${topic}`, { returnObjects: true }) as unknown as string[]
  useEffect(() => { end.current?.scrollIntoView?.({ block: 'end' }) }, [said, open])
  const ask = (q: string) => {
    if (!q.trim()) return
    setSaid((s) => [...s.slice(-19), { id: (s.at(-1)?.id ?? 0) + 1, text: q.trim(), found: answers(q, me, say, (l) => t(`hshell.${l}`)) }])
    setText('')
  }
  const close = () => { setOpen(false); fab.current?.focus() }
  const visit = (to: string) => { close(); void go(to) }
  const link = (to: string) => <button type="button" className="mt-2 inline-flex items-center gap-1.5 rounded-lg bg-teal-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-teal-700" onClick={() => visit(to)}>{t('helper.goTo', { page: t(`hshell.${MENU.find((e) => e.to === to)!.label}`) })}<ArrowRight className="h-3.5 w-3.5" /></button>
  const chips = (list: Topic[]) => <div className="mt-2 flex flex-wrap gap-1.5">{list.map((x) => <button key={x} type="button" className="rounded-full border border-slate-200 px-3 py-1 text-left text-xs font-medium hover:border-teal-400 dark:border-slate-700" onClick={() => ask(say(x)[0]!)}>{say(x)[0]}</button>)}</div>
  const bubble = 'max-w-[88%] rounded-2xl px-3.5 py-2.5 text-[13px] leading-relaxed'
  return (
    <div className="print:hidden">
      {open && (
        <div role="dialog" aria-label={t('helper.title')} onKeyDown={(e) => { if (e.key === 'Escape') close() }}
          className="fixed bottom-20 right-4 z-[56] flex h-[min(540px,calc(100dvh-110px))] w-[min(380px,calc(100vw-32px))] flex-col overflow-hidden rounded-3xl border border-slate-200 bg-white shadow-2xl sm:right-6 dark:border-slate-700 dark:bg-slate-900">
          <div className="flex items-center gap-3 bg-teal-700 px-4 py-3 text-white"><Bot className="h-6 w-6" /><div className="flex-1"><p className="text-sm font-semibold">{t('helper.title')}</p><p className="text-xs text-teal-50">{t('helper.sub')}</p></div>
            <button type="button" className="rounded-lg p-1.5 hover:bg-white/15" aria-label={t('common.close')} onClick={close}><X className="h-5 w-5" /></button></div>
          <div className="thin-scroll flex-1 space-y-3 overflow-y-auto p-4" role="log" aria-live="polite">
            <div className={`${bubble} bg-slate-100 dark:bg-slate-800`}>{t('helper.hello', { name: me.user.name.split(' ')[0] })}{chips(starters(me))}</div>
            {said.map(({ id, text: q, found }) => {
              const [first, ...rest] = found, others = rest.flatMap((a) => ('topic' in a ? [a.topic] : []))
              return (
                <div key={id} className="space-y-3">
                  <div className={`${bubble} ml-auto w-fit bg-teal-600 text-white`}>{q}</div>
                  <div className={`${bubble} bg-slate-100 dark:bg-slate-800`}>
                    {!first ? t('helper.none') : 'topic' in first ? <>{say(first.topic)[1]}{first.access === 'open' ? TOPICS[first.topic].to && <div>{link(TOPICS[first.topic].to!)}</div> : <p className="mt-2 font-medium">{t(first.access === 'off' ? 'helper.off' : 'helper.noRole')}</p>}</>
                      : <>{t('helper.page', { page: first.label })}<div>{link(first.page)}</div></>}
                    {others.length > 0 && <><p className="mt-3 text-xs text-slate-500">{t('helper.more')}</p>{chips(others)}</>}
                  </div>
                </div>
              )
            })}
            <div ref={end} />
          </div>
          <form className="flex items-center gap-2 border-t border-slate-200 p-3 dark:border-slate-800" onSubmit={(e) => { e.preventDefault(); ask(text) }}>
            <input autoFocus className="field" aria-label={t('helper.ask')} placeholder={t('helper.askPh')} value={text} onChange={(e) => setText(e.target.value)} maxLength={200} autoComplete="off" />
            <IconButton type="submit" icon={SendHorizontal} label={t('helper.send')} />
          </form>
          <p className="flex gap-1.5 px-4 pb-3 text-[11px] text-slate-500"><ShieldCheck className="mt-px h-3.5 w-3.5 shrink-0" />{t('helper.private')}</p>
        </div>
      )}
      <button ref={fab} type="button" data-tour="helper" aria-expanded={open} aria-label={t(open ? 'helper.close' : 'helper.open')} onClick={() => (open ? close() : setOpen(true))}
        className="fixed bottom-4 right-4 z-[56] grid h-12 w-12 place-items-center rounded-full bg-teal-700 text-white shadow-lg ring-4 ring-white/60 transition hover:bg-teal-800 sm:right-6 dark:ring-slate-900/60"><Bot className="h-6 w-6" /></button>
    </div>
  )
}
