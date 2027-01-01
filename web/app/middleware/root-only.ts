// Sign-in and the cabinets live only on the platform's own host. Opened on
// an organizer's site, they lead back there.
export default defineNuxtRouteMiddleware(async (to) => {
  const site = await useSite()
  if (site.value.kind !== 'root') return navigateTo(rootUrl(to.fullPath), { external: true })
})
