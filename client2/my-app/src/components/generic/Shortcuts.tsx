import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { LuKeyboard } from 'react-icons/lu'
import './shortcuts.css'

type Command = { label: string; run: () => void }
type Key = 'M' | 'D' | '?' | 'O' | 'P' | 'R' | 'S' | 'T'
type Register = (key: Key, command: Command) => () => void
const Registry = createContext<Register | null>(null)
const CurrentCommands = createContext<readonly [Key, Command][]>([])

export function ShortcutProvider({ children }: { children: ReactNode }) {
  // The most recently opened panel wins. Closing it exposes the previous
  // command again, e.g. HTTP after leaving the gRPC editor.
  const [commands, setCommands] = useState<[Key, Command][]>([])
  const register = useCallback<Register>((key, command) => {
    setCommands(old => [...old, [key, command]])
    return () => setCommands(old => old.filter(([, item]) => item !== command))
  }, [])
  return <Registry.Provider value={register}>
    <CurrentCommands.Provider value={commands}>{children}</CurrentCommands.Provider>
  </Registry.Provider>
}

// A screen owns its commands only while mounted. Keep the latest callback
// without re-registering when the user edits a form.
export function useShortcut(key: Key, label: string, run: () => void, enabled = true) {
  const register = useContext(Registry)
  const action = useRef(run)
  useEffect(() => { action.current = run }, [run])
  useEffect(() => {
    if (enabled) return register?.(key, { label, run: () => action.current() })
  }, [register, key, label, enabled])
}

export function focusSection(element: HTMLElement | null) {
  element?.focus({ preventScroll: true })
  element?.scrollIntoView({ block: 'center' })
}

function shortcutKey(event: KeyboardEvent) {
  if (!event.shiftKey || event.ctrlKey || event.altKey || event.metaKey ||
      event.defaultPrevented || event.repeat || event.isComposing) return
  if (event.composedPath().some(node => node instanceof Element && node.matches(
    'input, textarea, select, [contenteditable]:not([contenteditable="false"]), [role="textbox"], [role="combobox"], [role="searchbox"]'
  ))) return
  if (event.key === '?' || event.code === 'Slash') return '?'
  // Support the same physical keys when typing on a non-Latin layout.
  return /^[a-z]$/i.test(event.key) ? event.key.toUpperCase() : event.code.replace(/^Key/, '')
}

export function ShortcutButton({ projects, sources }: { projects: () => void; sources: () => void }) {
  const local = useContext(CurrentCommands)
  const dialog = useRef<HTMLDialogElement>(null)
  const commands = new Map<Key, Command>([
    ['M', { label: 'Go to projects', run: projects }],
    ['D', { label: 'Go to data sources', run: sources }],
    ['?', { label: 'Toggle keyboard shortcuts', run: toggle }],
    ...local,
  ])

  function toggle() {
    if (dialog.current?.open) dialog.current.close()
    else dialog.current?.showModal()
  }

  useEffect(() => {
    function handle(event: KeyboardEvent) {
      const key = shortcutKey(event)
      if (!key || (dialog.current?.open && key !== '?')) return
      if (!dialog.current?.open && document.querySelector('dialog[open], [aria-modal="true"]')) return
      const command = commands.get(key as Key)
      if (command) {
        event.preventDefault()
        command.run()
      }
    }
    window.addEventListener('keydown', handle)
    return () => window.removeEventListener('keydown', handle)
  }, [commands])

  return <>
    <button type="button" className="theme-toggle" aria-label="Keyboard shortcuts"
      aria-keyshortcuts="Shift+?" title="Keyboard shortcuts (Shift + ?)" onClick={toggle}><LuKeyboard /></button>
    <dialog className="shortcut-guide" aria-labelledby="shortcut-title" ref={dialog}>
      <div><h2 id="shortcut-title">Keyboard shortcuts</h2>
        <button type="button" onClick={toggle} aria-label="Close shortcuts">×</button>
      </div>
      <dl>{Array.from(commands, ([key, command]) =>
        <div key={key}><dt>{command.label}</dt><dd><kbd>Shift</kbd> + <kbd>{key}</kbd></dd></div>
      )}</dl>
      <p>Shortcuts are paused while you type in a field or editor.</p>
    </dialog>
  </>
}
