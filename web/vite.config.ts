import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react(), tailwindcss()],
  // The Go binary embeds the built app from internal/web/dist, which is
  // committed so `go install` carries it; build straight into it rather than
  // web/dist. emptyOutDir is explicit because the directory sits outside this
  // project root.
  //
  // The page is one chunk on purpose: workflow serves it from memory over
  // 127.0.0.1, where its size costs no download worth splitting for, and
  // loading each section apart would only add a wait to its first visit. Its
  // limit is set a little above the chunk's size, and the build fails past
  // it: once Vite has written the app, `yarn build` runs
  // scripts/check-bundle-size.sh, which reads the limit from here, the one
  // place it is set. So a jump in what the page carries stops the build to be
  // looked into; trim the page before raising it. It rose for Base UI's
  // Dialog and Autocomplete in place of hand-rolled ARIA, for Settings'
  // Approvals, the writes an agent parked for its owner, which took the
  // chunk from 898 kB to about 903, and last for an agent session's
  // projects beside Settings' section per repository, which together took
  // it to about 910: each a part of a section with its operations' schemas,
  // and nothing already carried to trim in its place.
  build: {
    outDir: '../internal/web/dist',
    emptyOutDir: true,
    chunkSizeWarningLimit: 912,
  },
  // `@/` is the src root. Cross-directory imports use it so a file that moves
  // between directories keeps its own imports intact; same-directory siblings
  // stay relative. It is declared once, in tsconfig.app.json, and read from
  // there — here and, through this config, by Vitest.
  resolve: { tsconfigPaths: true },
  // In dev the API and its event stream are served by `workflow --web` on the
  // loopback interface; proxy to it so the SPA's same-origin /api fetches (and
  // the /api/events stream) resolve without CORS.
  server: {
    proxy: {
      '/api': { target: 'http://127.0.0.1:13579', changeOrigin: true },
    },
  },
  // Vite preview serves the built page to the e2e run alone, which answers its
  // own API: an empty proxy, so preview never inherits the one above and sends
  // a spec's request on to a developer's own `workflow --web`.
  preview: { proxy: {} },
})
