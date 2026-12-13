export default defineNuxtConfig({
  devtools: { enabled: false },
  srcDir: 'app/',
  ssr: false,
  css: ['@xterm/xterm/css/xterm.css', '~/assets/css/main.css', '~/assets/css/trail.css'], 
  app: {
    head: {
      title: 'ServLab Containered',
      meta: [
        { name: 'viewport', content: 'width=device-width, initial-scale=1' },
        { name: 'theme-color', content: '#0a0a0a' },
        { name: 'description', content: 'ServLab container management dashboard' },
      ],
    },
  },
  devServer: {
    allowedHosts: true,
  },
  vite: {
    server: {
      allowedHosts: true,
      proxy: {
        '/api': {
          target: process.env.SERVLAB_API_TARGET || 'http://127.0.0.1:8080',
          changeOrigin: true,
        },
      },
    },
  },
  runtimeConfig: {
    public: {
      apiBase: '',
      appVersion: process.env.NUXT_PUBLIC_SERVLAB_VERSION || 'dev',
    },
  },
})
