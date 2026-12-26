export type Locale = 'pt-BR' | 'en';

export interface InstallMethod {
  id: string;
  label: string;
  cmd: string;
  note: string;
}

export interface TokenDemoCase {
  id: string;
  label: string;
  file: string;
  source: string;
  tokens: { code: string; locks: string }[];
  output: string;
  status: string;
  noteTop: string;
  noteBot: string;
}

export interface CourseBand {
  step: string;
  title: string;
  body: string;
  meta: string;
  highlight?: boolean;
}

export interface ModeEntry {
  id: 'gui' | 'tui' | 'cli';
  title: string;
  cmd: string;
  desc: string;
}

export interface HomeCopy {
  lang: Locale;
  pageTitle: string;
  pageDesc: string;
  nav: {
    guides: string;
    engines: string;
    interfaces: string;
    github: string;
    switchLangLabel: string;
    switchLangHref: string;
    menuLabel: string;
    closeLabel: string;
  };
  hero: {
    h1Line1: string;
    h1Line2: string;
    lead: string;
    primaryCta: string;
    primaryHref: string;
    secondaryCta: string;
    secondaryHref: string;
    copyLabel: string;
    copiedLabel: string;
    installMethods: InstallMethod[];
    demos: TokenDemoCase[];
  };
  engines: { name: string; ext: string; href: string }[];
  courses: {
    heading: string;
    sub: string;
    items: CourseBand[];
  };
  modes: {
    headingLine1: string;
    headingLine2: string;
    sub: string;
    items: ModeEntry[];
    gui: {
      barTitle: string;
      steps: string;
      gameName: string;
      gameMeta: string;
      changeFolder: string;
      headline: string;
      cacheNote: string;
      footerMeta: string;
      action: string;
    };
    tui: {
      barTitle: string;
      steps: string;
      banner: string;
      rows: { file: string; status: string; detail: string; kind: 'ok' | 'work' | 'warn' }[];
      keys: string;
    };
    cli: {
      barTitle: string;
      steps: string;
      lines: { text: string; tone?: 'muted' | 'green' | 'ink' | 'vermilion' }[];
    };
  };
  footer: {
    heading: string;
    sub: string;
    primaryCta: string;
    secondaryCta: string;
    colophon: string;
    links: { label: string; href: string; external?: boolean }[];
  };
}

