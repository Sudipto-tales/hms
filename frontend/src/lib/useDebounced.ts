import { useEffect, useState } from 'react'

/** v, once it has stopped changing for ms: a search box asks the server after typing pauses. */
export function useDebounced(v: string, ms = 250) {
  const [out, setOut] = useState(v)
  useEffect(() => {
    const id = setTimeout(() => setOut(v), ms)
    return () => clearTimeout(id)
  }, [v, ms])
  return out
}
