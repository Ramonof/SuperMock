import { useState } from 'react'
import { LuCheck, LuCodeXml, LuRotateCcw, LuTerminal, LuUserRound } from 'react-icons/lu'

function Session({ id, initial }: { id: 'qa' | 'ci', initial: boolean }) {
  const [confirmed, setConfirmed] = useState(initial)
  const Icon = id === 'qa' ? LuUserRound : LuTerminal
  return <section className="order-session" aria-label={id.toUpperCase()} data-confirmed={confirmed}>
    <div><Icon aria-hidden /> <code>X-Session: {id}</code></div>
    <output aria-live="polite"><i />{confirmed ? 'confirmed' : 'pending'}</output>
    <button type="button" onClick={() => setConfirmed(!confirmed)}>
      {confirmed ? <><LuRotateCcw /> Сбросить</> : <><LuCheck /> Подтвердить</>}
    </button>
  </section>
}

export default function OrderPreview() {
  return <div className="order-stage">
    <div className="order-preview" role="group" aria-label="Интерактивный пример двух сессий">
      <div className="order-bar">
        <span><LuCodeXml /> Orders API</span>
        <span>Интерактивный пример</span>
      </div>
      <div className="order-path"><b>GET</b><code>/orders/<em>42</em></code></div>
      <svg className="order-fork" viewBox="0 0 200 34" preserveAspectRatio="none" aria-hidden="true">
        <path d="M100 0v8q0 7-7 7H8q-7 0-7 7v12M100 0v8q0 7 7 7h85q7 0 7 7v12" />
      </svg>
      <div className="order-sessions">
        <Session id="qa" initial={false} />
        <Session id="ci" initial />
      </div>
      <p>Измените статус в одной сессии. Вторая сохранит свой.</p>
    </div>
  </div>
}
