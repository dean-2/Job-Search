import react from '@vitejs/plugin-react'
import { defineConfig, loadEnv } from 'vite'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), 'JOBPILOT_')
  const target = env.JOBPILOT_API_TARGET ?? 'http://127.0.0.1:8080'
  return {
    plugins: [react()],
    server: {
      proxy: Object.fromEntries(['/health', '/ready', '/api'].map((path) => [path, target])),
    },
  }
})
