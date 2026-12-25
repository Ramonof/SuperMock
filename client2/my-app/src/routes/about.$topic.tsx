import { createFileRoute, Link } from '@tanstack/react-router'
import GuidePage from '@/components/guides/GuidePage'
import { isTopic } from '@/components/guides/catalog'

export const Route = createFileRoute('/about/$topic')({ component: TopicPage })

function TopicPage() {
  const {topic} = Route.useParams()
  return isTopic(topic) ? <GuidePage key={topic} topic={topic} /> : <section className="page-wrap" lang="ru">
    <h1 className="page-title">Статья не найдена</h1>
    <Link to="/about/overview">Перейти к документации</Link>
  </section>
}
