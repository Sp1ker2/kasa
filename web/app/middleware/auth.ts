// Cabinets need a signed-in user. The server checks it again on every
// request; this only saves a guest from looking at an empty page.
export default defineNuxtRouteMiddleware(async (to) => {
  const me = await useAuth().load()
  if (!me) return navigateTo({ path: '/login', query: { next: to.fullPath } })
})
