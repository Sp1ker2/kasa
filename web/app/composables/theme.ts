// The theme is kept in a cookie, not in localStorage, so that the server
// already renders the page in the right colours: no white flash in the dark.
export function useTheme() {
  const saved = useCookie<'light' | 'dark' | null>('theme', { maxAge: 60 * 60 * 24 * 365, sameSite: 'lax', path: '/' })
  const theme = useState<'light' | 'dark'>('theme', () => saved.value ?? 'light')

  function toggle() {
    theme.value = theme.value === 'dark' ? 'light' : 'dark'
    saved.value = theme.value
  }
  return { theme, saved, toggle }
}
