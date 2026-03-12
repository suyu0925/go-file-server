import { defineConfig } from 'vite';

export default defineConfig({
  build: {
    outDir: 'dist',
    emptyOutDir: true
  },
  server: {
    proxy: {
      '/api': {
        target: 'http://localhost:8207',
        changeOrigin: true
      },
      '/fs': {
        target: 'http://localhost:8207',
        changeOrigin: true
      },
      '/health': {
        target: 'http://localhost:8207',
        changeOrigin: true
      }
    }
  }
});
