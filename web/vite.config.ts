import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8080',
        changeOrigin: true,
        ws: true,
      },
      '/mcp': {
        target: 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    sourcemap: false,
    chunkSizeWarningLimit: 700,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('node_modules')) return;
          if (id.includes('@xterm') || id.includes('xterm')) return 'vendor-xterm';
          if (id.includes('react-markdown') || id.includes('remark-') || id.includes('rehype-') || id.includes('micromark') || id.includes('mdast') || id.includes('unist')) {
            return 'vendor-markdown';
          }
          if (id.includes('@douyinfe/semi')) return 'vendor-semi';
          if (id.includes('react-router') || id.includes('react-dom') || id.includes('node_modules/react/') || id.includes('zustand') || id.includes('axios')) {
            return 'vendor-react';
          }
        },
      },
    },
  },
});
