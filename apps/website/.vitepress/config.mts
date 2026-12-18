import { defineConfig } from 'vitepress';

export default defineConfig({
  title: 'Melody Manager',
  description: 'A self-hosted music player for your files, YouTube, Spotify, SoundCloud and Bandcamp. Listen in your browser or on Sonos and Chromecast.',

  base: '/melody-manager/',
  head: [['link', { rel: 'icon', href: '/melody-manager/icon.svg' }]],

  // The guide points at the admin UI and the API on the machine the reader is
  // setting up, which the link checker cannot reach and reports as dead.
  ignoreDeadLinks: 'localhostLinks',

  vite: {
    server: { port: 5000 },
  },

  themeConfig: {
    logo: '/icon.svg',
    nav: [
      { text: 'Guide', link: '/guide/getting-started' },
      { text: 'API', link: '/guide/api' },
      { text: 'Downloads', link: 'https://github.com/KevinBonnoron/melody-manager/releases/latest' },
    ],

    sidebar: [
      {
        text: 'Guide',
        items: [
          { text: 'Getting Started', link: '/guide/getting-started' },
          { text: 'Configuration', link: '/guide/configuration' },
          { text: 'Docker', link: '/guide/docker' },
          { text: 'Speakers and Devices', link: '/guide/devices' },
          { text: 'API Reference', link: '/guide/api' },
        ],
      },
    ],

    socialLinks: [
      {
        icon: 'github',
        link: 'https://github.com/KevinBonnoron/melody-manager',
      },
    ],

    footer: {
      message: 'Released under the MIT License.',
    },
  },
});
