import react from '@vitejs/plugin-react'
import { loadEnv } from 'vite'
import { defineConfig } from 'vitest/config'

// 開發時網頁由 Vite 提供，API 轉給已經在跑的 DevDomain。要接別的，用環境變數 DEVDOMAIN_BACKEND 指定。
const backend = loadEnv('', '.', 'DEVDOMAIN_').DEVDOMAIN_BACKEND ?? 'http://localhost:8900'

export default defineConfig({
  test: { css: true }, // 不開的話，測試讀到的 CSS 會是空的
  plugins: [react()],
  server: {
    host: '127.0.0.1',
    port: 5180,
    strictPort: true,
    proxy: { '/api': backend, '/.devdomain': backend },
  },
  build: { assetsInlineLimit: 0, chunkSizeWarningLimit: 800 },
})
