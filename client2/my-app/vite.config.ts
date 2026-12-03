import { defineConfig } from 'vitest/config'
import viteReact from '@vitejs/plugin-react'
import { TanStackRouterVite } from '@tanstack/router-plugin/vite'
import { resolve } from 'node:path'

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [
    TanStackRouterVite({ autoCodeSplitting: true }),
    viteReact(),
  ],
  test: {
    globals: true,
    environment: 'jsdom',
  },
  resolve: {
    alias: {
      '@': resolve(__dirname, './src'),
    },
  },
  build: {
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('/node_modules/')) return undefined
          if (id.includes('/node_modules/@codemirror/') || id.includes('/node_modules/codemirror/') || id.includes('/node_modules/@uiw/')) {
            return 'code-editor'
          }
          if (id.includes('/node_modules/@chakra-ui/') || id.includes('/node_modules/@emotion/') || id.includes('/node_modules/framer-motion/')) {
            return 'ui-framework'
          }
          if (id.includes('/node_modules/@tanstack/')) return 'tanstack'
          if (/\/node_modules\/(react|react-dom|scheduler)\//.test(id)) return 'react'
          if (id.includes('/node_modules/react-icons/')) return 'icons'
          return 'vendor'
        },
      },
    },
  },
})
