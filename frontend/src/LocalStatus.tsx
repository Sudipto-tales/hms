import { useEffect, useState } from 'react'
import { Badge, Card, CardHead, Details } from './ui/display.tsx'

type Health = { status: string; checks: Record<string, string>; version: string }

const state = (s: string) => <Badge tone={s === 'ok' ? 'emerald' : 'rose'}>{s}</Badge>

/** Shown at the bare domain, where no app lives. */
export default function LocalStatus() {
  const [health, setHealth] = useState<Health | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    fetch('/api/healthz').then((r) => r.json()).then(setHealth, (e: unknown) => setError(String(e)))
  }, [])

  return (
    <main className="mx-auto max-w-lg px-4 py-16">
      <Card>
        <CardHead title="HMS — local development" sub={window.location.host} />
        <div className="p-5">
          {error && <p className="text-sm text-rose-600">API not reachable: {error}</p>}
          {health && <Details items={[['API', state(health.status)], ...Object.entries(health.checks).map(([k, v]): [string, React.ReactNode] => [k, state(v)])]} />}
        </div>
      </Card>
    </main>
  )
}
