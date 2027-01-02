package validator

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
)

var xtokRE = regexp.MustCompile(`__XTOK_[A-Za-z0-9_]+__`)

// ValidateStatic executa apenas a validação estática (Camada B) sobre gameDir.
func ValidateStatic(ctx context.Context, gameDir, originalDir string) (*Report, error) {
	rep, _, err := validateStaticInternal(ctx, gameDir, originalDir)
	return rep, err
}

func validateStaticInternal(ctx context.Context, gameDir, originalDir string) (*Report, string, error) {
	det, err := detector.Detect(gameDir)
	if err != nil {
		return nil, "", err
	}

	resolvedOrig := resolveOriginalDir(gameDir, originalDir)
	report := &Report{
		GamePath:      gameDir,
		OriginalDir:   resolvedOrig,
		Engine:        string(det.Engine),
		StaticChecked: true,
	}

	webRoot := findWebRoot(gameDir)
	if webRoot == "" {
		validateGenericJSONDir(ctx, det.DataDir, report)
		return report, "", nil
	}

	orig := newOriginals(gameDir, resolvedOrig)

	assets := NewAssetIndex(webRoot)
	validateRPGDataDir(ctx, webRoot, orig, report)
	validateRPGCSVFiles(ctx, webRoot, report)
	validateRPGXLSXFiles(ctx, webRoot, report)
	validatePluginsJS(webRoot, orig, assets, report)
	return report, webRoot, nil
}

// originals acha o original de cada arquivo da raiz web do jogo.
type originals struct {
	webRoot   string // raiz web do backup; "" sem backup
	backupDir string
	gameDir   string
	webDir    string // raiz web, relativa a gameDir
	files     map[string]metadata.File
}

func newOriginals(gameDir, backupDir string) originals {
	if backupDir == "" {
		return originals{}
	}
	o := originals{webRoot: findWebRoot(backupDir), backupDir: backupDir, gameDir: gameDir}
	webDir, err := filepath.Rel(gameDir, findWebRoot(gameDir))
	if meta := metadata.Load(gameDir); meta != nil && err == nil {
		o.webDir, o.files = filepath.ToSlash(webDir), meta.Files
	}
	return o
}

// path devolve de que arquivo saiu rel, que é relativo à raiz web. O jogo pode ter sido
// atualizado depois do backup, e comparado com a versão antiga o novo pareceria quebrado.
func (o originals) path(rel string) string {
	inGame := path.Join(o.webDir, rel)
	if entry, ok := o.files[inGame]; ok {
		current := filepath.Join(o.gameDir, filepath.FromSlash(inGame))
		if entry.Status == metadata.StatusUnchanged && metadata.SHA256File(current) == entry.TranslatedSHA256 {
			return current
		}
		if original := metadata.OriginalPath(o.backupDir, inGame, entry); original != "" {
			return original
		}
	}
	return filepath.Join(o.webRoot, filepath.FromSlash(rel))
}

func resolveOriginalDir(gameDir, explicit string) string {
	if explicit != "" {
		if info, err := os.Stat(explicit); err == nil && info.IsDir() {
			return explicit
		}
		return ""
	}
	if meta := metadata.Load(gameDir); meta != nil {
		if resolved := metadata.ResolveOriginalDir(gameDir, meta); resolved != "" {
			if info, err := os.Stat(resolved); err == nil && info.IsDir() {
				return resolved
			}
		}
	}
	return ""
}

func findWebRoot(dir string) string {
	for _, cand := range []string{dir, filepath.Join(dir, "www")} {
		dataDir := filepath.Join(cand, "data")
		jsDir := filepath.Join(cand, "js")
		if isDirectory(dataDir) && isDirectory(jsDir) {
			return cand
		}
	}
	return ""
}

func isDirectory(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func validateGenericJSONDir(ctx context.Context, dir string, report *Report) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".json") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		var v any
		if err := json.Unmarshal(jsonedit.StripBOM(data), &v); err != nil {
			report.Add(Issue{
				Severity: SeverityError,
				Category: CategoryJSON,
				File:     e.Name(),
				Message:  fmt.Sprintf("JSON inválido: %v", err),
			})
		}
		if xtokRE.Match(data) {
			report.Add(Issue{
				Severity: SeverityError,
				Category: CategoryPlaceholder,
				File:     e.Name(),
				Message:  "placeholder __XTOK_ residual encontrado no arquivo",
			})
		}
	}
}

func parseNestedJSON(s string) (any, bool) {
	t := strings.TrimSpace(s)
	if !(strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}")) && !(strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]")) {
		return nil, false
	}
	var sub any
	if json.Unmarshal([]byte(t), &sub) != nil {
		return nil, false
	}
	switch sub.(type) {
	case map[string]any, []any:
		return sub, true
	}
	return nil, false
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ni, errI := strconv.Atoi(keys[i])
		nj, errJ := strconv.Atoi(keys[j])
		if errI == nil && errJ == nil {
			return ni < nj
		}
		return keys[i] < keys[j]
	})
	return keys
}

// parseExternMessageCSV replica exatamente a lógica de CsvImportor.parseFromCSV do ExternMessage.js
// para detectar quebras antes de o jogo ser aberto.
func parseExternMessageCSV(text string) [][]string {
	var result [][]string
	var currentLine []string
	begin := 0
	pushToken := func(index int) {
		if begin >= len(text) {
			currentLine = append(currentLine, "")
			begin = index + 1
			return
		}
		var tok string
		if text[begin] == '"' && index-begin >= 2 {
			tok = text[begin+1 : index-1]
		} else {
			tok = text[begin:index]
		}
		currentLine = append(currentLine, tok)
		begin = index + 1
	}
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case ',':
			pushToken(i)
		case '"':
			j := i + 1
			for j < len(text) {
				idx := strings.IndexByte(text[j:], '"')
				if idx < 0 {
					j = len(text) - 1
					break
				}
				pos := j + idx
				if pos > 0 && text[pos-1] == '\\' {
					j = pos + 1
					continue
				}
				j = pos
				break
			}
			i = j
		case '\n':
			pushToken(i)
			result = append(result, currentLine)
			currentLine = nil
		}
	}
	if begin < len(text) || len(currentLine) > 0 {
		pushToken(len(text))
		result = append(result, currentLine)
	}
	return result
}
