import type { Site } from '~/utils/types'

// useSite tells what lives at the host name in the address bar: the
// platform itself, or one organizer's shop window (on our subdomain or on
// the organizer's own domain). It is asked once per visit.
export async function useSite() {
  const host = useRequestURL().host
  const api = useApi()
  const { data, error } = await useAsyncData('site:' + host, () => api<Site>('/api/site', { query: { host } }))
  if (error.value || !data.value) {
    throw createError({ statusCode: 404, message: 'Такого сайту немає', fatal: true })
  }
  return data as Ref<Site>
}

// rootUrl builds an address on the platform's own host.
export function rootUrl(path = '/') {
  const url = useRequestURL()
  return `${url.protocol}//${useRuntimeConfig().public.rootDomain}${path}`
}

// onAccent picks black or white text for a background colour, whichever
// is easier to read (WCAG relative luminance).
export function onAccent(hex: string) {
  const channel = (i: number) => {
    const v = parseInt(hex.slice(i, i + 2), 16) / 255
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4
  }
  const luminance = 0.2126 * channel(1) + 0.7152 * channel(3) + 0.0722 * channel(5)
  return luminance > 0.36 ? '#1c1a17' : '#ffffff'
}
