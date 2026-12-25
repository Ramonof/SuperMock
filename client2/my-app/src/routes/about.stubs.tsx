import { createFileRoute, Navigate, useLocation } from '@tanstack/react-router'
import GuidePage from '@/components/guides/GuidePage'
import { isTopic } from '@/components/guides/catalog'

export const Route = createFileRoute('/about/stubs')({ component: Stubs })

function Stubs() {
  const hash = useLocation({select: location => location.hash})
  if (hash !== 'stubs' && isTopic(hash)) return <Navigate replace to="/about/$topic" params={{topic:hash}} />
  return <GuidePage topic="stubs" />
}
