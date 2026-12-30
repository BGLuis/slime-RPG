package i18n

var en = map[string]string{
	"usage": `Slime RPG (Go Edition) v%s

USAGE:
  slime [command] [options]

COMMANDS:
  translate       Extract, translate and reinject game text (default)
  check           Validate JSON/JS/assets and run headless boot smoke test (MV/MZ)
  verify          Check the translated folder against .slime/meta.json
  adopt           Register the metadata of an already translated game
  filenames       Translate the file names of a folder
  tm              Translation Memory: count, TMX export/import and glossary
  list            List supported extractors, translators and languages
  lang            Show or save the interface language (pt, en)
  version         Show detailed version and build information

TRANSLATION OPTIONS:
  -i, --input        Game root folder or file (default: current folder)
  -o, --output       Destination folder (default: the input itself)
  -e, --extractor    Force the extractor: rpgmaker, wolfrpg, antoolkit, unityloc, playmaker, unityassets, godot, csv, json (default: auto-detect)
  --opt key=value    Extractor option; repeat for several (see EXTRACTOR OPTIONS)
  -t, --translator   Provider: google, deepl, ollama (default: google)
  -s, --source       Source language (default: detected from the game; in filenames, ja)
  -d, --target       Target language (default: pt)
  --synopsis         Game synopsis to give Ollama context
  --model            Ollama model (default: $OLLAMA_MODEL or qwen2.5)
  --no-backup        Do not create the <folder>-<source> backup
  --memory-only      Apply only the Translation Memory, no network (alias: --offline)
  --switch-engine    Ignore automatic translations from other providers in memory
  --incremental      Translate only new or changed files (default: true)
  --no-proxy         Do not use the proxy pool when Google blocks the IP
  --dry-run          Compute the pre-flight estimate without changing files
  --review           Pause before writing to inspect the processing folder (terminal only)
  --check            Run static validation + headless smoke test after translating
  --tour             During --check, test map loading and common scenes
  --json             Emit events as JSON Lines for automation
  --tui / --gui      Force the terminal or desktop interface
  --native           Alias for --gui
  --lang pt|en       Interface language for this run (or SLIME_LANG); 'slime lang en' saves the preference
  -h, --help         Show this message

EXTRACTOR OPTIONS (--opt key=value):
  csv.columns=value,text     Columns to translate, comma-separated (empty: automatic)
  csv.delimiter=;            CSV delimiter; use \t for tab (empty: automatic)
  json.keys=text,name        JSON keys to translate; * or all for every key (empty: default)
  wolf.preserve_title=true   Keep the Game.dat title so saves stay valid (default: true)
  wolf.target_font=Name      Font written to Game.dat (empty: keep the game's font)
  wolf.repack_mode=false     true also generates Data/Data.wolf (default: loose files in Data/)
  unity.slot=es              Native Unity ANToolkit slot: es, ru, ja or zh-CN (default: es)
  unity.locale=english       Unity.Localization StringTable bundle locale (default: automatic)
  unity.include=Class.field  unityassets classes or fields to translate besides the recognized ones
  unity.exclude=speaker      unityassets classes or fields to leave out

TRANSLATION MEMORY:
  slime tm                                              # total entries
  slime tm export --src ja --tgt pt --out f.tmx [--status reviewed,locked]
  slime tm import --file f.tmx [--engine human] [--status reviewed|locked|machine]
  slime tm glossary --src ja --tgt pt --source "ルイ" --target "Rui"
  slime tm glossary --src ja --tgt pt --list
  slime tm repair [--db memory.db] [--apply]            # dry-run by default; --apply backs up and writes
  slime tm migrate-legacy --dir cache [--db memory.db]  # imports cache/<engine>/cache_<src>_<tgt>.json

FILE NAMES:
  slime filenames -i <folder> [-o <output>] [-t google -s ja -d pt] [--keep-original]

VERIFY AND ADOPT:
  slime check <translated-folder> [--original <folder>] [--fix] [--tour] [--runtime=false]
  slime verify <translated-folder> [--original <folder>]
  slime adopt <translated-folder> --original <folder> -e <extractor> [-s en -d pt]

EXAMPLES:
  slime                                   # Interactive TUI in the current folder
  slime --gui                             # Desktop window
  slime translate -i ./MyGame -d pt       # Headless translation
  slime -i ./MyGame -t deepl --no-backup
  slime -i ./texts -e json --opt json.keys=text,name
  slime -i ./loc.csv --opt csv.delimiter=';' --opt csv.columns=Text
`,

	"unknown_command":        "Unknown command: %s\n\n",
	"err_gui_start":          "Error starting desktop interface: %v\n",
	"err_tui_start":          "Error starting TUI: %v\n",
	"err_option_format":      "use key=value (got %q)",
	"err_unknown_translator": "unknown translator: %s (use google, deepl or ollama)",
	"err_detect":             "Error detecting game in %s: %v\n",
	"err_estimate":           "Error computing estimate: %v\n",
	"err_run":                "Error during translation: %v\n",
	"err_memory_resolve":     "error resolving memory database: %v",
	"err_memory_open":        "error opening memory database %s: %v",
	"err_job_running":        "a translation is already running",
	"err_no_game_path":       "no game path was given",
	"err_no_target_lang":     "choose the target language",
	"err_no_provider":        "choose a translation service or use the memory only",
	"err_review_rejected":    "translation rejected in the manual review: no file was written",
	"err_write_cancelled":    "cancelled: the corrections did not reach the game and go in with the next translation",
	"err_needs_full_run":     "they are saved only to memory, because this translation skipped files that may have the same text; run a full translation to take them to the game",
	"err_game_updated":       "they are saved only to memory, because the game was updated after this translation; translate again to take them to the game",
	"err_container_output":   "they are saved only to memory, because the game container cannot be rebuilt in a separate output folder; run a full translation",
	"err_backup":             "could not create the backup at %s: %v",
	"err_commit":             "could not write the translated files: %v",
	"err_keep_original":      "could not keep the original in the backup: %v",
	"err_dangerous_path":     "system or trash folder, which Slime does not change",
	"err_path_not_found":     "the path does not exist",
	"err_not_a_dir":          "the path is not a folder",
	"err_workspace":          "could not create the temporary folder: %v",
	"err_unsupported":        "no supported game format was found",
	"err_unknown_extractor":  "unknown extractor %q (use rpgmaker, wolfrpg, antoolkit, unityloc, playmaker, unityassets, godot, csv or json)",
	"err_no_antoolkit":       "%v: there is no Assembly-CSharp.dll with ANToolkit.Localization",
	"err_no_unityloc":        "%v: there are no Unity.Localization StringTable bundles",
	"err_no_unity_texts":     "%v: no translatable text in the Unity game files (without the game classes, as in an unsupported or encrypted IL2CPP build, only TextAssets are read)",
	"err_unity_source_lang":  "source language %q is not in the I2 Localization tables (available: %s)",
	"err_hendrix_no_source":  "game_messages.csv has no text in %q outside the target column; choose another source language (columns with text: %s)",
	"err_no_godot_pck":       "%v: there is no Godot .pck next to the executable",
	"err_unknown_option":     "unknown extractor option %q (known: %s)",
	"err_option_bool":        "invalid value in %s: %q (use true or false)",
	"err_option_delimiter":   "invalid value in %s: %q (use a single character or \\t)",
	"err_option_slot":        "unknown unity.slot: %q (use es, ru, ja or zh-CN)",
	"err_memory_closed":      "the Translation Memory is already closed",
	"err_memory_schema":      "the Translation Memory file has an incompatible format",
	"err_provider_rate":      "the provider limited the requests (HTTP 429)",
	"err_provider_down":      "the provider is unavailable",
	"err_provider_auth":      "the provider refused the access (HTTP 401/403)",
	"err_godot_pck":          "unsupported Godot .pck",
	"err_tmx":                "invalid TMX: %v",
	"err_wolf_pro":           "the file uses the WOLF RPG Pro 3.x protection; remove it first (for example with 'Remove Pro Protection', from UberWolf)",
	"err_step":               "step %s failed: %v",
	"err_store_batch":        "could not store an already translated batch in the memory: %v",
	"err_option_locale":      "unknown unity.locale: %q (available: %s)",

	"detected_game":    "Game detected: %s (%s)\n",
	"detected_data":    "Data folder: %s (%d files)\n",
	"detected_service": "Service: %s | Languages: %s → %s\n",
	"estimate_title":   "\n--- Pre-flight Estimate ---",
	"estimate_files":   "Files: %d (to process: %d) | Segments: %d (in memory: %d)\n",
	"estimate_time":    "Estimated time: %s | Backup: %s\n",
	"review_prompt":    "\nReview the translated files in: %s\nPress Enter to write to the game, 'n' to abort: ",

	"event_phase": "[PHASE] %s: %s\n",
	"event_warn":  "[WARN] %s: %s\n",
	"event_end":   "[END] %d complete, %d partial, %d with errors in %s\n",

	"job_game":          "Game",
	"job_scanning":      "Scanning files",
	"job_backup":        "Backing up the original files...",
	"job_no_metadata":   "No .slime/meta.json found: running a full translation",
	"job_extracting":    "Extracting texts...",
	"job_memory_lookup": "Checking the Translation Memory...",
	"job_memory_apply":  "Applying the Translation Memory...",
	"job_memory_save":   "Saving to the Translation Memory...",
	"job_translating":   "Translating %d unique text(s)...",
	"job_throttled":     "The provider rate-limited the requests (HTTP 429)",
	"job_paused":        "Paused by the user",
	"job_resumed":       "Resumed",
	"job_preparing":     "Preparing the translated files...",
	"job_guard":         "Pre-injection guard: %s",
	"job_rebuild_fail":  "Warning: could not rewrite a container (.wolf, .pck): %v",
	"job_repack_fail":   "Warning: could not repack %s: %v",
	"job_writing":       "Writing files to the output folder...",
	"job_metadata":      "Updating the metadata (.slime/meta.json)...",
	"job_metadata_fail": "Warning: could not write the game metadata: %v",
	"job_check":         "Running the post-translation check and auto-fix...",
	"job_check_fail":    "Warning: the post-translation check failed: %v",
	"job_check_errors":  "the post-translation check found %d error(s) (e.g. %s)",
	"job_finished":      "Finished",
	"job_interrupted":   "Interrupted: %v",

	"job_file_queued":       "Queued for processing...",
	"job_file_extracted":    "%d text(s) extracted",
	"job_file_extract_fail": "Extraction error: %v",
	"job_file_save_fail":    "Error saving file: %v",
	"job_file_font":         "Game font replaced",
	"job_file_language":     "Language registered in the plugin",
	"job_file_no_texts":     "No texts to translate",
	"job_file_partial":      "Partial translation (%d/%d)",
	"job_file_reverted":     "Part reverted to the original by the check",
	"job_file_cached":       "Resolved from the Translation Memory",
	"job_file_done":         "Processed successfully",
	"job_file_unread":       "Texts not read: %s (game classes). %s",
	"job_file_unread_more":  "%s and %d more",

	"summary_failed":  "--- Files that failed processing ---",
	"summary_partial": "--- Partially translated files (<100%) ---",
	"summary_line":    "Segments: %d (memory: %d, new: %d) | Backup: %s | Metadata: %s\n",

	"verify_no_meta": "No metadata in %s. Use 'slime adopt' to register the game.\n",
	"verify_summary": "Summary: %s\n",

	"adopt_usage":    "adopt requires the translated folder, --original and -e/--extractor (rpgmaker, wolfrpg, antoolkit, unityloc, playmaker, unityassets, godot, csv, json).",
	"adopt_no_dir":   "Folder does not exist: %s\n",
	"adopt_saved":    "Metadata written to %s\n  %d file(s) registered: %s\n",
	"flag_original":  "Folder with the original files",
	"flag_extractor": "Extractor: rpgmaker, wolfrpg, antoolkit, unityloc, playmaker, unityassets, godot, csv, json",
	"flag_source":    "Source language",
	"flag_target":    "Target language",

	"tm_count":              "Translation Memory (%s): %d entries registered.\n",
	"tm_export_need":        "tm export requires --src, --tgt and --out",
	"tm_export_done":        "%d segments exported to %s\n",
	"tm_import_need":        "tm import requires --file and --status reviewed, locked or machine",
	"tm_import_done":        "%d segments imported (status=%s), %d skipped (incomplete)\n",
	"tm_gloss_need":         "tm glossary requires --src and --tgt",
	"tm_gloss_terms":        "Use --source and --target to lock a term, or --list to list them.",
	"tm_locked":             "Locked: %q -> %q\n",
	"tm_unknown_sub":        "Unknown subcommand: tm %s (use export, import or glossary)\n",
	"tm_verb_would":         "would be affected",
	"tm_verb_applied":       "affected",
	"tm_repair_db":          "Database: %s\n",
	"tm_repair_case":        "Control code casing restored",
	"tm_repair_name":        "\\NAME[...] tags normalized",
	"tm_repair_xtok":        "Rows with __XTOK_ removed",
	"tm_repair_engine":      "Rows from test engines removed",
	"tm_repair_rows":        "%s: %d rows %s\n",
	"tm_repair_prot":        "Reviewed/locked rows %s: %d\n",
	"tm_repair_backup":      "Backup: %s\n",
	"tm_repair_dry":         "Dry-run: nothing was changed. Use --apply to write.",
	"tm_migrate_need":       "tm migrate-legacy requires --dir",
	"tm_migrate_done":       "%d files, %d entries imported into %s\n",
	"tm_migrate_skip":       "Skipped (null translation): %d; with source == target: %d\n",
	"filenames_error":       "failed to translate file names",
	"filenames_no_input":    "input folder not found: %s",
	"filenames_none":        "No files found in the folder or its subfolders.",
	"filenames_start":       "Translating %d file names...",
	"filenames_file_fail":   "Error processing file '%s': %v",
	"filenames_keep_fail":   "Error copying the original '%s': %v",
	"filenames_done":        "Files translated: %d | Collisions resolved: %d | Location: %s",
	"filenames_failed":      "Distinct names not translated: %d; no output files were written",
	"filenames_no_answer":   "No request to the provider succeeded: check that it is reachable and, with Ollama, that the model is downloaded",
	"filenames_kept":        "Originals kept: %d\n",
	"list_extractors":       "Available extractors:",
	"list_translators":      "Available translators:",
	"list_languages":        "Supported languages:",
	"extractor_rpgmaker":    "rpgmaker (RPG Maker MV/MZ/VX Ace/XP)",
	"extractor_wolfrpg":     "wolfrpg (Wolf RPG)",
	"extractor_antoolkit":   "antoolkit (Unity ANToolkit .tjson)",
	"extractor_unityloc":    "unityloc (Unity Localization .bundle)",
	"extractor_playmaker":   "playmaker (Unity PlayMaker data.unity3d)",
	"extractor_unityassets": "unityassets (Unity: fields, I2 Localization and TextAssets)",
	"extractor_godot":       "godot (Godot 4 .pck)",
	"extractor_csv":         "csv (CSV)",
	"extractor_json":        "json (Json)",
	"extractor_auto":        "Automatic",
	"lang_pt":               "Portuguese",
	"lang_en":               "English",
	"lang_es":               "Spanish",
	"lang_fr":               "French",
	"lang_it":               "Italian",
	"lang_ja":               "Japanese",
	"lang_auto":             "Automatic (Detect)",

	"opt_csv_columns":        "Columns to translate",
	"opt_csv_columns_help":   "Names separated by commas (e.g. value,text). Empty = automatic detection.",
	"opt_csv_delimiter":      "Delimiter",
	"opt_csv_delimiter_help": `E.g. , ; | or \t. Empty = automatic detection.`,
	"opt_json_keys":          "Keys to translate",
	"opt_json_keys_help":     "Names separated by commas (e.g. text,name,description) or * for all. Empty = default keys.",
	"opt_godot_keys_help":    "Names separated by commas. Empty = in Japanese, Chinese, Korean or Russian, every text in that script; in other languages, the default JSON keys.",
	"opt_wolf_title":         "Keep the original title",
	"opt_wolf_title_help":    "true keeps the title of Game.dat, so existing saves stay valid.",
	"opt_wolf_font":          "Font",
	"opt_wolf_font_help":     "Name of the font to write to Game.dat. Empty = keep the font of the game.",
	"opt_wolf_repack":        "Repack Data.wolf",
	"opt_wolf_repack_help":   "false writes the translated files loose in Data/; true also generates Data/Data.wolf.",
	"opt_unity_slot":         "Language slot (.tjson)",
	"opt_unity_slot_help":    "Native slot used by the game: es, ru, ja or zh-CN (default: es for PT/ES).",
	"opt_unity_locale":       "Bundle language (.bundle)",
	"opt_unity_locale_help":  "StringTable bundle to translate/overwrite (e.g. english, ja, zh-CN). Empty = automatic.",
	"opt_unity_include":      "Fields to include",
	"opt_unity_include_help": "Classes or fields to translate besides the recognized ones, comma-separated (e.g. TalkData.sheets[].list[].speaker).",
	"opt_unity_exclude":      "Fields to exclude",
	"opt_unity_exclude_help": "Classes or fields to leave out, comma-separated (e.g. speaker, DebugMenu).",
	"opt_deepl_key":          "DeepL API key",
	"opt_deepl_key_help":     "If empty, uses the DEEPL_API_KEY environment variable.",

	"lang_current":   "Interface language: %s (%s)\n",
	"lang_saved":     "Interface language saved: %s. Restart the application to apply it.\n",
	"lang_invalid":   "Unsupported language: %s (use pt or en)\n",
	"lang_save_fail": "Could not save the preference: %v\n",

	"ui_title":                 "Slime RPG",
	"ui_step_game":             "Game",
	"ui_step_configure":        "Configure",
	"ui_step_translate":        "Translate",
	"ui_label_language":        "Interface language",
	"ui_which_game":            "Which game are we translating?",
	"ui_use_game":              "Use this game",
	"ui_browse_folders":        "Browse folders…",
	"ui_drop_hint":             "Drag the game folder here",
	"ui_label_extractor":       "Extractor",
	"ui_extractor_hint":        "If the game is not recognized or the format is wrong, choose here how to read the files.",
	"ui_label_service":         "Translation service",
	"ui_hint_google":           "Free and no API key; may throttle requests on large batches.",
	"ui_hint_deepl":            "High-fidelity neural translation; requires an API key (Free or Pro).",
	"ui_hint_ollama":           "Private, offline local LLM (e.g. llama3, qwen2.5, gemma2).",
	"ui_label_deepl_key":       "DeepL API Key",
	"ui_deepl_key_placeholder": "Empty: uses DEEPL_API_KEY from the environment",
	"ui_label_source":          "Source language",
	"ui_label_target":          "Target language",
	"ui_only_changed":          "Only what changed",
	"ui_err_same_language":     "Choose different source and target languages.",
	"ui_use_proxies":           "Rotate proxies if Google throttles connections",
	"ui_est_to_translate":      "texts to translate",
	"ui_est_cache":             "%d of %d already in memory (%d%%)",
	"ui_est_no_files":          "No file of this format was found. Go back and choose another extractor.",
	"ui_stat_files":            "Files",
	"ui_stat_backup":           "Backup",
	"ui_stat_time":             "Approximate time",
	"ui_files_of":              "%d of %d",
	"ui_btn_pause":             "Pause",
	"ui_btn_resume":            "Resume",
	"ui_btn_cancel":            "Cancel",
	"ui_confirm_cancel":        "Cancel the translation?",
	"ui_files_in_progress":     "Files in progress",
	"ui_col_file":              "File",
	"ui_col_status":            "Status",
	"ui_col_message":           "Message",
	"ui_col_progress":          "Progress",
	"ui_review_title":          "Review translations",
	"ui_review_filter":         "Filter",
	"ui_review_source":         "Source",
	"ui_review_target":         "Translation",
	"ui_review_autosave":       "The edit is also saved when you choose another text or leave the review.",
	"ui_review_refused":        "This text could not be saved",
	"ui_review_empty":          "The translation cannot be empty.",
	"ui_review_name_taken":     "Another item in the same file already has this name, and the game would mix them up: use a different text.",
	"ui_review_format":         "The game does not accept this text: keep codes such as %s and %d as in the original.",
	"ui_review_full_run":       "they are saved only to memory, because this translation skipped files that may have the same text. In Configure, uncheck \"%s\" and translate again.",
	"ui_review_not_written":    "this translation was not written to the game. The corrections are saved to memory: translate again to take them to the game.",
	"ui_review_discard":        "Discard",
	"ui_review_keep":           "Keep editing",
	"ui_btn_save":              "Save",
	"ui_btn_lock":              "Save and lock",
	"ui_result_where":          "Where everything ended up",
	"ui_btn_new_game":          "Translate another game",
	"ui_btn_translate":         "Translate texts",
	"ui_btn_open_game":         "Open game folder",
	"tui_quit":                 "Slime RPG closed.\n",
	"tui_step_game":            "Game",
	"tui_step_config":          "Configure",
	"tui_step_translate":       "Translation",
	"tui_step_result":          "Result",
	"tui_open_title":           "Which game shall we translate?",
	"tui_open_sub":             "Slime looked for a game in the current folder.",
	"tui_open_box":             "Choose a folder",
	"tui_open_detected":        "Game detected here   %s   %s",
	"tui_open_type_path":       "Type a path…",
	"tui_open_path_prompt":     "Game path: ",
	"tui_open_tip":             "Tip: slime translate -i <folder> does the same without asking.",
	"tui_no_game_found":        "No game found in %s",
	"tui_no_game_detected":     "no game detected in %s",
	"tui_cfg_title":            "Configure",
	"tui_cfg_none":             "(no game)",
	"tui_cfg_info":             "%s · %s · %d files",
	"tui_cfg_service":          "Service",
	"tui_hint_memory":          "Uses only saved translations; nothing goes online.",
	"tui_cfg_source":           "Source language (s)",
	"tui_cfg_target":           "Target language (d)",
	"tui_cfg_incremental":      "Only what changed (space)",
	"tui_cfg_proxies":          "Use proxies if Google blocks the IP (x)",
	"tui_cfg_check":            "Check game after translating (headless)",
	"tui_cfg_backup":           "Backup on · output in the same folder",
	"tui_provider_memory":      "Memory only",
	"tui_filter_all":           "All",
	"tui_filter_partial":       "Partial",
	"tui_ollama_model_label":   "Ollama model",
	"tui_ollama_model_help":    "Empty uses OLLAMA_MODEL or qwen2.5.",
	"tui_ollama_host_label":    "Ollama address",
	"tui_ollama_host_help":     "Empty uses OLLAMA_HOST or the local address.",
	"tui_est_title":            "Estimate",
	"tui_est_calc":             "Calculating…",
	"tui_est_fail":             "Could not estimate:",
	"tui_est_files":            "Files     %d of %d",
	"tui_est_backup":           "Backup    ",
	"tui_trans_title":          "Translating %s",
	"tui_trans_phase":          "Phase: %s",
	"tui_trans_paused":         "%s (paused)",
	"tui_trans_progress":       "%d of %d segments · %d from memory · %d translated now · %d of %d files",
	"tui_trans_files":          "Files · %d",
	"tui_trans_more":           "%d more files",
	"tui_result_ok":            "Game translated",
	"tui_result_fail":          "Translation not completed",
	"tui_result_done":          "%s was processed in %s.",
	"tui_result_counts":        "%s %d complete   %s %d partial   %s %d with errors   %s %d new in memory   %s %d from memory\n\n",
	"tui_tag_partial":          "partial",
	"tui_tag_error":            "error  ",
	"tui_tag_notice":           "notice ",
	"tui_where_backup":         "Original (backup)",
	"tui_where_log":            "Log",
	"tui_result_exit":          "Exit code %d · in the CLI, use --json for automation\n",
	"tui_review_sub":           "corrections go to the Translation Memory and to the game",
	"tui_review_empty":         "No segments in this filter.",
	"tui_review_file":          "File:      ",
	"tui_review_source":        "Source:    ",
	"tui_review_target":        "Target:    ",
	"tui_review_saved":         "Correction saved to memory; it goes to the game when you leave the review.",
	"tui_review_writing":       "Writing the corrections to the game…",
	"tui_review_leaving":       "Writing… ctrl+c again leaves without the corrections in the game.",
	"tui_review_written":       "Corrections written to the game: %d file(s).",
	"tui_review_write_fail":    "Not every correction reached the game: %v",
	"review_err_memory":        "could not save the correction to the Translation Memory: %v",
	"review_err_commit":        "could not write the corrected files: %v",
	"review_err_undo":          "could not undo the cancelled write: %v",
	"review_err_file":          "could not apply the corrections to %s",
	"review_err_container":     "could not rebuild the game container: %v",
	"review_err_refused":       "correction refused, it would break the game: %s",
	"review_err_unchecked":     "the corrections were written but not checked: %v",
	"review_err_reverted":      "the post-translation check reverted part of %s",
	"tui_foot_path":            "  type or paste the path · enter open · esc cancel",
	"tui_foot_open":            "  ↑↓ move · enter choose · q quit",
	"tui_foot_config":          "  ↑↓ field · ←→ change · space toggle · enter translate · esc back",
	"tui_foot_translating":     "  p pause/resume · c cancel · ctrl+c quit",
	"tui_foot_edit":            "  type the translation · enter save · esc cancel",
	"tui_foot_review":          "  ↑↓ segment · tab filter · e edit · b lock · esc/enter back to result",
	"tui_foot_result":          "  r review · v check · n another game · q quit",
	"tui_job_stopping":         "Stopping… ctrl+c again leaves now and may leave the game half written.",
	"tui_check_ok":             "Check finished: 0 errors (%d warning(s)).",
	"tui_check_err":            "Check found %d error(s): %s",
	"tui_check_running":        "Checking the game in the browser…",
	"tui_check_stopping":       "Stopping the check and putting the game files back…",
	"tui_check_healed":         "Auto-fix applied to %d file(s); 0 errors.",
	"tui_check_kept":           "Auto-fix applied to %d file(s) before the check stopped",
	"tui_foot_default":         "  q quit",
	"tui_err_deepl_key":        "DeepL has no key: set DEEPL_API_KEY or fill in the key in Configure",
	"tui_err_memory_path":      "could not resolve the memory database: %v",
	"tui_err_memory_open":      "could not open the memory database %s: %v",
	"tui_run_canceled":         "Translation canceled: nothing was written to the game.",
	"tui_run_rate_limited":     "The provider rate-limited the requests (HTTP 429): enable proxies or use a VPN and run again.",
	"tui_run_proxies_limited":  "The provider rate-limited the requests (HTTP 429) even with the proxies: wait a while or use a VPN and run again.",
	"tui_run_auth":             "The provider rejected the API key (HTTP 401/403).",
	"tui_run_failing":          "The provider keeps failing: check the service or the model (Ollama).",
	"gui_detecting":            "Looking for a game…",
	"gui_open_sub":             "Choose the game folder or a CSV/JSON file.",
	"gui_path_placeholder":     "Path to the folder or file",
	"gui_open_path":            "Open",
	"gui_open_fail":            "Could not open %s: %s",
	"gui_back":                 "Back",
	"gui_canceling":            "Canceling…",
	"gui_cancel_no":            "Keep translating",
	"gui_cancel_yes":           "Cancel translation",
	"gui_cancel_note":          "What was already translated stays in memory.",
	"gui_result_counts":        "%d complete · %d partial · %d with errors",
	"gui_open_backup":          "Open backup",
	"gui_status_waiting":       "queued",
	"gui_status_process":       "processing",
	"gui_status_cached":        "from memory",
	"gui_status_success":       "done",
	"gui_status_partial":       "partial",
	"gui_status_error":         "error",
	"gui_status_ignore":        "skipped",
	"gui_theme_dark":           "Use the dark theme",
	"gui_theme_light":          "Use the light theme",
	"gui_row_engine":           "Engine",
	"gui_row_data":             "Data",
	"gui_row_language":         "Probable language",
	"gui_row_game":             "Game folder",
	"gui_progress":             "%d of %d texts · %d of %d files",
	"gui_legend_memory":        "%d from memory",
	"gui_legend_new":           "%d translated now",
	"gui_legend_left":          "%d queued",
	"gui_total_complete":       "complete",
	"gui_total_partial":        "partial",
	"gui_total_error":          "with errors",
	"gui_total_new":            "new texts",
	"gui_partial_note":         "Some texts were not fully translated. You can fix them in the review.",
}
