Nuxt and Vue:
- SSR: no browser-only globals during server render; data via useFetch or useAsyncData.
- User content is never rendered with v-html.
- Components reach HTTP only through composables.
- Check SSR and client differences: auth or private data in the server payload, hydration mismatches.
- Check state left stale after a mutation, a shared or missing useAsyncData key, and unhandled 401, 403, 409, 422.
