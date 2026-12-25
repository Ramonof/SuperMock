import ComparisonPage from '@/components/guides/ComparisonPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/about/comparison')({
  component: ComparisonPage,
})
