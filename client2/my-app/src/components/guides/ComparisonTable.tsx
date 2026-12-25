import { Link } from '@tanstack/react-router'
import { LuArrowRight, LuArrowUpRight } from 'react-icons/lu'
import type { Comparison } from './comparison'
import './comparison.css'

const products = { oss: 'WireMock OSS', cloud: 'WireMock Cloud', supermock: 'SuperMock' }
const columns = Object.keys(products) as (keyof typeof products)[]

export default function ComparisonTable({data, title}: {data: Comparison, title: string}) {
  return <div className="guide-comparison">
    <table aria-label={title}>
      <thead>
        <tr>
          <th scope="col">Возможность</th>
          {columns.map(key => <th key={key} scope="col">{products[key]}</th>)}
        </tr>
      </thead>
      <tbody>
        {data.rows.map(row => <tr key={row.label}>
          <th scope="row">
            <Link to="/about/$topic" params={{topic: row.topic}} hash={row.anchor}>
              <span>{row.label}</span><LuArrowRight aria-hidden />
            </Link>
          </th>
          {columns.map(key => <td key={key}>
            <span aria-hidden="true">{products[key]}</span>
            <div>{row[key]}</div>
          </td>)}
        </tr>)}
      </tbody>
    </table>
    <div className="comparison-sources">
      <span>Справка WireMock</span>
      {Object.entries(data.sources).map(([name, url]) =>
        <a key={url} href={url} target="_blank" rel="noopener noreferrer">{name} <LuArrowUpRight aria-hidden /></a>)}
    </div>
  </div>
}
