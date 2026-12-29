package detector

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/godot"
	"github.com/BGLuis/slime-rpg/pkg/extractor/unity"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg"
)

// engineDetectors é percorrida em ordem e a primeira que reconhece a pasta
// vence. A ordem importa porque uma pasta pode servir a mais de uma engine:
// WOLF RPG e RPG Maker VX Ace/XP usam a mesma pasta Data, os três formatos da
// Unity usam a mesma pasta *_Data, e jogos de qualquer engine podem ter .csv ou
// .json soltos na raiz. Por isso CSV e JSON, os sinais mais genéricos, ficam no
// fim. Trocar a ordem muda a engine detectada nessas pastas.
//
// Cada função recebe uma cópia do resultado com o que não depende da engine já
// preenchido e devolve nil quando não reconhece a pasta.
var engineDetectors = []func(DetectionResult) *DetectionResult{
	detectRPGMakerMVMZ,
	detectWolfRPG,
	detectRPGMakerVXAceXP,
	detectUnityANToolkit,
	detectUnityLocalization,
	detectUnityPlayMaker,
	detectUnityAssets,
	detectGodot,
	detectCSV,
	detectJSON,
}

// detectDirectFile reconhece um arquivo avulso pela extensão e devolve nil
// quando ela não basta para identificar o formato.
func detectDirectFile(path, gameName string) *DetectionResult {
	res := &DetectionResult{
		GamePath:  path,
		GameName:  gameName,
		DataDir:   filepath.Dir(path),
		FileCount: 1,
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		res.Engine = EngineCSV
		res.ProbableLang, res.LangDetectionConfidence = sampleCSVLanguage([]textFile{looseFile(res.DataDir, filepath.Base(path))})
		res.Description = "Planilha de localização CSV"
	case ".json":
		res.Engine = EngineJSON
		res.ProbableLang, res.LangDetectionConfidence = sampleJSONLanguage([]textFile{looseFile(res.DataDir, filepath.Base(path))})
		res.Description = "Arquivo de textos JSON"
	case ".mps":
		res.Engine = EngineWolfRPG
		res.ProbableLang, res.LangDetectionConfidence = sampleLanguage(
			[]textFile{looseFile(res.DataDir, filepath.Base(path))}, wolfTexts(wolfrpg.NewExtractor()), "ja")
		res.Description = "Mapa binário do WOLF RPG"
	case ".rvdata2":
		res.Engine = EngineRPGMakerVXAce
		res.ProbableLang, res.LangDetectionConfidence = sampleRVDataLanguage([]textFile{looseFile(res.DataDir, filepath.Base(path))})
		res.Description = "Arquivo binário RPG Maker VX Ace"
	case ".tjson":
		res.Engine = EngineUnityANToolkit
		res.ProbableLang = "en"
		res.Description = "Arquivo de localização Unity (ANToolkit)"
	case ".bundle":
		data, err := os.ReadFile(path)
		if err != nil || !unity.IsLocalizationBundle(data) {
			return nil
		}
		res.Engine = EngineUnityLocalization
		res.ProbableLang = unity.ProbableLangForBundle(path)
		res.LangDetectionConfidence = 95
		res.Description = "Bundle de localização Unity (StringTable)"
	default:
		return nil
	}
	return res
}

func detectRPGMakerMVMZ(res DetectionResult) *DetectionResult {
	candidates := []string{
		filepath.Join(res.GamePath, "www", "data"),
		filepath.Join(res.GamePath, "data"),
		res.GamePath,
	}
	for _, dir := range candidates {
		if hasFile(dir, "System.json") {
			res.DataDir = dir
			if hasFile(filepath.Join(res.GamePath, "js"), "rmmz_core.js") || hasFile(res.GamePath, "package.json") {
				res.Engine = EngineRPGMakerMZ
			} else {
				res.Engine = EngineRPGMakerMV
			}
			res.FileCount = countFiles(dir, ".json")
			res.ProbableLang, res.LangDetectionConfidence = sampleRPGMakerLanguage(dir)
			res.Description = string(res.Engine) + " · dados em " + filepath.Base(dir)
			return &res
		}
	}
	return nil
}

func detectWolfRPG(res DetectionResult) *DetectionResult {
	candidates := []string{
		filepath.Join(res.GamePath, "Data", "MapData"),
		filepath.Join(res.GamePath, "Data", "BasicData"),
		filepath.Join(res.GamePath, "Data"),
		res.GamePath,
	}
	for _, dir := range candidates {
		if hasFile(dir, "CommonEvent.dat") || hasFile(dir, "DataBase.dat") || countFiles(dir, ".mps") > 0 || countFiles(dir, ".wolf") > 0 {
			res.DataDir = dir
			res.Engine = EngineWolfRPG
			res.FileCount = countFiles(dir, ".mps") + countFiles(dir, ".dat") + countFiles(dir, ".wolf")
			res.ProbableLang, res.LangDetectionConfidence = sampleWolfLanguage(res.GamePath, dir)
			res.Description = "WOLF RPG · dados em " + filepath.Base(dir)
			return &res
		}
	}
	return nil
}

