import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// Relative base so the built site works from any path (e.g. GitHub Pages).
export default defineConfig({
  base: './',
  plugins: [react()],
  worker: { format: 'es' },
  // `go run ./cmd/codeblocks-server` in scanner/ serves the scan API on :8090.
  server: { proxy: { '/api': 'http://127.0.0.1:8090', '/auth': 'http://127.0.0.1:8090' } },
});
