import { useEffect } from 'react'
import { Link, useLocation } from '@tanstack/react-router'
import {
  LuArrowDown, LuArrowRight, LuBookOpen, LuCloud, LuCodeXml,
  LuGitCompare, LuHistory, LuNetwork, LuShieldCheck,
} from 'react-icons/lu'
import ProductHero, { SandboxLink } from '@/components/generic/ProductHero'
import { comparisonGuide, migrationSteps } from './comparison'
import ComparisonTable from './ComparisonTable'
import OrderPreview from './OrderPreview'
import { Search } from './GuidePage'
import './comparisonPage.css'

const categories = comparisonGuide.sections.filter(section => section.comparison)

function FeatureComparison() {
  const hash = useLocation({select: location => location.hash})
  const active = categories.find(category => category.id === hash) ?? categories[0]
  return <section className="product-width product-section" aria-labelledby="compare">
    <h2 id="compare">Что подходит вашей команде?</h2>
    <div className="product-choices">
      <div>
        <h3><LuCodeXml /> WireMock OSS</h3>
        <p>Если вы тестируете один сервис на JVM, храните заглушки рядом с кодом и запускайте их прямо из JUnit.</p>
      </div>
      <div>
        <h3><LuCloud /> WireMock Cloud</h3>
        <p>Если хотите передать обслуживание платформы провайдеру, собирайте API в общем облачном каталоге. Набор функций зависит от тарифа.</p>
      </div>
      <div>
        <h3><img src="/supermock.svg" width="32" height="32" alt="" /> SuperMock</h3>
        <p>Дайте команде общий веб-редактор и храните правила, журнал и состояние в своей инфраструктуре. Сервер и базу обслуживаете вы.</p>
      </div>
    </div>
    <div id={active.id} className="compare-detail">
      <nav aria-label="Категории сравнения">
        {categories.map(category => <Link key={category.id} to="/about/comparison" hash={category.id} activeOptions={{ includeHash: true }}
          aria-current={active.id === category.id ? 'location' : undefined}>{category.title}</Link>)}
      </nav>
      <p className="compare-summary">{active.paragraphs[0]}</p>
      <ComparisonTable data={active.comparison!} title={active.title} />
      <p className="compare-note">Нажмите на название возможности, чтобы открыть инструкцию SuperMock.</p>
    </div>
  </section>
}

function TeamBenefits() {
  return <section className="product-section product-band" aria-labelledby="benefits">
    <div className="product-width">
      <h2 id="benefits">Что изменится в работе команды</h2>
      <div className="product-benefits">
        <div>
          <LuNetwork />
          <h3>Команда редактирует заглушки в браузере</h3>
          <p>Разработчик импортирует OpenAPI, а тестировщик добавляет ответ 503 в браузере. Фронтенд и CI могут сразу проверить обработку ошибки по одному адресу.</p>
          <Link to="/about/$topic" params={{topic: 'editor'}}>Как устроен редактор <LuArrowRight /></Link>
        </div>
        <div>
          <LuShieldCheck />
          <h3>Видно, какой запрос нарушил контракт</h3>
          <p>Если клиент перестал передавать обязательное поле, мягкая проверка запишет нарушение в журнал. Включите строгую проверку, чтобы отклонять такие запросы.</p>
          <Link to="/about/$topic" params={{topic: 'contract'}} hash="validate">Настроить проверку OpenAPI <LuArrowRight /></Link>
        </div>
        <div>
          <LuHistory />
          <h3>Параллельные тесты не мешают друг другу</h3>
          <p>Используйте идентификатор запуска как контекст. Один тест сможет сбросить заказ, пока другой проверяет оплату. Состояние останется в PostgreSQL после перезапуска сервера.</p>
          <Link to="/about/$topic" params={{topic: 'variables'}} hash="sessions">Разделить сессии <LuArrowRight /></Link>
        </div>
      </div>
    </div>
  </section>
}

function Migration() {
  return <section className="product-width product-section product-steps" aria-labelledby="migration">
    <div>
      <h2 id="migration">Уже используете WireMock?</h2>
      <p>Начните с одного маршрута в отдельном проекте. Так вы сможете проверить совместимость до переноса остальных правил.</p>
      <Link className="primary-link" to="/projects">Открыть проекты <LuArrowRight /></Link>
    </div>
    <ol>
      {migrationSteps.map(step => <li key={step.topic}>
        <Link to="/about/$topic" params={{topic: step.topic}} hash={step.anchor}>{step.title} <LuArrowRight /></Link>
        <p>{step.text}</p>
      </li>)}
    </ol>
  </section>
}

export default function ComparisonPage() {
  useEffect(() => {
    const title = document.title
    document.title = 'SuperMock, WireMock OSS и WireMock Cloud — сравнение'
    return () => { document.title = title }
  }, [])
  return <article className="product-page" lang="ru">
    <ProductHero
      eyebrow={<><LuGitCompare /> {comparisonGuide.title}</>}
      title="Один стенд для всех."
      accent="Свои данные у каждого."
      intro={comparisonGuide.intro}
      actions={<><SandboxLink /><a href="#compare">Сравнить решения <LuArrowDown /></a></>}
    >
      <OrderPreview />
    </ProductHero>
    <nav className="compare-nav product-width" aria-label="На этой странице">
      <a href="#compare">Сравнение</a>
      <a href="#benefits">Преимущества</a>
      <a href="#migration">Переход с WireMock</a>
      <Link to="/about/overview"><LuBookOpen /> Документация</Link>
      <Search />
    </nav>
    <FeatureComparison />
    <TeamBenefits />
    <Migration />
  </article>
}
