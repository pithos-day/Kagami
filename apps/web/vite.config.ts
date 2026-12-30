import { fileURLToPath } from 'node:url';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { defineConfig, loadEnv } from 'vite';
import pkg from './package.json' with { type: 'json' };

// compose と同じリポジトリルートの .env を読む
const envDir = '../..';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, envDir, '');
  // API はログインを確かめる server を通すので、開発中もデプロイ済みの Kagami（proxy）に転送する
  const kagami = env.KAGAMI_DEV_URL || `http://127.0.0.1:${env.KAGAMI_PORT || 20003}`;

  // changeOrigin で Host が転送先に変わるので、server の同一オリジン確認に合わせて Origin も外す
  const api = {
    target: kagami,
    changeOrigin: true,
    configure: (proxy: {
      on: (event: 'proxyReq', cb: (req: { removeHeader: (name: string) => void }) => void) => void;
    }) => {
      proxy.on('proxyReq', (req) => req.removeHeader('origin'));
    },
  };

  return {
    envDir,
    plugins: [react(), tailwindcss()],
    // フッターと「このアプリについて」に出すバージョン。上げるときは apps/web/package.json の version を変える
    define: { 'import.meta.env.VITE_APP_VERSION': JSON.stringify(pkg.version) },
    resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
    // 再生時だけ読み込む hls.js が単体で 500 kB を少し超える
    build: { chunkSizeWarningLimit: 700 },
    server: {
      proxy: {
        '/api': api,
        '/socket.io': { ...api, ws: true },
        '/manifest.webmanifest': api,
        // 差し替えたアイコン（APP_ICON）は proxy が返す
        '/favicon.svg': api,
        '/apple-touch-icon.png': api,
      },
    },
  };
});
