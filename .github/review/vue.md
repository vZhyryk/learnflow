Nuxt and Vue:
- SSR: no browser-only globals during server render; data via useFetch or useAsyncData.
- User content is never rendered with v-html.
- Components reach HTTP only through composables.
