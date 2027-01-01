import { defineConfig, loadEnv } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '')

  const backend = env.VITE_API_PROXY || 'http://127.0.0.1:8080'

  return {
    plugins: [vue()],
    base: '/',
    server: {
      host: '0.0.0.0',
      port: 5173,
      strictPort: true,
      proxy: {
        '/api': {
          target: backend,
          changeOrigin: true
        },
        '/ws': {
          target: backend,
          changeOrigin: true,
          ws: true
        }
      }
    },
    build: {
      target: 'es2022',
      outDir: 'dist',
      assetsDir: 'static',
      sourcemap: false,
      emptyOutDir: true
    }
  }
})
