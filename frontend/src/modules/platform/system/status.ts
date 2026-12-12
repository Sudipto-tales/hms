import { CircleCheck, CircleHelp, OctagonAlert, TriangleAlert, type LucideIcon } from 'lucide-react'
import type { Tone } from '../../../ui/styles.ts'

export type Status = 'ok' | 'warn' | 'fail' | 'unknown'

// The demo's ST, plus "couldn't run".
export const ST: Record<Status, [Tone, LucideIcon]> = { ok: ['emerald', CircleCheck], warn: ['amber', TriangleAlert], fail: ['rose', OctagonAlert], unknown: ['slate', CircleHelp] }
