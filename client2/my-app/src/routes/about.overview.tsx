import { createFileRoute } from '@tanstack/react-router'
import GuidePage from '@/components/guides/GuidePage'

export const Route = createFileRoute('/about/overview')({ component: Overview })

function Overview() {
  return <GuidePage topic="overview" />
}
