package detector

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	rpgmaker "github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/json"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
)

var (
	ErrDangerousPath = i18n.NewError("err_dangerous_path")
	ErrPathNotFound  = i18n.NewError("err_path_not_found")
)

// GameEngine representa a engine ou formato estruturado identificado no jogo.
type GameEngine string

const (
	EngineRPGMakerMZ        GameEngine = "RPG Maker MZ"
	EngineRPGMakerMV        GameEngine = "RPG Maker MV"
	EngineRPGMakerVXAce     GameEngine = "RPG Maker VX Ace"
	EngineRPGMakerXP        GameEngine = "RPG Maker XP"
	EngineWolfRPG           GameEngine = "WOLF RPG"
	EngineUnityANToolkit    GameEngine = "Unity (ANToolkit)"
	EngineUnityLocalization GameEngine = "Unity (Localization)"
	EngineUnityPlayMaker    GameEngine = "Unity (PlayMaker)"
	EngineUnityAssets       GameEngine = "Unity (assets)"
	EngineGodot             GameEngine = "Godot"
	EngineCSV               GameEngine = "CSV"
	EngineJSON              GameEngine = "JSON"
	EngineUnknown           GameEngine = "Desconhecido"
)

// MetaRecord reflete o arquivo .slime/meta.json criado após cada tradução.
type MetaRecord struct {
	GameName       string   `json:"game_name"`
	Engine         string   `json:"engine"`
	SourceLang     string   `json:"source_lang"`
	TargetLang     string   `json:"target_lang"`
	LastTranslated string   `json:"last_translated"`
	FilesCount     int      `json:"files_count"`
	FilesChanged   []string `json:"files_changed,omitempty"`
}

// DetectionResult consolida as informações da Etapa 1 e Detecção.
type DetectionResult struct {
	GamePath                string      `json:"game_path"`
	GameName                string      `json:"game_name"`
	DataDir                 string      `json:"data_dir"`
	Engine                  GameEngine  `json:"engine"`
	ProbableLang            string      `json:"probable_lang"`
	LangDetectionConfidence int         `json:"lang_confidence"`
	HasPreviousTranslation  bool        `json:"has_previous_translation"`
	PreviousMeta            *MetaRecord `json:"previous_meta,omitempty"`
	FileCount               int         `json:"file_count"`
	Description             string      `json:"description"`
}

// Detect inspeciona a pasta ou arquivo indicado e descobre engine, dataDir e idioma provável.
func Detect(targetPath string) (*DetectionResult, error) {
	cleanPath := filepath.Clean(targetPath)
	info, err := os.Stat(cleanPath)
	if err != nil {
		return nil, ErrPathNotFound
	}

	// Bloqueia diretórios perigosos ou lixeiras
	if isRestrictedPath(cleanPath) {
		return nil, ErrDangerousPath
	}

	gameName := deriveGameName(cleanPath)

	// 1. Arquivo direto
	if !info.IsDir() {
		if res := detectDirectFile(cleanPath, gameName); res != nil {
			return res, nil
		}
	}

	// 2. Diretório: inspeciona candidatos a pastas de dados
	res := &DetectionResult{
		GamePath: cleanPath,
		GameName: gameName,
		DataDir:  cleanPath,
		Engine:   EngineUnknown,
	}

	// Verifica se há tradução anterior em .slime/meta.json
	metaFile := filepath.Join(cleanPath, ".slime", "meta.json")
	if metaBytes, err := os.ReadFile(metaFile); err == nil {
		var meta MetaRecord
		if json.Unmarshal(metaBytes, &meta) == nil {
			res.HasPreviousTranslation = true
			res.PreviousMeta = &meta
			if meta.GameName != "" {
				res.GameName = meta.GameName
			}
		}
	}

	for _, detect := range engineDetectors {
		if found := detect(*res); found != nil {
			return found, nil
		}
	}

	return res, nil
}

