export default defineNuxtConfig({
  devtools: { enabled: false },
  srcDir: 'app/',
  ssr: false,
  css: ['~/assets/css/main.css', '~/assets/css/brand.css', '~/assets/css/minimal.css'],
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
    dev: {
      sourcemap: { css: false },
    },
    server: {
      allowedHosts: true,
    },
  },
  nitro: {
    devProxy: {
      '/api': {
        target: process.env.SERVLAB_API_TARGET || 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
    },
  },
  runtimeConfig: {
    public: {
      apiBase: '',
    },
  },
})
