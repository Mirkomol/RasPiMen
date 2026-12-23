import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// During development the API comes from a running panel, for example through
// an SSH tunnel: ssh -L 8088:127.0.0.1:8088 pi
const target = process.env.RASPIMEN_API ?? 'http://127.0.0.1:8088'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: { proxy: { '/api': { target, ws: true } } },
})
