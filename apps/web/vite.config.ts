import react from '@vitejs/plugin-react';
import { defineConfig, loadEnv } from 'vite';

// compose と同じリポジトリルートの .env を読む
const envDir = '../..';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, envDir, '');
  const epgstation = env.EPGSTATION_URL || 'http://127.0.0.1:8888';
  // transcoder はサーバーの 127.0.0.1 でしか待ち受けないので、別のマシンで開発するときはデプロイ先の proxy を指す
  const play = env.PLAY_DEV_URL || `http://127.0.0.1:${env.TRANSCODER_PORT || 8082}`;

  return {
    envDir,
    plugins: [react()],
    // 再生時だけ読み込む hls.js が単体で 500 kB を少し超える
    build: { chunkSizeWarningLimit: 700 },
    // 本番の proxy（Caddy）と同じパスで EPGStation に転送する
    server: {
      proxy: {
        '/api/epg': {
          target: epgstation,
          changeOrigin: true,
          rewrite: (path) => path.replace(/^\/api\/epg/, '/api'),
        },
        '/streamfiles': {
          target: epgstation,
          changeOrigin: true,
        },
        '/api/play': {
          target: play,
          changeOrigin: true,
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
