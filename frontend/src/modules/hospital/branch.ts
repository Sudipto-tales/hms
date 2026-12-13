import { store } from '../../lib/store.ts'
import { hospital } from './api.ts'

// One hospital per address, so one key is enough.
const KEY = 'hms-branch'

let current = store.get(KEY) ?? ''

export const branchId = () => current

export function setBranch(id: string) {
  current = id
  store.set(KEY, id)
}

hospital.hooks.headers = (): Record<string, string> => (current ? { 'X-Branch-Id': current } : {})
hospital.hooks.onBranchGone = () => {
  if (!current) return false
  setBranch('')
  return true
}
