import { Compass } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { Button } from '../../ui/Button.tsx'
import { Empty } from '../../ui/states.tsx'

export function NotFound() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  return <Empty icon={Compass} title={t('common.notFound')} text={t('common.notFoundText')} action={<Button kind="primary" onClick={() => void navigate('/')}>{t('common.goHome')}</Button>} />
}
