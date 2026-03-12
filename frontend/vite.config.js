import { defineConfig } from 'vite'

export default defineConfig({
  root: '.',
  base: '/',
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
  server: {
    port: 3000,
    proxy: {
      '/api': {
        target: 'http://localhost:8207',
        changeOrigin: true,
      },
      '/fs': {
        target: 'http://localhost:8207',
        changeOrigin: true,
      },
      '/health': {
        target: 'http://localhost:8207',
        changeOrigin: true,
      },
    },
  },
})
