import react from '@vitejs/plugin-react';
import { defineConfig, loadEnv } from 'vite';

// compose と同じリポジトリルートの .env を読む
const envDir = '../..';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, envDir, '');
  const epgstation = env.EPGSTATION_URL || 'http://127.0.0.1:8888';

  return {
    envDir,
    plugins: [react()],
    // 本番の proxy（Caddy）と同じパスで EPGStation に転送する
    server: {
      proxy: {
        '/api/epg': {
          target: epgstation,
          changeOrigin: true,
          rewrite: (path) => path.replace(/^\/api\/epg/, '/api'),
        },
        '/socket.io': {
          target: epgstation,
          changeOrigin: true,
          ws: true,
        },
      },
    },
  };
});
