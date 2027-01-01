// Opens an organizer's cabinet: asks the server who the visitor is there.
// The server answers 404 both for a cabinet that does not exist and for
// one the visitor has no place in.
export default defineNuxtRouteMiddleware(async (to) => {
  try {
    await loadCabinet(String(to.params.org))
  } catch {
    return abortNavigation(createError({ statusCode: 404, message: 'Кабінет не знайдено' }))
  }
})
