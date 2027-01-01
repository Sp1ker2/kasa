interface Toast {
  id: number
  text: string
  kind: 'ok' | 'bad'
}

// useToast shows a short message in the corner for a few seconds.
export function useToast() {
  const list = useState<Toast[]>('toasts', () => [])
  function show(text: string, kind: Toast['kind'] = 'ok') {
    const id = Date.now() + Math.random()
    list.value = [...list.value, { id, text, kind }]
    setTimeout(() => (list.value = list.value.filter((t) => t.id !== id)), kind === 'bad' ? 6000 : 3500)
  }
  return { list, ok: (text: string) => show(text, 'ok'), bad: (text: string) => show(text, 'bad') }
}