export function getHomeCopy(locale: Locale, base: string): HomeCopy {
  const b = base.endsWith('/') ? base : `${base}/`;
  const prefix = locale === 'en' ? `${b}en/` : b;

  if (locale === 'en') {
    return {
      lang: 'en',
      pageTitle: 'Slime — Play any RPG in your language',
      pageDesc:
        'Open-source pure-Go localization toolkit for RPG Maker, WOLF RPG, Godot 4, Unity, CSV & JSON. Protects script tokens, translates with local SQLite memory, and backs up safely.',
      nav: {
        guides: 'Guides',
        engines: 'Engines',
        interfaces: 'App & TUI',
        github: 'GitHub',
        switchLangLabel: 'PT-BR',
        switchLangHref: b,
        menuLabel: 'Menu',
        closeLabel: 'Close',
      },
      hero: {
        h1Line1: 'Play any RPG',
        h1Line2: 'in your language.',
        lead: 'Drop your game folder in. Slime locks script variables, translates with local SQLite memory, and hands back a playable RPG — zero broken dialogues or saves.',
        primaryCta: 'Download Slime',
        primaryHref: `${prefix}guias/instalacao/`,
        secondaryCta: 'Read documentation',
        secondaryHref: `${prefix}guias/inicio-rapido/`,
        copyLabel: 'Copy',
        copiedLabel: 'Copied ✓',
        installMethods: [
          { id: 'aur', label: 'Arch (AUR)', cmd: 'yay -S slime-rpg-bin', note: 'Binary + desktop entry + Nemo/Dolphin menu' },
          { id: 'go', label: 'Go / Task', cmd: 'task install-cli', note: 'Pure Go (CGO_ENABLED=0) · Linux & Windows' },
          { id: 'docker', label: 'Docker', cmd: 'docker compose run --rm slime translate -i /games/MyGame -s ja -d en', note: 'Isolated headless container' },
          { id: 'releases', label: 'Releases', cmd: 'slime --gui', note: 'Single standalone binary on GitHub Releases' },
        ],
        demos: [
          {
            id: 'rpgmaker',
            label: 'RPG Maker MZ',
            file: 'www/data/Map014.json · RPG Maker MZ',
            source: '\\N[1]「\\V[12]ゴールドを手に入れた！」',
            tokens: [
              { code: '__XTOK_0__', locks: 'Locks \\N[1]' },
              { code: '__XTOK_1__', locks: 'Locks \\V[12]' },
            ],
            output: '\\N[1] "Received \\V[12] gold!"',
            status: 'READY TO PLAY · BACKUP INTACT',
            noteTop: 'actor name & variable\nkept untouched',
            noteBot: 'validated reinjection\n+ saved to SQLite',
          },
          {
            id: 'wolfrpg',
            label: 'WOLF RPG',
            file: 'Data/CommonEvent.dat · WOLF RPG',
            source: '\\c[2]勇者\\c[0]は\\s[15]聖剣を掲げた！',
            tokens: [
              { code: '__XTOK_0__', locks: 'Locks \\c[2]..\\c[0]' },
              { code: '__XTOK_1__', locks: 'Locks \\s[15]' },
            ],
            output: '\\c[2]Hero\\c[0] raised \\s[15]the Holy Blade!',
            status: 'BINARY .DAT REPACKED · SHA-256 OK',
            noteTop: 'color & text speed\ncodes locked',
            noteBot: 'binary event restored\nwithout corruption',
          },
          {
            id: 'godot',
            label: 'Godot 4',
            file: 'Game.pck · data/quests.json',
            source: '「{player}、残り{turns}ターンで城門が閉じる！」',
            tokens: [
              { code: '__XTOK_0__', locks: 'Locks {player}' },
              { code: '__XTOK_1__', locks: 'Locks {turns}' },
            ],
            output: '"{player}, the castle gate closes in {turns} turns!"',
            status: 'PCK REWRITTEN · HARDLINK BACKUP',
            noteTop: 'format placeholders\nisolated safely',
            noteBot: 'JSON inside .pck\nupdated atomically',
          },
        ],
      },
      engines: [
        { name: 'RPG Maker MV/MZ', ext: '.json · plugins.js', href: `${prefix}engines/rpg-maker/` },
        { name: 'VX Ace / XP', ext: '.rvdata2 · .rxdata', href: `${prefix}engines/rpg-maker/` },
        { name: 'WOLF RPG', ext: '.wolf · .dat · .mps', href: `${prefix}engines/outras-engines/` },
        { name: 'Godot 4', ext: '.pck', href: `${prefix}engines/outras-engines/` },
        { name: 'Unity', ext: '.bundle · .tjson', href: `${prefix}engines/outras-engines/` },
        { name: 'CSV & JSON', ext: '.csv · .json', href: `${prefix}engines/outras-engines/` },
      ],
      courses: {
        heading: 'From unzipped folder to playable localized RPG.',
        sub: 'No terminal required. No gigabytes of duplicated audio or artwork.',
        items: [
          {
            step: 'I',
            title: 'Drop your game folder',
            body: 'Slime auto-detects RPG Maker, WOLF RPG, Godot 4, or Unity, locates text files, and estimates how many lines already sit in your local SQLite memory before spending a cent.',
            meta: 'Auto-detection · --dry-run estimate',
          },
          {
            step: 'II',
            title: 'Script codes stay locked',
            body: 'Actor names (\\N[1]), gold counters (\\V[12]), color switches (\\C[2]), and inline JS expressions become opaque __XTOK_n__ tokens. Neither APIs nor local LLMs can break game logic.',
            meta: 'Deterministic masking · post-translation guard',
            highlight: true,
          },
          {
            step: 'III',
            title: 'Google, DeepL, or 100% offline Ollama',
            body: 'Run free Google Translate with automatic proxy rotation against HTTP 429, DeepL Free/Pro for high fidelity, or local Ollama models fed with your game synopsis and tone.',
            meta: 'Google · DeepL Free/Pro · Local Ollama',
          },
          {
            step: 'IV',
            title: 'Hardlink backups & permanent glossary',
            body: 'Original files stay safe without bloating disk space, every run records SHA-256 hashes in .slime/meta.json, and locked glossary terms are never overwritten on game updates.',
            meta: 'Atomic backup · TMX · slime verify',
          },
        ],
      },
      modes: {
        headingLine1: 'One single binary.',
        headingLine2: 'Desktop, terminal, or script.',
        sub: 'Compiled in pure Go with zero Python and zero Electron. Open the desktop app to play fast, drive the TUI from your keyboard, or script batch runs in the CLI.',
        items: [
          {
            id: 'gui',
            title: 'Desktop App (GUI)',
            cmd: 'slime --gui',
            desc: 'Drag the game folder, inspect cache savings, and translate without memorizing flags.',
          },
          {
            id: 'tui',
            title: 'Interactive Terminal (TUI)',
            cmd: 'slime',
            desc: 'Browse folders, toggle HTTP 429 proxies live, and review tricky lines right in the terminal.',
          },
          {
            id: 'cli',
            title: 'Command Line (CLI)',
            cmd: 'slime translate --dry-run --json',
            desc: 'Built for fan-translation teams, CI pipelines, and offline cache reapplication.',
          },
        ],
        gui: {
          barTitle: 'SLIME · DESKTOP',
          steps: '1. Folder  ›  2. Configure  ›  3. Translate  ›  4. Play',
          gameName: 'Slime Adventure',
          gameMeta: 'RPG Maker MZ · 142 files · Japanese detected (96%)',
          changeFolder: 'Change folder',
          headline: '230 new lines to translate',
          cacheNote: '950 of 1,180 already in memory (80%)',
          footerMeta: 'Google Translate (proxies ON) · ja → en · Automatic backup',
          action: 'Translate & play',
        },
        tui: {
          barTitle: 'SLIME · TUI (100×32)',
          steps: '✓ Game  ›  ✓ Configure  ›  ● Translating  ›  4 Result',
          banner: '▲ Google rate-limited (HTTP 429). Retrying via proxy pool in 12s — press [p] to toggle proxies',
          rows: [
            { file: 'www/data/Map014.json', status: 'translating', detail: '31/48 lines', kind: 'work' },
            { file: 'www/data/Items.json', status: 'cache', detail: '410/410 from SQLite', kind: 'ok' },
            { file: 'www/data/Map003.json', status: 'partial', detail: '2 lines flagged for review', kind: 'warn' },
          ],
          keys: '[p] pause   [x] proxies   [r] review   [q] quit',
        },
        cli: {
          barTitle: 'SLIME · HEADLESS CLI',
          steps: '--dry-run · --json · --memory-only',
          lines: [
            { text: '$ slime translate -i ./SlimeAdventure --dry-run -s ja -d en', tone: 'ink' },
            { text: 'engine=rpgmaker-mz files=142 detected_lang=ja confidence=96%', tone: 'muted' },
            { text: 'segments_total=1180 cache_hits=950 (80.5%) to_translate=230', tone: 'green' },
            { text: 'backup_mode=hardlink target=./SlimeAdventure-ja (0 MB extra media)', tone: 'muted' },
            { text: '$ slime verify ./SlimeAdventure --original ./SlimeAdventure-ja', tone: 'ink' },
            { text: '✓ 142/142 files valid · 0 corrupted script tokens · SHA-256 matched', tone: 'green' },
          ],
        },
      },
      footer: {
        heading: 'Download Slime and get back to your game.',
        sub: 'Open-source under MIT license · Linux, Windows & Docker · Built in pure Go.',
        primaryCta: 'Download latest release',
        secondaryCta: 'View on GitHub',
        colophon: 'SLIME · Risograph Edition · MIT License',
        links: [
          { label: 'Guides', href: `${prefix}guias/inicio-rapido/` },
          { label: 'Engines', href: `${prefix}engines/visao-geral/` },
          { label: 'CLI Reference', href: `${prefix}interfaces/cli/` },
          { label: 'Go Architecture', href: `${prefix}avancado/arquitetura-env/` },
          { label: 'GitHub', href: 'https://github.com/BGLuis/slime-RPG', external: true },
        ],
      },
    };
  }

  return {
    lang: 'pt-BR',
    pageTitle: 'Slime — Jogue qualquer RPG no seu idioma',
    pageDesc:
      'Toolkit open-source em Go puro para traduzir RPG Maker, WOLF RPG, Godot 4, Unity, CSV e JSON. Protege códigos de script, usa memória SQLite local e faz backup automático.',
    nav: {
      guides: 'Guias',
      engines: 'Engines',
      interfaces: 'App & TUI',
      github: 'GitHub',
      switchLangLabel: 'EN',
      switchLangHref: `${b}en/`,
      menuLabel: 'Menu',
      closeLabel: 'Fechar',
    },
    hero: {
      h1Line1: 'Jogue qualquer RPG',
      h1Line2: 'no seu idioma.',
      lead: 'Arraste a pasta do jogo. O Slime protege variáveis de script, traduz com memória SQLite local e devolve o RPG pronto para jogar — sem quebrar diálogos nem saves.',
      primaryCta: 'Baixar Slime',
      primaryHref: `${prefix}guias/instalacao/`,
      secondaryCta: 'Ler documentação',
      secondaryHref: `${prefix}guias/inicio-rapido/`,
      copyLabel: 'Copiar',
      copiedLabel: 'Copiado ✓',
      installMethods: [
        { id: 'aur', label: 'Arch (AUR)', cmd: 'yay -S slime-rpg-bin', note: 'Binário + atalho desktop + menu Nemo/Dolphin' },
        { id: 'go', label: 'Go / Task', cmd: 'task install-cli', note: 'Go puro (CGO_ENABLED=0) · Linux e Windows' },
        { id: 'docker', label: 'Docker', cmd: 'docker compose run --rm slime translate -i /games/MeuJogo -s ja -d pt', note: 'Container isolado sem instalar Go' },
        { id: 'releases', label: 'Releases', cmd: 'slime --gui', note: 'Binário único pronto no GitHub Releases' },
      ],
      demos: [
        {
          id: 'rpgmaker',
          label: 'RPG Maker MZ',
          file: 'www/data/Map014.json · RPG Maker MZ',
          source: '\\N[1]「\\V[12]ゴールドを手に入れた！」',
          tokens: [
            { code: '__XTOK_0__', locks: 'Trava \\N[1]' },
            { code: '__XTOK_1__', locks: 'Trava \\V[12]' },
          ],
          output: '\\N[1] "Você recebeu \\V[12] de ouro!"',
          status: 'PRONTO PARA JOGAR · BACKUP INTACTO',
          noteTop: 'código de personagem\ne variável intactos',
          noteBot: 'reinjeção validada\n+ salvo no SQLite',
        },
        {
          id: 'wolfrpg',
          label: 'WOLF RPG',
          file: 'Data/CommonEvent.dat · WOLF RPG',
          source: '\\c[2]勇者\\c[0]は\\s[15]聖剣を掲げた！',
          tokens: [
            { code: '__XTOK_0__', locks: 'Trava \\c[2]..\\c[0]' },
            { code: '__XTOK_1__', locks: 'Trava \\s[15]' },
          ],
          output: '\\c[2]Herói\\c[0] ergueu \\s[15]a Espada Sagrada!',
          status: 'BINÁRIO .DAT REESCRITO · SHA-256 OK',
          noteTop: 'cores e velocidade\nde texto travadas',
          noteBot: 'evento binário restaurado\nsem corromper mapa',
        },
        {
          id: 'godot',
          label: 'Godot 4',
          file: 'Jogo.pck · data/missoes.json',
          source: '「{player}、残り{turns}ターンで城門が閉じる！」',
          tokens: [
            { code: '__XTOK_0__', locks: 'Trava {player}' },
            { code: '__XTOK_1__', locks: 'Trava {turns}' },
          ],
          output: '"{player}, o portão fecha em {turns} turnos!"',
          status: 'PCK ATUALIZADO · BACKUP COM HARDLINK',
          noteTop: 'placeholders de texto\nisolados na máscara',
          noteBot: 'JSON dentro do .pck\nregravado atomicamente',
        },
      ],
    },
    engines: [
      { name: 'RPG Maker MV/MZ', ext: '.json · plugins.js', href: `${prefix}engines/rpg-maker/` },
      { name: 'VX Ace / XP', ext: '.rvdata2 · .rxdata', href: `${prefix}engines/rpg-maker/` },
      { name: 'WOLF RPG', ext: '.wolf · .dat · .mps', href: `${prefix}engines/outras-engines/` },
      { name: 'Godot 4', ext: '.pck', href: `${prefix}engines/outras-engines/` },
      { name: 'Unity', ext: '.bundle · .tjson', href: `${prefix}engines/outras-engines/` },
      { name: 'CSV & JSON', ext: '.csv · .json', href: `${prefix}engines/outras-engines/` },
    ],
    courses: {
      heading: 'Da pasta zipada ao jogo rodando em português.',
      sub: 'Sem linha de comando obrigatória. Sem duplicar gigas de áudio e arte.',
      items: [
        {
          step: 'I',
          title: 'Arraste a pasta do jogo',
          body: 'O Slime identifica sozinho se é RPG Maker, WOLF RPG, Godot 4 ou Unity, localiza os arquivos de texto e estima quantas falas já estão na sua memória SQLite antes de gastar um centavo.',
          meta: 'Detecção automática · estimativa --dry-run',
        },
        {
          step: 'II',
          title: 'Códigos e variáveis ficam trancados',
          body: 'Nomes de personagens (\\N[1]), variáveis de ouro (\\V[12]), cores (\\C[2]) e tags de pausa viram tokens opacos __XTOK_n__. Nenhum tradutor ou LLM consegue corromper a lógica do jogo.',
          meta: 'Máscara determinística · validação pós-tradução',
          highlight: true,
        },
        {
          step: 'III',
          title: 'Escolha Google, DeepL ou Ollama 100% offline',
          body: 'Use Google Translate gratuito com rotação automática de proxies (contra HTTP 429), DeepL para fidelidade máxima ou modelos locais via Ollama injetando a sinopse e o tom da história.',
          meta: 'Google · DeepL Free/Pro · Ollama local',
        },
        {
          step: 'IV',
          title: 'Backup com hardlinks e revisão permanente',
          body: 'Os originais são preservados sem inflar o disco, cada execução grava hashes SHA-256 em .slime/meta.json e termos travados no glossário nunca são sobrescritos ao atualizar o jogo.',
          meta: 'Backup atômico · TMX · slime verify',
        },
      ],
    },
    modes: {
      headingLine1: 'Um binário único.',
      headingLine2: 'Desktop, terminal ou script.',
      sub: 'Compilado em Go puro sem Python nem Electron. Abra a janela gráfica para jogar rápido, use a TUI no terminal ou automatize lotes na CLI.',
      items: [
        {
          id: 'gui',
          title: 'App Desktop (GUI)',
          cmd: 'slime --gui',
          desc: 'Arraste a pasta, confira o cache e traduza sem decorar comandos.',
        },
        {
          id: 'tui',
          title: 'Terminal Interativo (TUI)',
          cmd: 'slime',
          desc: 'Navegue arquivos, pause proxies HTTP 429 e revise falas pelo teclado.',
        },
        {
          id: 'cli',
          title: 'Linha de Comando (CLI)',
          cmd: 'slime translate --dry-run --json',
          desc: 'Ideal para equipes de fan-translation, CI e reaplicação offline.',
        },
      ],
      gui: {
        barTitle: 'SLIME · DESKTOP',
        steps: '1. Pasta  ›  2. Configurar  ›  3. Traduzir  ›  4. Jogar',
        gameName: 'Aventura do Slime',
        gameMeta: 'RPG Maker MZ · 142 arquivos · japonês detectado (96%)',
        changeFolder: 'Trocar pasta',
        headline: '230 falas novas para traduzir',
        cacheNote: '950 de 1.180 já na memória (80%)',
        footerMeta: 'Google Translate (proxies ON) · ja → pt-BR · Backup automático',
        action: 'Traduzir e jogar',
      },
      tui: {
        barTitle: 'SLIME · TUI (100×32)',
        steps: '✓ Jogo  ›  ✓ Configurar  ›  ● Tradução  ›  4 Resultado',
        banner: '▲ Google limitou requisições (HTTP 429). Trocando de proxy em 12s — aperte [p] para alternar',
        rows: [
          { file: 'www/data/Map014.json', status: 'traduzindo', detail: '31/48 segmentos', kind: 'work' },
          { file: 'www/data/Items.json', status: 'memória', detail: '410/410 vieram do SQLite', kind: 'ok' },
          { file: 'www/data/Map003.json', status: 'parcial', detail: '2 falas marcadas para revisão', kind: 'warn' },
        ],
        keys: '[p] pausar   [x] proxies   [r] revisar   [q] sair',
      },
      cli: {
        barTitle: 'SLIME · CLI HEADLESS',
        steps: '--dry-run · --json · --memory-only',
        lines: [
          { text: '$ slime translate -i ./AventuraDoSlime --dry-run -s ja -d pt', tone: 'ink' },
          { text: 'engine=rpgmaker-mz arquivos=142 idioma=ja confianca=96%', tone: 'muted' },
          { text: 'segmentos=1180 cache=950 (80.5%) para_traduzir=230', tone: 'green' },
          { text: 'backup=hardlink destino=./AventuraDoSlime-ja (0 MB extra em mídia)', tone: 'muted' },
          { text: '$ slime verify ./AventuraDoSlime --original ./AventuraDoSlime-ja', tone: 'ink' },
          { text: '✓ 142/142 arquivos válidos · 0 códigos corrompidos · SHA-256 ok', tone: 'green' },
        ],
      },
    },
    footer: {
      heading: 'Baixe o Slime e volte para o seu jogo.',
      sub: 'Código aberto sob licença MIT · Linux, Windows e Docker · Feito em Go puro.',
      primaryCta: 'Baixar última versão',
      secondaryCta: 'Ver no GitHub',
      colophon: 'SLIME · Edição Risograph · MIT License',
      links: [
        { label: 'Guias', href: `${prefix}guias/inicio-rapido/` },
        { label: 'Engines', href: `${prefix}engines/visao-geral/` },
        { label: 'Referência CLI', href: `${prefix}interfaces/cli/` },
        { label: 'Arquitetura Go', href: `${prefix}avancado/arquitetura-env/` },
        { label: 'GitHub', href: 'https://github.com/BGLuis/slime-RPG', external: true },
      ],
    },
  };
}
