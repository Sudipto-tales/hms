import { createApi } from '../../lib/api.ts'

const prefix = '/api/v1/app'
export const hospital = createApi(prefix)

/** For calls that need no sign-in: they don't restart the server's idle clock, so must not restart ours. */
export const doorApi = createApi(prefix)
