import { CircleCheck, type LucideIcon } from 'lucide-react'
import type { Tone } from './styles.ts'

export type Toast = { id: number; title: string; text: string; tone: Tone; icon: LucideIcon; leaving: boolean }

let toasts: Toast[] = []
let lastId = 0
const listeners = new Set<() => void>()

function set(next: Toast[]) {
  toasts = next
  listeners.forEach((l) => l())
}

export function dismiss(id: number) {
  set(toasts.map((t) => (t.id === id ? { ...t, leaving: true } : t)))
  setTimeout(() => set(toasts.filter((t) => t.id !== id)), 250)
}

export function toast(title: string, text = '', tone: Tone = 'teal', icon: LucideIcon = CircleCheck) {
  const id = ++lastId
  set([...toasts, { id, title, text, tone, icon, leaving: false }])
  setTimeout(() => dismiss(id), 4500)
}

export const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => { listeners.delete(l) }
}
export const snapshot = () => toasts
