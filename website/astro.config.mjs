import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

const base = process.env.ASTRO_BASE || '/';
const site = process.env.SITE_URL
  || (process.env.VERCEL_PROJECT_PRODUCTION_URL
    ? `https://${process.env.VERCEL_PROJECT_PRODUCTION_URL}`
    : 'https://slime-rpg.vercel.app');

export default defineConfig({
  site,
  base,
  integrations: [
    starlight({
      title: 'SLIME',
      description: 'Traduza RPGs japoneses e indie sem quebrar nenhum script. Binário único em Go puro com GUI, TUI e CLI.',
      favicon: '/slime-logo.svg',
      logo: {
        src: './src/assets/slime-logo.svg',
        alt: 'Slime RPG',
      },
      defaultLocale: 'root',
      locales: {
        root: {
          label: 'Português (BR)',
          lang: 'pt-BR',
        },
        en: {
          label: 'English',
          lang: 'en',
        },
      },
      social: [
        {
          icon: 'github',
          label: 'GitHub',
          href: 'https://github.com/BGLuis/slime-RPG',
        },
      ],
      editLink: {
        baseUrl: 'https://github.com/BGLuis/slime-RPG/edit/main/website/',
      },
      customCss: [
        './src/styles/fonts.css',
        './src/styles/risograph-tokens.css',
        './src/styles/starlight-risograph.css',
      ],
      components: {
        ThemeProvider: './src/components/ThemeProvider.astro',
      },
      sidebar: [
        {
          label: 'Começando',
          translations: { en: 'Getting Started' },
          items: [
            { label: 'O que é o Slime', translations: { en: 'What is Slime?' }, slug: 'guias/introducao' },
            { label: 'Instalação', translations: { en: 'Installation' }, slug: 'guias/instalacao' },
            { label: 'Início rápido', translations: { en: 'Quickstart' }, slug: 'guias/inicio-rapido' },
          ],
        },
        {
          label: 'Como usar',
          translations: { en: 'Interfaces' },
          items: [
            { label: 'App Desktop (GUI)', translations: { en: 'Desktop App (GUI)' }, slug: 'interfaces/gui' },
            { label: 'Terminal interativo (TUI)', translations: { en: 'Interactive Terminal (TUI)' }, slug: 'interfaces/tui' },
            { label: 'Linha de comando (CLI)', translations: { en: 'Command Line (CLI)' }, slug: 'interfaces/cli' },
          ],
        },
        {
          label: 'Engines & Formatos',
          translations: { en: 'Engines & Formats' },
          items: [
            { label: 'Matriz e detecção automática', translations: { en: 'Matrix & Auto-Detection' }, slug: 'engines/visao-geral' },
            { label: 'RPG Maker MV/MZ e VX Ace', translations: { en: 'RPG Maker MV/MZ & VX Ace' }, slug: 'engines/rpg-maker' },
            { label: 'WOLF RPG, Godot 4, Unity & Dados', translations: { en: 'WOLF RPG, Godot 4, Unity & Data' }, slug: 'engines/outras-engines' },
          ],
        },
        {
          label: 'Aprofundamento',
          translations: { en: 'Deep Dive' },
          items: [
            { label: 'Trava de scripts (__XTOK__)', translations: { en: 'Script Token Masking (__XTOK__)' }, slug: 'avancado/mascara-tokens' },
            { label: 'Memória SQLite, TMX e Glossário', translations: { en: 'SQLite Memory, TMX & Glossary' }, slug: 'avancado/memoria-sqlite' },
            { label: 'Provedores e Ollama offline', translations: { en: 'Providers & Offline Ollama' }, slug: 'avancado/provedores-ollama' },
            { label: 'Variáveis de ambiente e Arquitetura', translations: { en: 'Environment & Go Architecture' }, slug: 'avancado/arquitetura-env' },
          ],
        },
      ],
    }),
  ],
});
