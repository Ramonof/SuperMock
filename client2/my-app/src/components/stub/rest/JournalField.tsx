import { cloneElement, useId, type ReactElement } from 'react'
import './journalFields.css'

type Props = {
  label: string
  hint: string
  toggle?: boolean
  children: ReactElement<{ id?: string, 'aria-describedby'?: string }>
}

export default function JournalField({ label, hint, children, toggle }: Props) {
  const id = useId()
  const control = cloneElement(children, { id, 'aria-describedby': id + '-hint' })
  return <div className={toggle ? 'journal-field journal-toggle' : 'journal-field'}>
    <label htmlFor={id}>{toggle && control}{label}</label>
    <small id={id + '-hint'}>{hint}</small>
    {!toggle && control}
  </div>
}
