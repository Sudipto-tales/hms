import { CircleX } from 'lucide-react'
import { Component, type ReactNode } from 'react'
import i18n from '../i18n/index.ts'
import { Button } from './Button.tsx'
import { Empty } from './states.tsx'

/** One broken module shows this instead of taking the whole app down. */
export class ErrorBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  override state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  override render() {
    if (!this.state.failed) return this.props.children
    return <Empty icon={CircleX} tone="rose" title={i18n.t('common.crashed')} text={i18n.t('common.crashedText')} action={<Button onClick={() => this.setState({ failed: false })}>{i18n.t('common.tryAgain')}</Button>} />
  }
}
