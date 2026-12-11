const format = new Intl.DateTimeFormat('en-IN', { day: 'numeric', month: 'short', year: 'numeric' })
export const fmtDate = (iso: string) => format.format(new Date(iso))
