import type { ReactNode } from 'react'
import { LuArrowUpRight, LuCodeXml } from 'react-icons/lu'
import { BASE_URL } from '@/main'
import './productPage.css'

export function SandboxLink() {
  const sandbox = BASE_URL.replace(/\/api\/v1\/?$/, '') + '/sandboxes'
  return <a className="primary-link" href={sandbox}>Открыть песочницу <LuArrowUpRight /></a>
}

type HeroProps = {
  eyebrow: ReactNode
  title: string
  accent: string
  intro: string
  actions: ReactNode
  children: ReactNode
}

export default function ProductHero({ eyebrow, title, accent, intro, actions, children }: HeroProps) {
  return <header className="product-hero">
    <div className="product-width">
      <div className="product-pitch">
        <div className="product-eyebrow">{eyebrow}</div>
        <h1>{title}<br /><span>{accent}</span></h1>
        <p>{intro}</p>
        <div className="product-actions">{actions}</div>
      </div>
      <div className="product-stage">
        <div className="product-demo">
          <div className="product-bar">
            <span><LuCodeXml /> Orders API</span>
            <span>Интерактивный пример</span>
          </div>
          {children}
        </div>
      </div>
    </div>
  </header>
}
