import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { LuArrowLeft, LuArrowRight, LuBookOpen, LuBraces, LuCheck, LuChevronDown, LuCopy, LuList, LuSearch, LuX } from 'react-icons/lu'
import { groups, guides, searchGuides, topics, type Topic } from './catalog'
import type { Section } from './articles'
import ComparisonTable from './ComparisonTable'
import ApiDirectory from './ApiDirectory'
import './guides.css'

function GuideLink({topic, active, children, follow}: {topic: Topic, active?: boolean, children?: ReactNode, follow?: () => void}) {
  return <Link to="/about/$topic" params={{topic}} aria-current={active ? 'page' : undefined} onClick={follow}>
    {children ?? guides[topic].title}
  </Link>
}

function Search() {
  const dialog = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  function open() {
    if (document.querySelector('dialog[open]')) return
    dialog.current?.showModal()
    input.current?.focus()
  }
  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        open()
      }
    }
    window.addEventListener('keydown', shortcut)
    return () => window.removeEventListener('keydown', shortcut)
  }, [])
  const results = searchGuides(query)
  return <>
    <button type="button" className="guide-search" onClick={open}><LuSearch /> Поиск <kbd>Ctrl K</kbd></button>
    <dialog ref={dialog} className="guide-dialog" aria-label="Поиск по документации" onClose={() => setQuery('')}>
      <div><LuSearch /><input type="search" aria-label="Поиск по документации" ref={input}
        value={query} onChange={event => setQuery(event.target.value)} placeholder="Введите тему или название кнопки"
        onKeyDown={event => {
          if (event.key === 'Enter' && !event.nativeEvent.isComposing) dialog.current?.querySelector('a')?.click()
        }} />
        <button type="button" aria-label="Закрыть поиск" onClick={() => dialog.current?.close()}><LuX /></button>
      </div>
      <nav aria-label="Результаты поиска">
        {results.length === 0 && <p role="status">Совпадений нет. Попробуйте другое слово.</p>}
        {results.map(key => <GuideLink key={key} topic={key} follow={() => dialog.current?.close()}>
          <small>{guides[key].group}</small>{guides[key].title}
        </GuideLink>)}
      </nav>
    </dialog>
  </>
}

function RichText({text}: {text: string}) {
  return <>{text.split('`').map((part, i) => i % 2 ? <code key={i}>{part}</code> : part)}</>
}

function Example({example}: {example: NonNullable<Section['example']>}) {
  const [copy, setCopy] = useState<'done' | 'error'>()
  async function copyCode() {
    try {
      await navigator.clipboard.writeText(example.code)
      setCopy('done')
    } catch { setCopy('error') }
  }
  return <>
    <figure className="guide-code">
      <figcaption>{example.language}
        <button type="button" onClick={copyCode}>{copy === 'done' ? <LuCheck /> : <LuCopy />}
          {copy === 'done' ? 'Скопировано' : 'Копировать'}</button>
      </figcaption>
      <pre><code>{example.code}</code></pre>
      {copy === 'error' && <p role="status">Выделите и скопируйте пример вручную.</p>}
    </figure>
    <p className="guide-result"><RichText text={example.result} /></p>
  </>
}

function Contents({sections}: {sections: Section[]}) {
  const [active, setActive] = useState(sections[0].id)
  useEffect(() => {
    function update() {
      const current = sections.filter(s => (document.getElementById(s.id)?.getBoundingClientRect().top ?? Infinity) <= 175)
      const bottom = window.scrollY + innerHeight >= document.documentElement.scrollHeight - 2
      setActive((bottom ? sections.at(-1) : current.at(-1))?.id ?? sections[0].id)
    }
    update()
    window.addEventListener('scroll', update, {passive:true})
    window.addEventListener('resize', update)
    return () => {
      window.removeEventListener('scroll', update)
      window.removeEventListener('resize', update)
    }
  }, [sections])
  return <nav className="guide-toc" aria-label="На этой странице">
    <strong><LuList /> На этой странице</strong>
    {sections.map(s => <a key={s.id} href={'#' + s.id} aria-current={active === s.id ? 'location' : undefined}>{s.title}</a>)}
  </nav>
}

export default function GuidePage({topic}: {topic: Topic}) {
  const page = guides[topic]
  const [menu, setMenu] = useState(false)
  const index = topics.indexOf(topic)
  const prev = topics[index-1]
  const next = topics[index+1]
  const navigation = useRef<HTMLElement>(null)
  useEffect(() => {
    setMenu(false)
    const sidebar = navigation.current
    const selected = sidebar?.querySelector<HTMLElement>('[aria-current="page"]')
    if (sidebar && selected) sidebar.scrollTop = selected.offsetTop - sidebar.clientHeight / 3
    const title = document.title
    document.title = page.title + ' · SuperMock'
    return () => { document.title = title }
  }, [page])

  return <div className="guide-shell" lang="ru">
    <div className="guide-bar">
      <button type="button" className="guide-menu" aria-controls="guide-index" aria-expanded={menu} onClick={() => setMenu(!menu)}><LuList /> Темы</button>
      <GuideLink topic="overview" active={topic !== 'api'}><LuBookOpen /> Документация</GuideLink>
      <GuideLink topic="api" active={topic === 'api'}><LuBraces /> API</GuideLink>
      <Search />
    </div>
    <div className="guide-layout">
      <nav className="guide-index" ref={navigation} id="guide-index" aria-label="Разделы документации" data-open={menu}>
        {groups.map(group => <details key={group} open>
          <summary>{group}<LuChevronDown /></summary>
          {topics.filter(key => guides[key].group === group).map(key =>
            <GuideLink key={key} active={topic === key} topic={key} follow={() => setMenu(false)} />)}
        </details>)}
      </nav>
      <article className="guide-body" key={topic}>
        <header><span>{page.group}</span>
          <h1>{page.title}</h1>
          <p>{page.intro}</p>
        </header>
        {topic === 'comparison' && <nav className="comparison-jump" aria-label="Категории сравнения">
          {page.sections.map(s => <a key={s.id} href={'#' + s.id}>{s.title}</a>)}
        </nav>}
        {page.sections.map(section => <section key={section.id} aria-labelledby={section.id}>
          <h2 id={section.id}><a href={'#' + section.id}>{section.title}</a></h2>
          {section.paragraphs.map(text => <p key={text}><RichText text={text} /></p>)}
          {section.example && <Example example={section.example} />}
          {section.comparison && <ComparisonTable data={section.comparison} title={section.title} />}
          {topic === 'api' && section.id === 'catalog' && <ApiDirectory />}
        </section>)}
        {(topic === 'overview' || topic === 'stubs') && <Link to="/projects" className="primary-link">Открыть Projects <LuArrowRight /></Link>}
        <nav className="guide-pager" aria-label="Соседние статьи">
          {prev && <GuideLink topic={prev}><small><LuArrowLeft /> Назад</small>{guides[prev].title}</GuideLink>}
          {next && <GuideLink topic={next}><small>Далее <LuArrowRight /></small>{guides[next].title}</GuideLink>}
        </nav>
      </article>
      <Contents key={topic} sections={page.sections} />
    </div>
  </div>
}
