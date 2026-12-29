import { defineConfig, loadEnv } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '')

  const backendTarget =
    env.VITE_API_TARGET || 'http://127.0.0.1:8080'

  return {
    plugins: [
      vue()
    ],

    resolve: {
      alias: {
        '@': new URL('./src', import.meta.url).pathname
      }
    },

    server: {
      host: '0.0.0.0',
      port: 5173,
      strictPort: true,

      proxy: {
        '/api': {
          target: backendTarget,
          changeOrigin: true
        },

        '/ws': {
          target: backendTarget,
          changeOrigin: true,
          ws: true
        }
      }
    },

    build: {
      outDir: 'dist',
      emptyOutDir: true,
      sourcemap: false,
      target: 'es2022'
    }
  }
})
