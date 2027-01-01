import type { Problem } from '~/utils/types'

type Options = Omit<NonNullable<Parameters<typeof $fetch>[1]>, 'body'> & { body?: unknown }

// useApi returns a fetch for our API that works on both sides. In the
// browser it calls /api on the same origin. On the Nuxt server it calls the
// Go server directly and passes the visitor's cookie on, so a page rendered
// on the server knows who is asking.
export function useApi() {
  const base = import.meta.server ? useRuntimeConfig().apiBase : ''
  const cookie = import.meta.server ? useRequestHeaders(['cookie']) : {}
  return <T>(path: string, options: Options = {}) =>
    $fetch<T>(base + path, { ...options, headers: { ...cookie, ...(options.headers as object) } } as never)
}

// problemOf turns whatever a failed request threw into our error shape.
export function problemOf(error: unknown): Problem {
  const data = (error as { data?: Problem })?.data
  if (data && typeof data === 'object' && 'message' in data) return data
  return { code: 'network', message: 'Немає зв’язку із сервером. Перевірте інтернет і спробуйте ще раз' }
}

// useForm keeps what every form needs: is it being sent, what is wrong
// with each field, and what to say above the button.
export function useForm() {
  const busy = ref(false)
  const errors = ref<Record<string, string>>({})
  const message = ref('')

  async function submit<T>(action: () => Promise<T>): Promise<T | undefined> {
    if (busy.value) return
    busy.value = true
    errors.value = {}
    message.value = ''
    try {
      return await action()
    } catch (error) {
      const problem = problemOf(error)
      errors.value = problem.fields ?? {}
      // A message about fields is shown next to them; the rest goes above the button.
      message.value = problem.fields ? '' : problem.message
      await nextTick()
      document.querySelector<HTMLElement>('[data-invalid] input, [data-invalid] select, [data-invalid] textarea')?.focus()
    } finally {
      busy.value = false
    }
  }
  return { busy, errors, message, submit }
}
