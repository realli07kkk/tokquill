import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
export default defineConfig({
  plugins: [vue()],
  build: { target: ['safari16', 'chrome110'], sourcemap: false, modulePreload: false },
})
