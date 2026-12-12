const format = new Intl.DateTimeFormat('en-IN', { day: 'numeric', month: 'short', year: 'numeric' })
export const fmtDate = (iso: string) => format.format(new Date(iso))
const withTime = new Intl.DateTimeFormat('en-IN', { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' })
export const fmtDateTime = (iso: string) => withTime.format(new Date(iso))
