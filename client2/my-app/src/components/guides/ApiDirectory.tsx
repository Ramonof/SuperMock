import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useAuth } from '@/context/auth'
import apiClient from '@/utils/request'
import { BASE_URL } from '@/main'

export default function ApiDirectory() {
  const { isAuthenticated } = useAuth()
  const [query, setQuery] = useState('')
  const catalog = useQuery<{method:string, path:string}[]>({
    queryKey: ['operationCatalog'], enabled: isAuthenticated, retry: false,
    queryFn: async ({signal}) => (await apiClient({url: BASE_URL + '/operations', signal})).data,
  })
  if (!isAuthenticated) return <a href="/login?redirect=/about/api">Войти для просмотра каталога →</a>
  if (catalog.isError) return <button onClick={() => void catalog.refetch()}>Не удалось загрузить каталог. Повторить</button>
  if (!catalog.data) return <p role="status">Загрузка списка операций…</p>
  const terms = query.trim().toLowerCase().split(/\s+/)
  const rows = catalog.data.filter(op => terms.every(t => (op.method + ' ' + op.path).toLowerCase().includes(t)))
  return <div className="api-directory">
    <input type="search" aria-label="Фильтр операций" placeholder="Метод или путь" value={query} onChange={e => setQuery(e.target.value)} />
    <small role="status">Найдено {rows.length} из {catalog.data.length}</small>
    <ul>{rows.map(op => <li key={op.method + op.path}><b>{op.method}</b> <code>{op.path}</code></li>)}</ul>
  </div>
}
