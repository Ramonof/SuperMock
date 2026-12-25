import GuidePage from '@/components/guides/GuidePage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/about/comparison')({
  component: () => <GuidePage topic="comparison" />,
})