// detectRPGMakerVXAceXP cobre as duas engines juntas porque a pasta decide antes
// da engine: .rxdata em Data vence .rvdata2 na raiz.
func detectRPGMakerVXAceXP(res DetectionResult) *DetectionResult {
	candidates := []string{
		filepath.Join(res.GamePath, "Data"),
		res.GamePath,
	}
	for _, dir := range candidates {
		if countFiles(dir, ".rvdata2") > 0 {
			res.DataDir = dir
			res.Engine = EngineRPGMakerVXAce
			res.FileCount = countFiles(dir, ".rvdata2")
			res.ProbableLang, res.LangDetectionConfidence = sampleRVDataLanguage(looseFiles(dir, ".rvdata2"))
			res.Description = "RPG Maker VX Ace · dados em " + filepath.Base(dir)
			return &res
		}
		if countFiles(dir, ".rxdata") > 0 {
			res.DataDir = dir
			res.Engine = EngineRPGMakerXP
			res.FileCount = countFiles(dir, ".rxdata")
			res.ProbableLang, res.LangDetectionConfidence = sampleRVDataLanguage(looseFiles(dir, ".rxdata"))
			res.Description = "RPG Maker XP · dados em " + filepath.Base(dir)
			return &res
		}
	}
	return nil
}

// detectUnityANToolkit reconhece jogos com ANToolkit.Localization.
func detectUnityANToolkit(res DetectionResult) *DetectionResult {
	unityDataDir, ok := unity.IsANToolkitGame(res.GamePath)
	if !ok {
		return nil
	}
	res.DataDir = unityDataDir
	res.Engine = EngineUnityANToolkit
	res.FileCount = 1
	res.ProbableLang = "en"
	res.LangDetectionConfidence = 95
	res.Description = "Unity (ANToolkit) · dados em " + filepath.Base(unityDataDir)
	return &res
}

// detectUnityLocalization reconhece jogos com StringTable do Unity.Localization.
func detectUnityLocalization(res DetectionResult) *DetectionResult {
	unityDataDir, bundles, ok := unity.IsLocalizationGame(res.GamePath)
	if !ok {
		return nil
	}
	chosen, err := unity.SelectLocalizationBundle(bundles, "", "")
	if err != nil {
		chosen = bundles[0]
	}
	res.DataDir = unityDataDir
	res.Engine = EngineUnityLocalization
	res.FileCount = 1
	res.ProbableLang = unity.ProbableLangForBundle(chosen)
	res.LangDetectionConfidence = 95
	res.Description = "Unity (Localization) · dados em " + filepath.Base(unityDataDir)
	return &res
}

// detectUnityPlayMaker reconhece jogos com os textos em listas do PlayMaker. Muitos
// jogos usam o PlayMaker sem guardar textos nele, e por isso o arquivo é lido.
func detectUnityPlayMaker(res DetectionResult) *DetectionResult {
	dataFile, ok := unity.IsPlayMakerGame(res.GamePath)
	if !ok {
		return nil
	}
	data, err := os.ReadFile(dataFile)
	if err != nil {
		return nil
	}
	lang, ok := unity.PlayMakerSourceLang(data)
	if !ok {
		return nil
	}
	res.DataDir = filepath.Dir(dataFile)
	res.Engine = EngineUnityPlayMaker
	res.FileCount = 1
	res.ProbableLang = lang
	res.LangDetectionConfidence = 95
	res.Description = "Unity (PlayMaker) · dados em " + filepath.Base(res.DataDir)
	return &res
}

// detectUnityAssets reconhece os demais jogos Unity com textos legíveis: em campos de
// componentes, em tabelas do I2 Localization ou em TextAssets. Só o conteúdo diz se há
// o que traduzir, e por isso o jogo é varrido.
func detectUnityAssets(res DetectionResult) *DetectionResult {
	dataDir, ok := unity.FindGameData(res.GamePath)
	if !ok {
		return nil
	}
	g, err := unity.OpenGame(dataDir, unity.GameOptions{})
	if err != nil || len(g.Files()) == 0 {
		return nil
	}
	res.DataDir = dataDir
	res.Engine = EngineUnityAssets
	res.FileCount = len(g.Files())
	res.ProbableLang = g.Lang()
	res.LangDetectionConfidence = 80
	res.Description = "Unity · dados em " + filepath.Base(dataDir)
	return &res
}

// detectGodot reconhece jogos Godot 4 (.pck ao lado do executável).
func detectGodot(res DetectionResult) *DetectionResult {
	packs := godot.FindPacks(res.GamePath)
	if len(packs) == 0 {
		return nil
	}
	res.Engine = EngineGodot
	res.FileCount = len(packs)
	res.ProbableLang, res.LangDetectionConfidence = "en", 50
	if sample := godot.SampleText(res.GamePath, 64<<10); sample != "" {
		res.ProbableLang, res.LangDetectionConfidence = languageOf(sample)
	}
	res.Description = "Godot · " + filepath.Base(packs[0])
	return &res
}

func detectCSV(res DetectionResult) *DetectionResult {
	csvCount := countFiles(res.GamePath, ".csv")
	if csvCount == 0 {
		return nil
	}
	res.Engine = EngineCSV
	res.FileCount = csvCount
	res.ProbableLang, res.LangDetectionConfidence = sampleCSVLanguage(looseFiles(res.GamePath, ".csv"))
	res.Description = "Diretório de planilhas CSV"
	return &res
}

func detectJSON(res DetectionResult) *DetectionResult {
	jsonCount := countFiles(res.GamePath, ".json")
	if jsonCount == 0 {
		return nil
	}
	res.Engine = EngineJSON
	res.FileCount = jsonCount
	res.ProbableLang, res.LangDetectionConfidence = sampleJSONLanguage(looseFiles(res.GamePath, ".json"))
	res.Description = "Diretório de arquivos JSON"
	return &res
}
