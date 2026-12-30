package i18n

var pt = map[string]string{
	"usage": `Slime RPG (Go Edition) v%s

USO:
  slime [comando] [opções]

COMANDOS:
  translate       Extrai, traduz e reinjeta textos no jogo (padrão)
  check           Valida JSON/JS/assets e simula o boot do jogo (MV/MZ) antes de jogar
  verify          Confere a pasta traduzida contra o .slime/meta.json
  adopt           Registra o metadado de um jogo já traduzido
  filenames       Traduz os nomes dos arquivos de uma pasta
  tm              Memória de Tradução: contagem, export/import TMX e glossário
  list            Lista extratores, tradutores e idiomas suportados
  lang            Mostra ou grava o idioma da interface (pt, en)
  version         Exibe informações detalhadas de versão e build

OPÇÕES DE TRADUÇÃO:
  -i, --input        Pasta raiz do jogo ou arquivo (padrão: pasta atual)
  -o, --output       Pasta de destino (padrão: a própria entrada)
  -e, --extractor    Força o extrator: rpgmaker, wolfrpg, antoolkit, unityloc, playmaker, unityassets, godot, csv, json (padrão: detecção automática)
  --opt chave=valor  Opção do extrator; repita para várias (ver OPÇÕES DOS EXTRATORES)
  -t, --translator   Provedor: google, deepl, ollama (padrão: google)
  -s, --source       Idioma de origem (padrão: o detectado no jogo; em filenames, ja)
  -d, --target       Idioma de destino (padrão: pt)
  --synopsis         Sinopse do jogo para dar contexto ao Ollama
  --model            Modelo do Ollama (padrão: $OLLAMA_MODEL ou qwen2.5)
  --no-backup        Não criar o backup <pasta>-<origem>
  --memory-only      Aplica só a Memória de Tradução, sem rede (alias: --offline)
  --switch-engine    Ignora traduções automáticas de outros provedores na memória
  --incremental      Traduz só arquivos novos ou alterados (padrão: true)
  --no-proxy         Não usar o pool de proxies quando o Google bloquear o IP
  --dry-run          Calcula a estimativa pré-voo sem alterar arquivos
  --review           Pausa antes de gravar para inspecionar a pasta de processamento (só em terminal)
  --check            Executa verificação estática + smoke test headless após traduzir
  --tour             Durante --check, testa carregamento de mapas e cenas comuns
  --json             Emite eventos em JSON Lines para automação
  --tui / --gui      Força a interface de terminal ou desktop
  --native           Sinônimo de --gui
  --lang pt|en       Idioma da interface nesta execução (ou SLIME_LANG); 'slime lang en' grava a preferência
  -h, --help         Exibe esta mensagem

OPÇÕES DOS EXTRATORES (--opt chave=valor):
  csv.columns=value,text     Colunas a traduzir, separadas por vírgula (vazio: automático)
  csv.delimiter=;            Delimitador do CSV; use \t para tab (vazio: automático)
  json.keys=text,name        Chaves JSON a traduzir; * ou all para todas (vazio: padrão)
  wolf.preserve_title=true   Mantém o título do Game.dat para não invalidar saves (padrão: true)
  wolf.target_font=Nome      Fonte gravada no Game.dat (vazio: mantém a do jogo)
  wolf.repack_mode=false     true também gera Data/Data.wolf (padrão: arquivos soltos em Data/)
  unity.slot=es              Slot nativo do Unity ANToolkit: es, ru, ja ou zh-CN (padrão: es)
  unity.locale=english       Locale do bundle Unity.Localization StringTable (padrão: automático)
  unity.include=Classe.campo Classes ou campos do unityassets a traduzir além dos reconhecidos
  unity.exclude=speaker      Classes ou campos do unityassets a deixar de fora

MEMÓRIA DE TRADUÇÃO:
  slime tm                                              # total de entradas
  slime tm export --src ja --tgt pt --out f.tmx [--status reviewed,locked]
  slime tm import --file f.tmx [--engine human] [--status reviewed|locked|machine]
  slime tm glossary --src ja --tgt pt --source "ルイ" --target "Rui"
  slime tm glossary --src ja --tgt pt --list
  slime tm repair [--db memory.db] [--apply]            # dry-run por padrão; --apply faz backup e grava
  slime tm migrate-legacy --dir cache [--db memory.db]  # importa cache/<engine>/cache_<src>_<tgt>.json

NOMES DE ARQUIVO:
  slime filenames -i <pasta> [-o <saída>] [-t google -s ja -d pt] [--keep-original]

VERIFICAÇÃO E ADOÇÃO:
  slime check <pasta-traduzida> [--original <pasta>] [--fix] [--tour] [--runtime=false]
  slime verify <pasta-traduzida> [--original <pasta>]
  slime adopt <pasta-traduzida> --original <pasta> -e <extrator> [-s en -d pt]

EXEMPLOS:
  slime                                   # TUI interativa na pasta atual
  slime --gui                             # Janela desktop
  slime translate -i ./MeuJogo -d pt      # Tradução headless
  slime -i ./MeuJogo -t deepl --no-backup
  slime -i ./textos -e json --opt json.keys=text,name
  slime -i ./loc.csv --opt csv.delimiter=';' --opt csv.columns=Text
`,

	"unknown_command":        "Comando desconhecido: %s\n\n",
	"err_gui_start":          "Erro ao iniciar interface desktop: %v\n",
	"err_tui_start":          "Erro ao iniciar TUI: %v\n",
	"err_option_format":      "use chave=valor (recebido %q)",
	"err_unknown_translator": "tradutor desconhecido: %s (use google, deepl ou ollama)",
	"err_detect":             "Erro ao detectar jogo em %s: %v\n",
	"err_estimate":           "Erro ao calcular estimativa: %v\n",
	"err_run":                "Erro durante a tradução: %v\n",
	"err_memory_resolve":     "erro ao resolver banco de memória: %v",
	"err_memory_open":        "erro ao abrir banco de memória %s: %v",
	"err_job_running":        "já há uma tradução em andamento",
	"err_no_game_path":       "nenhum caminho de jogo foi informado",
	"err_no_target_lang":     "escolha o idioma de destino",
	"err_no_provider":        "escolha um serviço de tradução ou use só a memória",
	"err_review_rejected":    "tradução recusada na revisão manual: nenhum arquivo foi gravado",
	"err_write_cancelled":    "cancelado: as correções não chegaram ao jogo e entram na próxima tradução",
	"err_needs_full_run":     "elas estão salvas só na memória, porque esta tradução pulou arquivos que podem ter o mesmo texto; faça uma tradução completa para levá-las ao jogo",
	"err_game_updated":       "elas estão salvas só na memória, porque o jogo foi atualizado depois desta tradução; traduza de novo para levá-las ao jogo",
	"err_container_output":   "elas estão salvas só na memória, porque não dá para refazer o contêiner do jogo em outra pasta de saída; faça uma tradução completa",
	"err_backup":             "não foi possível criar o backup em %s: %v",
	"err_commit":             "não foi possível gravar os arquivos traduzidos: %v",
	"err_keep_original":      "não foi possível guardar o original no backup: %v",
	"err_dangerous_path":     "pasta do sistema ou da lixeira, que o Slime não altera",
	"err_path_not_found":     "o caminho não existe",
	"err_not_a_dir":          "o caminho não é uma pasta",
	"err_workspace":          "não foi possível criar a pasta temporária: %v",
	"err_unsupported":        "nenhum formato de jogo compatível foi encontrado",
	"err_unknown_extractor":  "extrator desconhecido %q (use rpgmaker, wolfrpg, antoolkit, unityloc, playmaker, unityassets, godot, csv ou json)",
	"err_no_antoolkit":       "%v: não há Assembly-CSharp.dll com ANToolkit.Localization",
	"err_no_unityloc":        "%v: não há bundles StringTable do Unity.Localization",
	"err_no_unity_texts":     "%v: nenhum texto traduzível nos arquivos do jogo Unity (sem as classes do jogo, como num IL2CPP de versão não suportada ou criptografado, só os TextAssets são lidos)",
	"err_unity_source_lang":  "idioma de origem %q não está nas tabelas do I2 Localization (disponíveis: %s)",
	"err_hendrix_no_source":  "game_messages.csv não tem texto em %q fora da coluna de destino; escolha outro idioma de origem (colunas com texto: %s)",
	"err_no_godot_pck":       "%v: não há .pck do Godot ao lado do executável",
	"err_unknown_option":     "opção de extrator desconhecida %q (aceitas: %s)",
	"err_option_bool":        "valor inválido em %s: %q (use true ou false)",
	"err_option_delimiter":   "valor inválido em %s: %q (use um só caractere ou \\t)",
	"err_option_slot":        "unity.slot desconhecido: %q (use es, ru, ja ou zh-CN)",
	"err_memory_closed":      "a Memória de Tradução já foi fechada",
	"err_memory_schema":      "o arquivo da Memória de Tradução tem um formato incompatível",
	"err_provider_rate":      "o provedor limitou as requisições (HTTP 429)",
	"err_provider_down":      "o provedor está fora do ar",
	"err_provider_auth":      "o provedor recusou o acesso (HTTP 401/403)",
	"err_godot_pck":          "pacote .pck do Godot não compatível",
	"err_tmx":                "TMX inválido: %v",
	"err_wolf_pro":           "o arquivo usa a proteção do WOLF RPG Pro 3.x; remova-a antes (por exemplo com 'Remove Pro Protection', do UberWolf)",
	"err_step":               "falha na etapa %s: %v",
	"err_store_batch":        "não foi possível guardar na memória um lote já traduzido: %v",
	"err_option_locale":      "unity.locale desconhecido: %q (disponíveis: %s)",

	"detected_game":    "Jogo detectado: %s (%s)\n",
	"detected_data":    "Pasta de dados: %s (%d arquivos)\n",
	"detected_service": "Serviço: %s | Idiomas: %s → %s\n",
	"estimate_title":   "\n--- Estimativa Pré-Voo ---",
	"estimate_files":   "Arquivos: %d (a processar: %d) | Segmentos: %d (na memória: %d)\n",
	"estimate_time":    "Tempo estimado: %s | Backup: %s\n",
	"review_prompt":    "\nRevise os arquivos traduzidos em: %s\nEnter para gravar no jogo, 'n' para abortar: ",

	"event_phase": "[FASE] %s: %s\n",
	"event_warn":  "[AVISO] %s: %s\n",
	"event_end":   "[FIM] %d concluído(s), %d parcial(is), %d com erro em %s\n",

	"job_game":          "Jogo",
	"job_scanning":      "Varrendo arquivos",
	"job_backup":        "Criando backup dos arquivos originais...",
	"job_no_metadata":   "Nenhum .slime/meta.json encontrado: executando tradução completa",
	"job_extracting":    "Extraindo textos...",
	"job_memory_lookup": "Consultando Memória de Tradução...",
	"job_memory_apply":  "Aplicando Memória de Tradução...",
	"job_memory_save":   "Salvando na Memória de Tradução...",
	"job_translating":   "Traduzindo %d texto(s) único(s)...",
	"job_throttled":     "O provedor limitou as requisições (HTTP 429)",
	"job_paused":        "Pausado pelo usuário",
	"job_resumed":       "Retomado",
	"job_preparing":     "Preparando arquivos traduzidos...",
	"job_guard":         "Proteção pré-injeção: %s",
	"job_rebuild_fail":  "Aviso: não foi possível regravar um contêiner (.wolf, .pck): %v",
	"job_repack_fail":   "Aviso: não foi possível reempacotar %s: %v",
	"job_writing":       "Gravando arquivos na pasta de destino...",
	"job_metadata":      "Atualizando metadado (.slime/meta.json)...",
	"job_metadata_fail": "Aviso: não foi possível gravar o metadado do jogo: %v",
	"job_check":         "Executando verificação pós-tradução e auto-correção...",
	"job_check_fail":    "Aviso: verificação pós-tradução falhou: %v",
	"job_check_errors":  "verificação pós-tradução encontrou %d erro(s) (ex.: %s)",
	"job_finished":      "Concluído",
	"job_interrupted":   "Interrompido: %v",

	"job_file_queued":       "Na fila de processamento...",
	"job_file_extracted":    "%d texto(s) extraído(s)",
	"job_file_extract_fail": "Erro na extração: %v",
	"job_file_save_fail":    "Erro ao salvar arquivo: %v",
	"job_file_font":         "Fonte do jogo substituída",
	"job_file_language":     "Idioma registrado no plugin",
	"job_file_no_texts":     "Sem textos para traduzir",
	"job_file_partial":      "Tradução parcial (%d/%d)",
	"job_file_reverted":     "Parte devolvida ao original pela verificação",
	"job_file_cached":       "Resolvido pela Memória de Tradução",
	"job_file_done":         "Processado com sucesso",
	"job_file_unread":       "Textos não lidos: %s (classes do jogo). %s",
	"job_file_unread_more":  "%s e mais %d",

	"summary_failed":  "--- Arquivos com falha de processamento ---",
	"summary_partial": "--- Arquivos com tradução parcial (<100%) ---",
	"summary_line":    "Segmentos: %d (memória: %d, novos: %d) | Backup: %s | Metadado: %s\n",

	"verify_no_meta": "Sem metadado em %s. Use 'slime adopt' para registrar o jogo.\n",
	"verify_summary": "Resumo: %s\n",

	"adopt_usage":    "adopt exige a pasta traduzida, --original e -e/--extractor (rpgmaker, wolfrpg, antoolkit, unityloc, playmaker, unityassets, godot, csv, json).",
	"adopt_no_dir":   "Pasta não existe: %s\n",
	"adopt_saved":    "Metadado gravado em %s\n  %d arquivo(s) registrados: %s\n",
	"flag_original":  "Pasta com os arquivos originais",
	"flag_extractor": "Extrator: rpgmaker, wolfrpg, antoolkit, unityloc, playmaker, unityassets, godot, csv, json",
	"flag_source":    "Idioma de origem",
	"flag_target":    "Idioma de destino",

	"tm_count":              "Memória de Tradução (%s): %d entradas registradas.\n",
	"tm_export_need":        "tm export exige --src, --tgt e --out",
	"tm_export_done":        "%d segmentos exportados para %s\n",
	"tm_import_need":        "tm import exige --file e --status reviewed, locked ou machine",
	"tm_import_done":        "%d segmentos importados (status=%s), %d ignorados (incompletos)\n",
	"tm_gloss_need":         "tm glossary exige --src e --tgt",
	"tm_gloss_terms":        "Use --source e --target para travar um termo, ou --list para listar.",
	"tm_locked":             "Travado: %q -> %q\n",
	"tm_unknown_sub":        "Subcomando desconhecido: tm %s (use export, import ou glossary)\n",
	"tm_verb_would":         "seriam afetadas",
	"tm_verb_applied":       "afetadas",
	"tm_repair_db":          "Banco: %s\n",
	"tm_repair_case":        "Caixa de códigos de controle restaurada",
	"tm_repair_name":        "Tags \\NAME[...] normalizadas",
	"tm_repair_xtok":        "Linhas com __XTOK_ removidas",
	"tm_repair_engine":      "Linhas de engines de teste removidas",
	"tm_repair_rows":        "%s: %d linhas %s\n",
	"tm_repair_prot":        "Linhas reviewed/locked %s: %d\n",
	"tm_repair_backup":      "Backup: %s\n",
	"tm_repair_dry":         "Dry-run: nada foi alterado. Use --apply para gravar.",
	"tm_migrate_need":       "tm migrate-legacy exige --dir",
	"tm_migrate_done":       "%d arquivos, %d entradas importadas em %s\n",
	"tm_migrate_skip":       "Puladas (tradução nula): %d; com source == target: %d\n",
	"filenames_error":       "erro ao traduzir os nomes de arquivos",
	"filenames_no_input":    "pasta de entrada não encontrada: %s",
	"filenames_none":        "Nenhum arquivo encontrado na pasta ou subpastas.",
	"filenames_start":       "Traduzindo %d nomes de arquivos...",
	"filenames_file_fail":   "Erro ao processar arquivo '%s': %v",
	"filenames_keep_fail":   "Erro ao copiar o original '%s': %v",
	"filenames_done":        "Arquivos traduzidos: %d | Colisões resolvidas: %d | Localização: %s",
	"filenames_failed":      "Nomes distintos não traduzidos: %d; nenhum arquivo de saída foi gravado",
	"filenames_no_answer":   "Nenhuma requisição ao provedor deu certo: verifique se ele está acessível e, no Ollama, se o modelo foi baixado",
	"filenames_kept":        "Originais mantidos: %d\n",
	"list_extractors":       "Extratores disponíveis:",
	"list_translators":      "Tradutores disponíveis:",
	"list_languages":        "Idiomas suportados:",
	"extractor_rpgmaker":    "rpgmaker (RPG Maker MV/MZ/VX Ace/XP)",
	"extractor_wolfrpg":     "wolfrpg (Wolf RPG)",
	"extractor_antoolkit":   "antoolkit (Unity ANToolkit .tjson)",
	"extractor_unityloc":    "unityloc (Unity Localization .bundle)",
	"extractor_playmaker":   "playmaker (Unity PlayMaker data.unity3d)",
	"extractor_unityassets": "unityassets (Unity: campos, I2 Localization e TextAssets)",
	"extractor_godot":       "godot (Godot 4 .pck)",
	"extractor_csv":         "csv (CSV)",
	"extractor_json":        "json (Json)",
	"extractor_auto":        "Automático",
	"lang_pt":               "Português",
	"lang_en":               "Inglês",
	"lang_es":               "Espanhol",
	"lang_fr":               "Francês",
	"lang_it":               "Italiano",
	"lang_ja":               "Japonês",
	"lang_auto":             "Automático (Detectar)",

	"opt_csv_columns":        "Colunas a traduzir",
	"opt_csv_columns_help":   "Nomes separados por vírgula (ex: value,text). Vazio = detecção automática.",
	"opt_csv_delimiter":      "Delimitador",
	"opt_csv_delimiter_help": `Ex: , ; | ou \t. Vazio = detecção automática.`,
	"opt_json_keys":          "Chaves a traduzir",
	"opt_json_keys_help":     "Nomes separados por vírgula (ex: text,name,description) ou * para todas. Vazio = chaves padrão.",
	"opt_godot_keys_help":    "Nomes separados por vírgula. Vazio = em japonês, chinês, coreano ou russo, todo texto nessa escrita; nos demais idiomas, as chaves padrão do JSON.",
	"opt_wolf_title":         "Manter título original",
	"opt_wolf_title_help":    "true mantém o título do Game.dat, o que evita invalidar saves existentes.",
	"opt_wolf_font":          "Fonte",
	"opt_wolf_font_help":     "Nome da fonte a gravar no Game.dat. Vazio = mantém a fonte do jogo.",
	"opt_wolf_repack":        "Reempacotar Data.wolf",
	"opt_wolf_repack_help":   "false grava os arquivos traduzidos soltos em Data/; true também gera Data/Data.wolf.",
	"opt_unity_slot":         "Slot de idioma (.tjson)",
	"opt_unity_slot_help":    "Slot nativo usado pelo jogo: es, ru, ja ou zh-CN (padrão: es para PT/ES).",
	"opt_unity_locale":       "Idioma do bundle (.bundle)",
	"opt_unity_locale_help":  "Bundle StringTable a traduzir/sobrescrever (ex: english, ja, zh-CN). Vazio = automático.",
	"opt_unity_include":      "Campos a incluir",
	"opt_unity_include_help": "Classes ou campos a traduzir além dos reconhecidos, separados por vírgula (ex: TalkData.sheets[].list[].speaker).",
	"opt_unity_exclude":      "Campos a excluir",
	"opt_unity_exclude_help": "Classes ou campos a deixar de fora, separados por vírgula (ex: speaker, DebugMenu).",
	"opt_deepl_key":          "Chave da API DeepL",
	"opt_deepl_key_help":     "Se vazio, usa a variável de ambiente DEEPL_API_KEY.",

	"lang_current":   "Idioma da interface: %s (%s)\n",
	"lang_saved":     "Idioma da interface gravado: %s. Reinicie o aplicativo para aplicar.\n",
	"lang_invalid":   "Idioma não suportado: %s (use pt ou en)\n",
	"lang_save_fail": "Não foi possível gravar a preferência: %v\n",

	"ui_title":                 "Slime RPG",
	"ui_step_game":             "Jogo",
	"ui_step_configure":        "Configurar",
	"ui_step_translate":        "Traduzir",
	"ui_label_language":        "Idioma da interface",
	"ui_which_game":            "Qual jogo vamos traduzir?",
	"ui_use_game":              "Usar este jogo",
	"ui_browse_folders":        "Navegar nas pastas…",
	"ui_drop_hint":             "Arraste a pasta do jogo para cá",
	"ui_label_extractor":       "Extrator",
	"ui_extractor_hint":        "Se o jogo não for reconhecido ou o formato estiver errado, escolha aqui como ler os arquivos.",
	"ui_label_service":         "Serviço de tradução",
	"ui_hint_google":           "Grátis e sem chave de API; pode limitar requisições em grandes lotes.",
	"ui_hint_deepl":            "Traduções neurais de alta fidelidade; requer chave da API (Free ou Pro).",
	"ui_hint_ollama":           "LLM local privada e offline (ex: llama3, qwen2.5, gemma2).",
	"ui_label_deepl_key":       "Chave da API DeepL",
	"ui_deepl_key_placeholder": "Vazio: usa DEEPL_API_KEY do ambiente",
	"ui_label_source":          "Idioma de origem",
	"ui_label_target":          "Idioma de destino",
	"ui_only_changed":          "Só o que mudou",
	"ui_err_same_language":     "Escolha idiomas de origem e destino diferentes.",
	"ui_use_proxies":           "Usar rotação de proxies se o Google limitar conexões",
	"ui_est_to_translate":      "textos para traduzir",
	"ui_est_cache":             "%d de %d já na memória (%d%%)",
	"ui_est_no_files":          "Nenhum arquivo deste formato foi encontrado. Volte e escolha outro extrator.",
	"ui_stat_files":            "Arquivos",
	"ui_stat_backup":           "Backup",
	"ui_stat_time":             "Tempo aproximado",
	"ui_files_of":              "%d de %d",
	"ui_btn_pause":             "Pausar",
	"ui_btn_resume":            "Retomar",
	"ui_btn_cancel":            "Cancelar",
	"ui_confirm_cancel":        "Cancelar a tradução?",
	"ui_files_in_progress":     "Arquivos em processamento",
	"ui_col_file":              "Arquivo",
	"ui_col_status":            "Status",
	"ui_col_message":           "Mensagem",
	"ui_col_progress":          "Progresso",
	"ui_review_title":          "Revisar traduções",
	"ui_review_filter":         "Filtro",
	"ui_review_source":         "Original",
	"ui_review_target":         "Tradução",
	"ui_review_autosave":       "A edição também é salva ao escolher outro texto ou sair da revisão.",
	"ui_review_refused":        "Este texto não pôde ser salvo",
	"ui_review_empty":          "A tradução não pode ficar vazia.",
	"ui_review_name_taken":     "Outro item do mesmo arquivo já tem esse nome, e o jogo os confundiria: use um texto diferente.",
	"ui_review_format":         "O jogo não aceita este texto: mantenha códigos como %s e %d iguais aos do original.",
	"ui_review_full_run":       "elas estão salvas só na memória, porque esta tradução pulou arquivos que podem ter o mesmo texto. Em Configurar, desmarque \"%s\" e traduza de novo.",
	"ui_review_not_written":    "esta tradução não foi gravada no jogo. As correções estão salvas na memória: traduza de novo para levá-las ao jogo.",
	"ui_review_discard":        "Descartar",
	"ui_review_keep":           "Voltar ao texto",
	"ui_btn_save":              "Salvar",
	"ui_btn_lock":              "Salvar e travar",
	"ui_result_where":          "Onde ficou cada coisa",
	"ui_btn_new_game":          "Traduzir outro jogo",
	"ui_btn_translate":         "Traduzir textos",
	"ui_btn_open_game":         "Abrir pasta do jogo",
	"tui_quit":                 "Slime RPG finalizado.\n",
	"tui_step_game":            "Jogo",
	"tui_step_config":          "Configurar",
	"tui_step_translate":       "Tradução",
	"tui_step_result":          "Resultado",
	"tui_open_title":           "Qual jogo vamos traduzir?",
	"tui_open_sub":             "O Slime procurou um jogo na pasta atual.",
	"tui_open_box":             "Escolha uma pasta",
	"tui_open_detected":        "Jogo detectado aqui   %s   %s",
	"tui_open_type_path":       "Digitar caminho…",
	"tui_open_path_prompt":     "Caminho do jogo: ",
	"tui_open_tip":             "Dica: slime translate -i <pasta> faz o mesmo sem perguntas.",
	"tui_no_game_found":        "Nenhum jogo encontrado em %s",
	"tui_no_game_detected":     "nenhum jogo detectado em %s",
	"tui_cfg_title":            "Configurar",
	"tui_cfg_none":             "(nenhum jogo)",
	"tui_cfg_info":             "%s · %s · %d arquivos",
	"tui_cfg_service":          "Serviço",
	"tui_hint_memory":          "Usa só traduções já salvas; nada vai para a internet.",
	"tui_cfg_source":           "Idioma de origem (s)",
	"tui_cfg_target":           "Idioma de destino (d)",
	"tui_cfg_incremental":      "Só o que mudou (espaço)",
	"tui_cfg_proxies":          "Usar proxies se o Google bloquear o IP (x)",
	"tui_cfg_check":            "Verificar jogo após traduzir (headless)",
	"tui_cfg_backup":           "Backup ligado · saída na própria pasta",
	"tui_provider_memory":      "Só memória",
	"tui_filter_all":           "Todos",
	"tui_filter_partial":       "Parciais",
	"tui_ollama_model_label":   "Modelo do Ollama",
	"tui_ollama_model_help":    "Vazio usa OLLAMA_MODEL ou qwen2.5.",
	"tui_ollama_host_label":    "Endereço do Ollama",
	"tui_ollama_host_help":     "Vazio usa OLLAMA_HOST ou o endereço local.",
	"tui_est_title":            "Estimativa",
	"tui_est_calc":             "Calculando…",
	"tui_est_fail":             "Não foi possível estimar:",
	"tui_est_files":            "Arquivos  %d de %d",
	"tui_est_backup":           "Backup    ",
	"tui_trans_title":          "Traduzindo %s",
	"tui_trans_phase":          "Fase: %s",
	"tui_trans_paused":         "%s (pausado)",
	"tui_trans_progress":       "%d de %d segmentos · %d da memória · %d traduzidos agora · %d de %d arquivos",
	"tui_trans_files":          "Arquivos · %d",
	"tui_trans_more":           "%d outros arquivos",
	"tui_result_ok":            "Jogo traduzido",
	"tui_result_fail":          "Tradução não concluída",
	"tui_result_done":          "%s foi processado em %s.",
	"tui_result_counts":        "%s %d completos   %s %d parciais   %s %d com erro   %s %d novos na memória   %s %d da memória\n\n",
	"tui_tag_partial":          "parcial",
	"tui_tag_error":            "erro   ",
	"tui_tag_notice":           "aviso  ",
	"tui_where_backup":         "Original (backup)",
	"tui_where_log":            "Registro",
	"tui_result_exit":          "Código de saída %d · na CLI, use --json para automação\n",
	"tui_review_sub":           "correções vão para a Memória de Tradução e para o jogo",
	"tui_review_empty":         "Nenhum segmento neste filtro.",
	"tui_review_file":          "Arquivo:   ",
	"tui_review_source":        "Origem:    ",
	"tui_review_target":        "Tradução:  ",
	"tui_review_saved":         "Correção salva na memória; ela vai para o jogo ao sair da revisão.",
	"tui_review_writing":       "Gravando as correções no jogo…",
	"tui_review_leaving":       "Gravando e verificando… ctrl+c de novo sai sem levar as correções ao jogo.",
	"tui_review_written":       "Correções gravadas no jogo: %d arquivo(s).",
	"tui_review_write_fail":    "Nem todas as correções chegaram ao jogo: %v",
	"review_err_memory":        "não foi possível salvar a correção na Memória de Tradução: %v",
	"review_err_commit":        "não foi possível gravar os arquivos corrigidos: %v",
	"review_err_undo":          "não foi possível desfazer a gravação cancelada: %v",
	"review_err_file":          "não foi possível aplicar as correções em %s",
	"review_err_container":     "não foi possível refazer o contêiner do jogo: %v",
	"review_err_refused":       "correção recusada, pois quebraria o jogo: %s",
	"review_err_unchecked":     "as correções foram gravadas, mas não verificadas: %v",
	"review_err_reverted":      "a verificação pós-tradução devolveu ao original parte de %s",
	"tui_foot_path":            "  digite ou cole o caminho · enter abrir · esc cancelar",
	"tui_foot_open":            "  ↑↓ mover · enter escolher · q sair",
	"tui_foot_config":          "  ↑↓ campo · ←→ alterar · espaço marcar · enter traduzir · esc voltar",
	"tui_foot_translating":     "  p pausar/retomar · c cancelar · ctrl+c sair",
	"tui_foot_edit":            "  digite a tradução · enter salvar · esc cancelar",
	"tui_foot_review":          "  ↑↓ segmento · tab filtro · e editar · b bloquear · esc/enter voltar ao resultado",
	"tui_foot_result":          "  r revisar · v verificar · n outro jogo · q sair",
	"tui_job_stopping":         "Encerrando… ctrl+c de novo sai já e pode deixar o jogo pela metade.",
	"tui_check_ok":             "Verificação concluída: 0 erros (%d aviso(s)).",
	"tui_check_err":            "Verificação encontrou %d erro(s): %s",
	"tui_check_running":        "Verificando o jogo no navegador…",
	"tui_check_stopping":       "Encerrando a verificação e devolvendo os arquivos do jogo ao lugar…",
	"tui_check_healed":         "Auto-correção aplicada em %d arquivo(s); 0 erros.",
	"tui_check_kept":           "Auto-correção aplicada em %d arquivo(s) antes de a verificação parar",
	"tui_foot_default":         "  q sair",
	"tui_err_deepl_key":        "DeepL sem chave: defina DEEPL_API_KEY ou preencha a chave em Configurar",
	"tui_err_memory_path":      "erro ao resolver banco de memória: %v",
	"tui_err_memory_open":      "erro ao abrir banco de memória %s: %v",
	"tui_run_canceled":         "Tradução cancelada: nada foi gravado no jogo.",
	"tui_run_rate_limited":     "O provedor limitou as requisições (HTTP 429): ative os proxies ou use uma VPN e rode de novo.",
	"tui_run_proxies_limited":  "O provedor limitou as requisições (HTTP 429) mesmo com os proxies: espere um pouco ou use uma VPN e rode de novo.",
	"tui_run_auth":             "O provedor recusou a chave de API (HTTP 401/403).",
	"tui_run_failing":          "O provedor falhou seguidamente: confira o serviço ou o modelo (Ollama).",
	"gui_detecting":            "Procurando jogo…",
	"gui_open_sub":             "Escolha a pasta do jogo ou um arquivo CSV/JSON.",
	"gui_path_placeholder":     "Caminho da pasta ou do arquivo",
	"gui_open_path":            "Abrir",
	"gui_open_fail":            "Não foi possível abrir %s: %s",
	"gui_back":                 "Voltar",
	"gui_canceling":            "Cancelando…",
	"gui_cancel_no":            "Continuar traduzindo",
	"gui_cancel_yes":           "Cancelar tradução",
	"gui_cancel_note":          "O que já foi traduzido fica guardado na memória.",
	"gui_result_counts":        "%d completos · %d parciais · %d com erro",
	"gui_open_backup":          "Abrir backup",
	"gui_status_waiting":       "na fila",
	"gui_status_process":       "processando",
	"gui_status_cached":        "da memória",
	"gui_status_success":       "concluído",
	"gui_status_partial":       "parcial",
	"gui_status_error":         "erro",
	"gui_status_ignore":        "ignorado",
	"gui_theme_dark":           "Usar o tema escuro",
	"gui_theme_light":          "Usar o tema claro",
	"gui_row_engine":           "Engine",
	"gui_row_data":             "Dados",
	"gui_row_language":         "Idioma provável",
	"gui_row_game":             "Pasta do jogo",
	"gui_progress":             "%d de %d textos · %d de %d arquivos",
	"gui_legend_memory":        "%d da memória",
	"gui_legend_new":           "%d traduzidos agora",
	"gui_legend_left":          "%d na fila",
	"gui_total_complete":       "completos",
	"gui_total_partial":        "parciais",
	"gui_total_error":          "com erro",
	"gui_total_new":            "textos novos",
	"gui_partial_note":         "Alguns textos ficaram sem tradução completa. Você pode corrigi-los na revisão.",
}
