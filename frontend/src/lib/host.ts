/** The subdomain in front of the base domain: `sun.localhost` → `sun`; null when there is none. */
export function subdomain(hostname: string, base = 'localhost'): string | null {
  const host = hostname.toLowerCase()
  const suffix = '.' + base
  return host.endsWith(suffix) && host.length > suffix.length ? host.slice(0, -suffix.length) : null
}
