import '../i18n/index.ts'
import { cleanup, configure } from '@testing-library/react'
import { afterEach } from 'vitest'

// Under a full `make check` the first test of a file also waits for its lazy page; 1 s was too tight.
configure({ asyncUtilTimeout: 5000 })

afterEach(() => {
  cleanup()
  localStorage.clear()
})
