import { useEffect, useState } from 'react'

type Health = { status: string; checks: Record<string, string>; host: string; version: string }

export default function App() {
  const [health, setHealth] = useState<Health | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    fetch('/api/healthz')
      .then(async (r) => {
        const body = (await r.json()) as Health
        setHealth(body)
      })
      .catch((e: unknown) => setError(String(e)))
  }, [])

  const sub = window.location.hostname.split('.')[0]

  return (
    <main className="wrap">
      <h1>HMS — local development</h1>
      <p className="muted">
        Host <code>{window.location.host}</code>
        {window.location.hostname.endsWith('.localhost') && <> · subdomain <code>{sub}</code></>}
      </p>
      {error && <p className="bad">API not reachable: {error}</p>}
      {!health && !error && <p className="muted">Checking API…</p>}
      {health && (
        <table>
          <tbody>
            <tr>
              <th>API</th>
              <td className={health.status === 'ok' ? 'good' : 'bad'}>
                {health.status} ({health.version})
              </td>
            </tr>
            {Object.entries(health.checks).map(([k, v]) => (
              <tr key={k}>
                <th>{k}</th>
                <td className={v === 'ok' ? 'good' : 'bad'}>{v}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </main>
  )
}
