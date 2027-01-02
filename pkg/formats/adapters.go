package formats

import (
	"path/filepath"

	csvx "github.com/BGLuis/slime-rpg/pkg/extractor/csv"
	"github.com/BGLuis/slime-rpg/pkg/extractor/genericjson"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/hakubox"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/hendrix"
	rpgjson "github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/json"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rvdata"
	"github.com/BGLuis/slime-rpg/pkg/extractor/unity"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

type rpgMaker struct{ x *rpgjson.MVExtractor }

func (rpgMaker) Name() string              { return "rpgmaker" }
func (rpgMaker) Extensions() []string      { return []string{"json", "js", "csv", "xlsx", "html"} }
func (f rpgMaker) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f rpgMaker) Extract(rel string, data []byte, _, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data)
}
func (f rpgMaker) Inject(rel string, data []byte, segs []*model.Segment, _, _ string) ([]byte, error) {
	return f.x.Inject(rel, data, segs)
}
func (rpgMaker) Masker() *masking.Masker { return masking.NewMaskerWith(rpgtext.MaskMatchers()...) }

type hakuboxFormat struct{ x *hakubox.Extractor }

func (hakuboxFormat) Name() string              { return "rpgmaker" }
func (hakuboxFormat) Extensions() []string      { return []string{"json", "js"} }
func (f hakuboxFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f hakuboxFormat) Extract(rel string, data []byte, _, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data)
}
func (f hakuboxFormat) Inject(rel string, data []byte, segs []*model.Segment, _, _ string) ([]byte, error) {
	return f.x.Inject(rel, data, segs)
}
func (f hakuboxFormat) Rewrite(rel string, data []byte) ([]byte, bool, error) {
	return f.x.Rewrite(rel, data)
}
func (hakuboxFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(hakubox.MaskMatchers()...)
}

type hendrixFormat struct{ x *hendrix.Extractor }

func (hendrixFormat) Name() string              { return "rpgmaker" }
func (hendrixFormat) Extensions() []string      { return []string{"csv", "js"} }
func (f hendrixFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f hendrixFormat) Extract(rel string, data []byte, _, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data)
}
func (f hendrixFormat) Inject(rel string, data []byte, segs []*model.Segment, _, _ string) ([]byte, error) {
	return f.x.Inject(rel, data, segs)
}
func (f hendrixFormat) Rewrite(rel string, data []byte) ([]byte, bool, error) {
	return f.x.Rewrite(rel, data)
}
func (hendrixFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(hendrix.MaskMatchers()...)
}

type rvData struct{ x *rvdata.Extractor }

func (rvData) Name() string              { return "rpgmaker" }
func (rvData) Extensions() []string      { return []string{"rvdata2", "rvdata", "rxdata"} }
func (f rvData) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f rvData) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f rvData) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (rvData) Masker() *masking.Masker { return masking.NewMaskerWith(rpgtext.MaskMatchers()...) }

type wolf struct{ x *wolfrpg.Extractor }

func (wolf) Name() string              { return "wolfrpg" }
func (wolf) Extensions() []string      { return []string{"mps", "dat", "txt"} }
func (f wolf) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f wolf) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f wolf) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (f wolf) Rewrite(rel string, data []byte) ([]byte, bool, error) { return f.x.Rewrite(rel, data) }
func (wolf) Masker() *masking.Masker                                 { return masking.NewMaskerWith(wolfrpg.MaskMatchers()...) }

// WolfOptions devolve o extrator WOLF RPG para configurar PreserveTitle, TargetFont
// e RepackMode; nil para os outros formatos.
func WolfOptions(f Format) *wolfrpg.Extractor {
	if w, ok := f.(wolf); ok {
		return w.x
	}
	return nil
}

type csvFormat struct{ x *csvx.CSVExtractor }

func (csvFormat) Name() string              { return "csv" }
func (csvFormat) Extensions() []string      { return []string{"csv"} }
func (f csvFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }

// Extract ignora arquivos de outro idioma num conjunto en.csv/es.csv/pt.csv.
func (f csvFormat) Extract(rel string, data []byte, src, tgt string) ([]*model.Segment, error) {
	if !csvx.IsTranslatableFile(filepath.Base(rel), src) {
		return nil, nil
	}
	return f.x.Extract(rel, data, src, tgt)
}
func (f csvFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (csvFormat) Masker() *masking.Masker { return masking.NewMasker(csvx.MaskPatterns()) }

type jsonFormat struct{ x *genericjson.JSONExtractor }

func (jsonFormat) Name() string              { return "json" }
func (jsonFormat) Extensions() []string      { return []string{"json"} }
func (f jsonFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f jsonFormat) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f jsonFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (jsonFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(genericjson.MaskMatchers()...)
}

type antoolkitFormat struct{ x *unity.Extractor }

func (antoolkitFormat) Name() string              { return "antoolkit" }
func (antoolkitFormat) Extensions() []string      { return []string{"tjson"} }
func (f antoolkitFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f antoolkitFormat) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f antoolkitFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (antoolkitFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(unity.MaskMatchers()...)
}

type unityLocFormat struct{ x *unity.LocalizationExtractor }

func (unityLocFormat) Name() string              { return "unityloc" }
func (unityLocFormat) Extensions() []string      { return []string{"bundle"} }
func (f unityLocFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f unityLocFormat) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f unityLocFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (unityLocFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(unity.LocalizationMaskMatchers()...)
}

// unityAssetsFormat lê os textos de um jogo Unity já varrido. Quem abre o jogo é o
// plano, que conhece a pasta: antes disso o formato não reconhece arquivo nenhum.
type unityAssetsFormat struct {
	opts  unity.GameOptions
	game  *unity.Game
	files map[string]bool
}

func (*unityAssetsFormat) Name() string              { return "unityassets" }
func (*unityAssetsFormat) Extensions() []string      { return []string{"assets", "unity3d", "bundle"} }
func (f *unityAssetsFormat) Handles(rel string) bool { return f.files[rel] }
func (f *unityAssetsFormat) Extract(rel string, data []byte, _, _ string) ([]*model.Segment, error) {
	return f.game.Extract(rel, data)
}
func (f *unityAssetsFormat) Inject(rel string, data []byte, segs []*model.Segment, _, _ string) ([]byte, error) {
	return f.game.Inject(rel, data, segs)
}
func (*unityAssetsFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(unity.LocalizationMaskMatchers()...)
}

type playMakerFormat struct{ x *unity.PlayMakerExtractor }

func (playMakerFormat) Name() string              { return "playmaker" }
func (playMakerFormat) Extensions() []string      { return []string{"unity3d"} }
func (f playMakerFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f playMakerFormat) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f playMakerFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (playMakerFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(unity.LocalizationMaskMatchers()...)
}

type godotFormat struct{ x *godot.Extractor }

func (godotFormat) Name() string              { return "godot" }
func (godotFormat) Extensions() []string      { return []string{"json"} }
func (f godotFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f godotFormat) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f godotFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (f godotFormat) Accepts(source, target string) bool { return f.x.Accepts(source, target) }
func (f godotFormat) KeyTaken(data []byte, segs []*model.Segment, source, target string) bool {
	return f.x.KeyTaken(data, segs, source, target)
}
func (godotFormat) Masker() *masking.Masker { return masking.NewMaskerWith(godot.MaskMatchers()...) }