// deriveGameName usa o nome da pasta do jogo. Quando o caminho aponta para a
// pasta de dados (Jogo/www/data, Jogo/data, Jogo/www), sobe até a pasta do jogo
// em vez de gravar "data" ou "www" como nome na memória e no meta.json.
func deriveGameName(cleanPath string) string {
	dir := cleanPath
	if abs, err := filepath.Abs(cleanPath); err == nil {
		dir = abs
	}
	for {
		base := filepath.Base(dir)
		parent := filepath.Dir(dir)
		lower := strings.ToLower(base)
		if (lower != "data" && lower != "www" && !strings.HasSuffix(lower, "_data")) || parent == dir {
			break
		}
		dir = parent
	}
	name := filepath.Base(dir)
	if name == "." || name == "/" || name == string(filepath.Separator) {
		return "Jogo"
	}
	return name
}

// isRestrictedPath recusa a raiz do sistema, lixeiras (com os marcadores da
// versão Python, mais a lixeira do Windows) e o próprio repositório do Slime.
func isRestrictedPath(path string) bool {
	if path == "/" || path == "\\" || len(path) <= 3 && strings.HasSuffix(path, ":\\") {
		return true
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	lower := strings.ToLower(filepath.ToSlash(abs)) + "/"
	for _, marker := range []string{"/.trash/", "/.trash-", "/.local/share/trash/", "/trash/", "/$recycle.bin/"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return isSlimeRepoRoot(abs)
}

// isSlimeRepoRoot evita "traduzir" o código-fonte do próprio Slime quando ele é
// executado sem argumentos na raiz do repositório.
func isSlimeRepoRoot(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "module github.com/BGLuis/slime-rpg") && hasFile(filepath.Join(dir, "cmd"), "slime")
}

func hasFile(dir, filename string) bool {
	_, err := os.Stat(filepath.Join(dir, filename))
	return err == nil
}

func countFiles(dir, ext string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ext) {
			count++
		}
	}
	return count
}

// Limites, em bytes, da amostra usada para descobrir o idioma.
const (
	maxLanguageSample = 64 << 10
	// Um só arquivo com muito texto sem traduzir não pode decidir pelo jogo inteiro.
	maxLanguageSamplePerFile = maxLanguageSample / 8
	// Jogos com mapas grandes e pouco texto levariam segundos para ser lidos inteiros.
	maxLanguageRead = 8 << 20
)

// sampleRPGMakerLanguage descobre o idioma pelos textos que o extrator traduziria.
// O JSON cru não serve: patches de tradução deixam o idioma original em notas,
// nomes de evento e campos extras que o jogo não mostra.
func sampleRPGMakerLanguage(dir string) (string, int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "en", 50
	}

	extractor := rpgmaker.NewMVExtractor()
	var sample strings.Builder
	read := 0
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".json") || !extractor.CanHandle(e.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		segments, err := extractor.Extract(e.Name(), data)
		if err != nil {
			continue
		}
		read += len(data)
		fileLimit := sample.Len() + maxLanguageSamplePerFile
		for _, s := range segments {
			if sample.Len() >= fileLimit {
				break
			}
			sample.WriteString(rpgtext.StripNestedControlCodes(s.Source()))
			sample.WriteByte('\n')
		}
		if sample.Len() >= maxLanguageSample || (read >= maxLanguageRead && sample.Len() > 0) {
			break
		}
	}

	// Um jogo já traduzido ainda traz textos soltos no idioma original. O peso 3
	// compensa as palavras em alfabeto latino, que usam mais letras.
	han, kana, hangul, latin := countScripts(sample.String())
	if latin > 3*(han+kana+hangul) {
		return "en", 80
	}
	return languageOf(sample.String())
}

func languageOf(sample string) (string, int) {
	han, kana, hangul, _ := countScripts(sample)
	switch {
	case kana >= 3 || (kana > 0 && han+kana >= 5):
		return "ja", 96
	case hangul >= 5:
		return "ko", 96
	case han >= 5:
		return "zh-CN", 92
	default:
		return "en", 80
	}
}

func countScripts(sample string) (han, kana, hangul, latin int) {
	for _, r := range sample {
		switch {
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			kana++
		case unicode.Is(unicode.Hangul, r):
			hangul++
		case unicode.Is(unicode.Han, r):
			han++
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			latin++
		}
	}
	return han, kana, hangul, latin
}
