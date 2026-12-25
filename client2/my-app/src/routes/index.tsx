import { useEffect } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { LuArrowRight, LuBraces, LuMonitor, LuScanSearch, LuTimer } from 'react-icons/lu'
import { useAuth } from '@/context/auth'
import ProductHero, { SandboxLink } from '@/components/generic/ProductHero'
import ResponsePreview from '@/components/generic/ResponsePreview'

export const Route = createFileRoute('/')({ component: Index })

function UseCases() {
  return <section className="product-width product-section" aria-labelledby="team">
    <h2 id="team">Один стенд для всей команды</h2>
    <div className="product-benefits">
      <div>
        <LuMonitor />
        <h3>Фронтенд работает по контракту</h3>
        <p>Импортируйте OpenAPI и подключите приложение к готовым заглушкам. Проверьте экран с заказами и пустой список.</p>
        <Link to="/about/$topic" params={{topic: 'tools'}} hash="choose">Как импортировать API <LuArrowRight /></Link>
      </div>
      <div>
        <LuTimer />
        <h3>QA воспроизводит сбои</h3>
        <p>Замедлите ответ или верните ошибку 503. Проверьте, когда клиент прервёт ожидание и предложит пользователю повторить запрос.</p>
        <Link to="/about/$topic" params={{topic: 'chaos'}}>Как имитировать сбои <LuArrowRight /></Link>
      </div>
      <div>
        <LuScanSearch />
        <h3>Бэкенд находит причину ошибки</h3>
        <p>Откройте журнал и найдите вызов, который вернул 404. Сравните путь, заголовки и тело запроса с условиями заглушки.</p>
        <Link to="/about/$topic" params={{topic: 'log'}}>Как работать с журналом <LuArrowRight /></Link>
      </div>
    </div>
  </section>
}

function Index() {
  const { isAuthenticated } = useAuth()
  useEffect(() => {
    const title = document.title
    document.title = 'SuperMock — заглушки API для разработки и тестирования'
    return () => { document.title = title }
  }, [])
  const projects = <Link to="/projects" className="primary-link">
    {isAuthenticated ? 'Открыть проекты' : 'Создать проект'} <LuArrowRight />
  </Link>

  return <article className="product-page" lang="ru">
    <ProductHero
      eyebrow={<><LuBraces /> REST · GraphQL · gRPC</>}
      title="API ещё не готов."
      accent="Тесты уже идут."
      intro="Создайте заглушку API в SuperMock и поделитесь адресом с командой. Меняйте ответы в браузере, чтобы проверить и успешный заказ, и ошибку 503."
      actions={<>
        {isAuthenticated ? projects : <SandboxLink />}
        <Link to="/about/comparison">Сравнить с WireMock <LuArrowRight /></Link>
      </>}
    >
      <ResponsePreview />
    </ProductHero>
    <UseCases />
    <section className="product-band product-section" aria-labelledby="start">
      <div className="product-width product-steps">
        <div>
          <h2 id="start">Стенд в вашей сети</h2>
          <p>Разверните SuperMock с PostgreSQL на своём сервере. Правила, журнал запросов и состояние тестов останутся в вашей инфраструктуре.</p>
          {isAuthenticated ? <SandboxLink /> : projects}
        </div>
        <ol>
          <li>
            <Link to="/about/overview" hash="launch">Запустите демо <LuArrowRight /></Link>
            <p>Начните с готовых проектов и отправьте первый запрос из браузера.</p>
          </li>
          <li>
            <Link to="/about/stubs">Создайте заглушку <LuArrowRight /></Link>
            <p>Укажите метод и путь, выберите код ответа и вставьте JSON. Для готовых правил доступен импорт из WireMock, Postman и HAR.</p>
          </li>
          <li>
            <Link to="/about/$topic" params={{topic: 'variables'}} hash="sessions">Разделите тестовые сессии <LuArrowRight /></Link>
            <p>Передавайте идентификатор запуска в заголовке. Два теста смогут менять статус одного заказа независимо друг от друга.</p>
          </li>
        </ol>
      </div>
    </section>
  </article>
}
