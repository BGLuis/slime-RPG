// Package formats une os extratores sob um contrato único e decide, a partir da
// detecção do jogo, quais arquivos cada um processa.
package formats

import (
	"os"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	csvx "github.com/BGLuis/slime-rpg/pkg/extractor/csv"
	"github.com/BGLuis/slime-rpg/pkg/extractor/genericjson"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot"
	rpgjson "github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/json"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rvdata"
	"github.com/BGLuis/slime-rpg/pkg/extractor/unity"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

var (
	// ErrUnsupported indica que a detecção não encontrou um formato traduzível.
	ErrUnsupported = i18n.NewError("err_unsupported")
)

// Format é o contrato comum dos extratores. rel é o caminho relativo à raiz do
// job, com '/'.
type Format interface {
	// Name é o nome do extrator gravado no metadado (o mesmo da versão Python).
	Name() string
	Extensions() []string
	Handles(rel string) bool
	Extract(rel string, data []byte, srcLang, tgtLang string) ([]*model.Segment, error)
	Inject(rel string, data []byte, segments []*model.Segment, srcLang, tgtLang string) ([]byte, error)
	// Masker devolve o mascarador dos trechos protegidos do formato.
	Masker() *masking.Masker
}

// File é um arquivo do job.
type File struct {
	Rel    string // relativo à raiz, com '/'
	Format Format
	// Read, quando definido, lê o conteúdo de um arquivo que só existe dentro de
	// um contêiner (ex.: .wolf) e não na pasta do jogo.
	Read func() ([]byte, error)
	// Updated indica que o contêiner do arquivo mudou desde a última tradução: vale o
	// que está nele, e não a cópia solta.
	Updated bool
	// Unread, quando definido, devolve as classes do jogo que o último Read não
	// conseguiu ler.
	Unread func() []string
}

// Rewriter é implementado pelos formatos que alteram arquivos mesmo sem
// segmentos traduzíveis (ex.: a fonte do Game.dat do WOLF RPG).
type Rewriter interface {
	Rewrite(rel string, data []byte) (out []byte, changed bool, err error)
}

// Accepter é implementado pelos formatos cujo Inject descarta, sem erro, uma
// tradução que quebraria o jogo.
type Accepter interface {
	Accepts(source, target string) bool
}

// KeyNamer é implementado pelos formatos que traduzem chaves de objeto. KeyTaken
// indica se traduzir source por target daria a uma chave do arquivo o nome de outra do
// mesmo objeto, dados os segmentos dele: o Inject deixa essas chaves no original.
type KeyNamer interface {
	KeyTaken(data []byte, segs []*model.Segment, source, target string) bool
}

// EngineFor devolve a engine que representa o extrator forçado (-e). O RPG Maker
// mantém a variante já detectada quando há uma; senão assume MV/MZ.
func EngineFor(name string, detected detector.GameEngine) (detector.GameEngine, bool) {
	canonical, _ := ExtensionsFor(name)
	switch canonical {
	case "rpgmaker":
		switch detected {
		case detector.EngineRPGMakerMV, detector.EngineRPGMakerMZ, detector.EngineRPGMakerVXAce, detector.EngineRPGMakerXP:
			return detected, true
		}
		return detector.EngineRPGMakerMV, true
	case "wolfrpg":
		return detector.EngineWolfRPG, true
	case "antoolkit":
		return detector.EngineUnityANToolkit, true
	case "unityloc":
		return detector.EngineUnityLocalization, true
	case "playmaker":
		return detector.EngineUnityPlayMaker, true
	case "unityassets":
		return detector.EngineUnityAssets, true
	case "godot":
		return detector.EngineGodot, true
	case "csv":
		return detector.EngineCSV, true
	case "json":
		return detector.EngineJSON, true
	}
	return detector.EngineUnknown, false
}

// ForceExtractor devolve uma cópia da detecção com o extrator imposto. Numa pasta,
// a varredura passa a cobrir a pasta inteira quando a engine detectada era outra.
func ForceExtractor(det *detector.DetectionResult, name string) (*detector.DetectionResult, error) {
	engine, ok := EngineFor(name, det.Engine)
	if !ok {
		return nil, i18n.NewError("err_unknown_extractor", name)
	}
	forced := *det
	if engine != det.Engine {
		if info, err := os.Stat(det.GamePath); err == nil && info.IsDir() {
			forced.DataDir = det.GamePath
		}
		forced.Engine = engine
	}
	return &forced, nil
}

// ForEngine devolve o formato da engine detectada, já configurado com opts.
func ForEngine(engine detector.GameEngine, opts map[string]string) Format {
	switch engine {
	case detector.EngineRPGMakerMV, detector.EngineRPGMakerMZ:
		return rpgMaker{x: rpgjson.NewMVExtractor()}
	case detector.EngineRPGMakerVXAce, detector.EngineRPGMakerXP:
		return rvData{x: rvdata.NewExtractor()}
	case detector.EngineWolfRPG:
		x := wolfrpg.NewExtractor()
		x.PreserveTitle = true
		x.ApplyOptions(wolfOptions(opts))
		return wolf{x: x}
	case detector.EngineUnityANToolkit:
		return antoolkitFormat{x: unity.NewExtractor()}
	case detector.EngineUnityLocalization:
		return unityLocFormat{x: unity.NewLocalizationExtractor()}
	case detector.EngineUnityPlayMaker:
		return playMakerFormat{x: unity.NewPlayMakerExtractor()}
	case detector.EngineUnityAssets:
		return &unityAssetsFormat{opts: unity.GameOptions{
			Include: splitList(opts[OptUnityInclude]),
			Exclude: splitList(opts[OptUnityExclude]),
		}}
	case detector.EngineGodot:
		return godotFormat{x: godot.NewExtractor(splitList(opts[OptJSONKeys]))}
	case detector.EngineCSV:
		x := csvx.NewCSVExtractor()
		x.Columns = splitList(opts[OptCSVColumns])
		if d, ok := parseDelimiter(opts[OptCSVDelimiter]); ok {
			x.Delimiter = d
		}
		return csvFormat{x: x}
	case detector.EngineJSON:
		x := genericjson.NewJSONExtractor()
		if keys := splitList(opts[OptJSONKeys]); len(keys) > 0 {
			x.SetKeys(keys)
		}
		return jsonFormat{x: x}
	}
	return nil
}

// ExtensionsFor devolve o nome canônico e as extensões de um extrator da versão
// Python (files_types), usados ao adotar uma tradução legada.
func ExtensionsFor(name string) (string, []string) {
	switch strings.ToLower(strings.NewReplacer(" ", "", "_", "", "-", "").Replace(name)) {
	case "rpgmaker":
		return "rpgmaker", []string{"json", "rvdata2", "js"}
	case "wolfrpg", "wolf":
		return "wolfrpg", []string{"mps", "dat", "project", "txt"}
	case "antoolkit", "unity", "unityantoolkit":
		return "antoolkit", []string{"tjson"}
	case "unityloc", "unitylocalization":
		return "unityloc", []string{"bundle"}
	case "playmaker", "unityplaymaker":
		return "playmaker", []string{"unity3d"}
	case "unityassets":
		return "unityassets", []string{"assets", "unity3d", "bundle"}
	case "godot":
		return "godot", []string{"json"}
	case "csv":
		return "csv", []string{"csv"}
	case "json":
		return "json", []string{"json"}
	}
	return "", nil
}
