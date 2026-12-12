package rls

import (
	"bytes"
	"cmp"
	"encoding"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"math"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
)

// exportedAPI is every exported identifier of the package: its constants,
// variables, functions and types, and the fields and methods of its exported
// types. TestExportedAPI compares it with the source.
//
// An identifier that is added here is a promise to autobrr and qui, which pin
// the package, and one that is taken away breaks them. The tags, the lexers,
// the builder and the scanner are no part of it: only a Release, the values
// of its fields, and a Parser to make one with.
var exportedAPI = []string{
	"const App",
	"const Audiobook",
	"const Book",
	"const CodecAVC",
	"const CodecHEVC",
	"const CodecOther",
	"const Comic",
	"const DV",
	"const Education",
	"const EpED",
	"const EpOP",
	"const EpOVA",
	"const EpPV",
	"const EpRegular",
	"const EpSpecial",
	"const Episode",
	"const FlagHybrid",
	"const FlagInternal",
	"const FlagProper",
	"const FlagReRip",
	"const FlagReal",
	"const FlagRemux",
	"const Game",
	"const GroupBracket",
	"const GroupNone",
	"const GroupSource",
	"const GroupSuffix",
	"const GroupWord",
	"const HDR",
	"const HDR10",
	"const HDR10Plus",
	"const HDRPlus",
	"const HLG",
	"const Magazine",
	"const Movie",
	"const Music",
	"const NoSeason",
	"const SDR",
	"const SchemeAbsolute",
	"const SchemeDaily",
	"const SchemeNone",
	"const SchemeSeasoned",
	"const Series",
	"const ShapeDaily",
	"const ShapeEpisode",
	"const ShapeEpisodes",
	"const ShapeNone",
	"const ShapeSeason",
	"const ShapeSeasons",
	"const SourceOther",
	"const SourceWeb",
	"const SourceWebDL",
	"const SourceWebRip",
	"const Unknown",
	"field Collapser.Lower",
	"field Collapser.Remove",
	"field Collapser.Space",
	"field Collapser.Spc",
	"field Collapser.Transformer",
	"field Collapser.Trim",
	"field Ep.First",
	"field Ep.Frac",
	"field Ep.Kind",
	"field Ep.Last",
	"field Ep.Season",
	"field Event.Competition",
	"field Event.Name",
	"field Event.Number",
	"field Event.Part",
	"field Event.Round",
	"field Event.RoundKind",
	"field Event.Season",
	"field Event.Session",
	"field Hint.DayFirst",
	"field Hint.Sports",
	"field Hint.Type",
	"field Numbering.Alt",
	"field Numbering.Batch",
	"field Numbering.Contents",
	"field Numbering.Episodes",
	"field Numbering.Scheme",
	"field Numbering.Seasons",
	"field Numbering.Volume",
	"field Release.Alt",
	"field Release.Arch",
	"field Release.Artist",
	"field Release.Audio",
	"field Release.BitDepth",
	"field Release.Channels",
	"field Release.Codec",
	"field Release.Collection",
	"field Release.Container",
	"field Release.Cut",
	"field Release.Day",
	"field Release.Disc",
	"field Release.DynamicRange",
	"field Release.Edition",
	"field Release.Ext",
	"field Release.Flags",
	"field Release.FrameRate",
	"field Release.Genre",
	"field Release.Group",
	"field Release.GroupLead",
	"field Release.GroupOrigin",
	"field Release.ID",
	"field Release.Language",
	"field Release.Meta",
	"field Release.Month",
	"field Release.Numbering",
	"field Release.Other",
	"field Release.Pass",
	"field Release.Platform",
	"field Release.Region",
	"field Release.Repack",
	"field Release.Req",
	"field Release.Resolution",
	"field Release.Site",
	"field Release.Size",
	"field Release.Source",
	"field Release.Subtitle",
	"field Release.Sum",
	"field Release.Title",
	"field Release.Type",
	"field Release.Version",
	"field Release.Year",
	"field Release.YearEnd",
	"func Compare",
	"func MustClean",
	"func MustNormalize",
	"func NewCleaner",
	"func NewCollapser",
	"func NewNormalizer",
	"func NewParser",
	"func Parse",
	"func ParseDynamicRange",
	"func ParseHint",
	"func ParseString",
	"func ParseStringHint",
	"func ParseType",
	"func WithTaginfo",
	"method Codec.Kind",
	"method Collapser.Reset",
	"method Collapser.Transform",
	"method DynamicRange.Has",
	"method DynamicRange.MarshalJSON",
	"method DynamicRange.String",
	"method DynamicRange.Strings",
	"method DynamicRange.UnmarshalJSON",
	"method EpKind.MarshalText",
	"method EpKind.String",
	"method EpKind.UnmarshalText",
	"method Flags.Has",
	"method Flags.MarshalJSON",
	"method Flags.String",
	"method Flags.Strings",
	"method Flags.UnmarshalJSON",
	"method GroupOrigin.MarshalText",
	"method GroupOrigin.String",
	"method GroupOrigin.UnmarshalText",
	"method Numbering.Absolute",
	"method Numbering.All",
	"method Numbering.Episode",
	"method Numbering.Season",
	"method Numbering.Shape",
	"method Parser.ParseHint",
	"method Parser.ParseRelease",
	"method Release.Event",
	"method Release.Format",
	"method Release.String",
	"method Release.Unused",
	"method Resolution.Height",
	"method Resolution.Interlaced",
	"method Scheme.MarshalText",
	"method Scheme.String",
	"method Scheme.UnmarshalText",
	"method Shape.String",
	"method Source.Kind",
	"method Source.UHD",
	"method Type.Is",
	"method Type.MarshalText",
	"method Type.String",
	"method Type.UnmarshalText",
	"type Codec",
	"type CodecKind",
	"type Collapser",
	"type DynamicRange",
	"type Ep",
	"type EpKind",
	"type Event",
	"type Flags",
	"type GroupOrigin",
	"type Hint",
	"type Numbering",
	"type Parser",
	"type ParserOption",
	"type Release",
	"type Resolution",
	"type Scheme",
	"type Shape",
	"type Source",
	"type SourceKind",
	"type Type",
	"var CompareMap",
	"var DefaultParser",
}

// TestExportedAPI checks that the exported identifiers of the package are
// those of exportedAPI, no more and no fewer, and that every exported
// function, method, type and variable has a doc comment that starts with its
// name. A change that exports an identifier, or takes one away, changes the
// list in the same diff, where a reviewer sees it.
func TestExportedAPI(t *testing.T) {
	pkg, docs := apiPackage(t)
	got := exportedIdentifiers(pkg)
	for _, name := range exportedAPI {
		obj := got[name]
		if obj == nil {
			t.Errorf("%s is listed twice or no longer exported: removing it breaks callers", name)
			continue
		}
		delete(got, name)
		switch v := obj.(type) {
		case *types.Const:
			continue
		case *types.Var:
			if v.IsField() {
				continue
			}
		}
		if obj.Pkg() == pkg && !strings.HasPrefix(docs[obj.Pos()].Text(), obj.Name()+" ") {
			t.Errorf("%s: expected a doc comment that starts with %q", name, obj.Name())
		}
	}
	for name := range got {
		t.Errorf("%s is exported and not in exportedAPI: propose it to the maintainer first, then list it", name)
	}
}

// apiPackage type-checks the package with the same files and dependencies
// that Go builds. The dependency archives let go/types resolve module imports
// without reading the source of every package they depend on.
func apiPackage(t *testing.T) (*types.Package, map[token.Pos]*ast.CommentGroup) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-export", "-json=ImportPath,Export,GoFiles,DepOnly", ".")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var path string
	var names []string
	archives := make(map[string]string)
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p struct {
			ImportPath, Export string
			GoFiles            []string
			DepOnly            bool
		}
		if err := dec.Decode(&p); err != nil {
			t.Fatal(err)
		}
		archives[p.ImportPath] = p.Export
		if !p.DepOnly {
			path, names = p.ImportPath, p.GoFiles
		}
	}
	fset := token.NewFileSet()
	var files []*ast.File
	docs := make(map[token.Pos]*ast.CommentGroup)
	for _, name := range names {
		file, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				docs[decl.Name.Pos()] = decl.Doc
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						docs[spec.Name.Pos()] = cmp.Or(spec.Doc, decl.Doc)
					case *ast.ValueSpec:
						for _, name := range spec.Names {
							docs[name.Pos()] = cmp.Or(spec.Doc, decl.Doc)
						}
					}
				}
			}
		}
	}
	cfg := types.Config{
		IgnoreFuncBodies: true,
		Importer: importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
			return os.Open(archives[path])
		}),
	}
	pkg, err := cfg.Check(path, fset, files, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pkg, docs
}

func exportedIdentifiers(pkg *types.Package) map[string]types.Object {
	got := make(map[string]types.Object)
	for _, name := range pkg.Scope().Names() {
		obj := pkg.Scope().Lookup(name)
		if !obj.Exported() {
			continue
		}
		switch obj.(type) {
		case *types.Const:
			got["const "+name] = obj
		case *types.Var:
			got["var "+name] = obj
		case *types.Func:
			got["func "+name] = obj
		case *types.TypeName:
			got["type "+name] = obj
			typ := obj.Type()
			// A pointer's method set includes the promoted methods of an
			// embedded type like Parser's tagParser, even if it is private.
			receiver := typ
			if _, ptr := types.Unalias(typ).(*types.Pointer); !ptr && !types.IsInterface(typ) {
				receiver = types.NewPointer(typ)
			}
			for method := range types.NewMethodSet(receiver).Methods() {
				if m := method.Obj(); m.Exported() {
					got["method "+name+"."+m.Name()] = m
				}
			}
			for _, field := range exportedFields(typ) {
				got["field "+name+"."+field.Name()] = field
			}
		}
	}
	return got
}

// exportedFields includes an embedded field itself and any fields it promotes.
// Lookup on the outer type excludes shadowed and ambiguous names.
func exportedFields(outer types.Type) []*types.Var {
	var fields []*types.Var
	seen := make(map[*types.Struct]bool)
	var visit func(types.Type)
	visit = func(t types.Type) {
		if ptr, ok := t.Underlying().(*types.Pointer); ok {
			t = ptr.Elem()
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok || seen[st] {
			return
		}
		seen[st] = true
		for field := range st.Fields() {
			if field.Exported() {
				if sel, ok := types.LookupSelection(outer, true, nil, field.Name()); ok && sel.Obj() == field {
					fields = append(fields, field)
				}
			}
			if field.Embedded() {
				visit(field.Type())
			}
		}
	}
	visit(outer)
	return fields
}

func TestExportedAPIPromotion(t *testing.T) {
	const src = `package example
		type tagParser struct { Pooled bool }
		func (*tagParser) Dispatch() {}
		type Parser struct { tagParser }
		type Ep struct { First int }
		type Release struct { *Ep }
		type left struct { Shared int }
		type right struct { Shared int }
		type Conflict struct { left; right; *Conflict }
	`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "example.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := new(types.Config).Check("example", fset, []*ast.File{file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := exportedIdentifiers(pkg)
	for _, name := range []string{"field Parser.Pooled", "method Parser.Dispatch", "field Release.Ep", "field Release.First"} {
		if got[name] == nil {
			t.Errorf("%s missing from the exported identifiers", name)
		}
	}
	if got["field Conflict.Shared"] != nil {
		t.Error("ambiguous field Conflict.Shared is not available to callers")
	}
}

func TestReleaseFormatV(t *testing.T) {
	const name = "Show.S01E02.1080p.WEB.h264-GRP"
	r := ParseString(name)
	for _, got := range []string{
		fmt.Sprintf("%v", r),
		fmt.Sprintf("%+v", r),
		fmt.Sprintf("%#v", r),
		fmt.Sprint(r),
		fmt.Sprintf("%o", r),
	} {
		if got != name {
			t.Errorf("formatted release = %q, want %q", got, name)
		}
	}
	if got := fmt.Sprintf("%v", Release{}); got != "" {
		t.Errorf(`Sprintf("%%v", Release{}) = %q, want empty`, got)
	}
	// other verbs that are not implemented keep printing nothing
	if got := fmt.Sprintf("%d", r); got != "" {
		t.Errorf(`Sprintf("%%d", r) = %q, want empty`, got)
	}
}

func TestFindCountClamped(t *testing.T) {
	tags, _ := parseTagsString("Show.S01E02")
	if len(tags) < 3 {
		t.Fatalf("need at least 3 tags, got %d", len(tags))
	}
	tags = tags[:3]
	for _, count := range []int{10, -5, -1, 3, 1 << 30} {
		// copy path
		got, n := findTags(tags, "", count, 'o')
		if len(got) != 3 || n != 3 {
			t.Errorf("copy path, count %d: got %d tags and n %d, want 3 and 3", count, len(got), n)
		}
		// matching path, every tag is a match for the empty pattern of a type
		got, n = findTags(tags, "", count, 'o', tagTypeWhitespace, tagTypeDelim, tagTypeText, tagTypeSeries)
		if len(got) != 3 || n != 3 {
			t.Errorf("matching path, count %d: got %d tags and n %d, want 3 and 3", count, len(got), n)
		}
	}
	if got, _ := findTags(tags, "", 2, 'o'); len(got) != 2 {
		t.Errorf("count 2 gave %d tags, want 2", len(got))
	}
}

func TestMatchInvalidRE(t *testing.T) {
	tags, _ := parseTagsString("Show.S01E02.1080p")
	if got, _ := findTags(tags, "(", -1, 'r'); len(got) != 0 {
		t.Errorf("invalid pattern found %d tags, want none", len(got))
	}
	if tags[0].Match("(", 'r') {
		t.Error("Match with an invalid pattern = true")
	}
}

func TestMatchValidRE(t *testing.T) {
	tags, _ := parseTagsString("Show.S01E02.1080p")
	got, _ := findTags(tags, `^S\d+E\d+$`, -1, 'r')
	if len(got) != 1 || got[0].Normalize() != "S01E02" {
		t.Errorf("series pattern found %v", got)
	}
	if !tags[0].Match("^Show$", 'r') {
		t.Error("pattern '^Show$' does not match the first tag")
	}
	if tags[0].Match("^Other$", 'r') {
		t.Error("pattern '^Other$' matches the first tag")
	}
}

func TestMatchRECacheLimit(t *testing.T) {
	tag := makeTag(tagTypeText, nil, []byte("abc"), []byte("abc"))
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			for i := range 2 * reCacheMax {
				// distinct patterns, each one matches 'abc'
				if !tag.Match(fmt.Sprintf("^a(b)c$|x%d_%d", g, i), 'r') {
					t.Errorf("pattern %d did not match", i)
				}
			}
		})
	}
	wg.Wait()
	if n := reCacheLen.Load(); n > reCacheMax {
		t.Errorf("cache counter is %d, want at most %d", n, reCacheMax)
	}
	stored := 0
	reCache.Range(func(_, _ any) bool { stored++; return true })
	// the cache fills: a counter that drifted would stop it short of the limit
	if stored != reCacheMax {
		t.Errorf("cache holds %d patterns, want %d", stored, reCacheMax)
	}
	// a pattern past the limit is compiled for the call and not stored
	const late = "^abc$|^never-stored-before$"
	if !tag.Match(late, 'r') {
		t.Error("pattern past the limit did not match")
	}
	if tag.Match("^xyz$|^never-stored-either$", 'r') {
		t.Error("pattern past the limit matched wrongly")
	}
	if _, ok := reCache.Load(late); ok {
		t.Error("pattern past the limit was stored")
	}
}

func TestCompareResolution(t *testing.T) {
	for _, test := range []struct {
		a, b string
		exp  int
	}{
		{"1080p", "720p", 1},
		{"720p", "1080p", -1},
		{"480p", "2160p", -1},
		{"1080p", "1080p", 0},
		// the letter after the number is not part of it, and at the same
		// number interlaced is the lesser picture
		{"1080i", "1080p", -1},
		{"1080p", "1080i", 1},
		{"1080i", "1080i", 0},
		{"576i", "720p", -1},
		{"1080i", "720p", 1},
		// DCI 4K has the 2160 lines of 2160p, and DCI 2K the 1080 of 1080p
		{"720p", "DCI4K", -1},
		{"DCI4K", "1080p", 1},
		{"2160p", "DCI4K", 0},
		{"DCI2K", "1080p", 0},
		{"DCI2K", "DCI4K", -1},
		{"4320p", "DCI4K", 1},
		{"DCI4K", "2880p", -1},
		{"DCI2K", "1440p", -1},
		{"DCI2K", "2160p", -1},
		{"1080i", "DCI2K", -1},
		// no resolution sorts first
		{"", "720p", -1},
		{"720p", "", 1},
	} {
		if got := compareIntString(test.a, test.b)(); got != test.exp {
			t.Errorf("compare %q with %q: expected %d, got: %d", test.a, test.b, test.exp, got)
		}
	}
	// two releases that differ in resolution alone sort by it
	a, b := ParseString("A.2020.1440p.BluRay.x264-G"), ParseString("A.2020.DCI2K.BluRay.x264-G")
	if a.Resolution != "1440p" || b.Resolution != "DCI2K" {
		t.Fatalf("expected resolutions 1440p and DCI2K, got: %q %q", a.Resolution, b.Resolution)
	}
	if got := Compare(a, b); got != 1 {
		t.Errorf("expected 1440p after DCI2K, got: %d", got)
	}
}

// TestEnumText checks that Type, Scheme, EpKind and GroupOrigin are written
// as their names and read back from them: every constant, in any case, the
// zero value as the empty text, and an error for a name that is none.
func TestEnumText(t *testing.T) {
	type text interface {
		fmt.Stringer
		encoding.TextMarshaler
	}
	check := func(kind string, v text, read func(string) (text, error)) {
		t.Helper()
		b, err := v.MarshalText()
		if err != nil || string(b) != v.String() {
			t.Errorf("%s %d: expected the text %q, got: %q, %v", kind, v, v.String(), b, err)
		}
		for _, s := range []string{string(b), strings.ToUpper(string(b))} {
			if got, err := read(s); err != nil || got != v {
				t.Errorf("%s %q: expected %d back, got: %d, %v", kind, s, v, got, err)
			}
		}
	}
	for typ := Unknown; typ <= Series; typ++ {
		check("type", typ, func(s string) (text, error) {
			v := Series
			err := v.UnmarshalText([]byte(s))
			return v, err
		})
	}
	for s := SchemeNone; s <= SchemeDaily; s++ {
		check("scheme", s, func(v string) (text, error) {
			got := SchemeDaily
			err := got.UnmarshalText([]byte(v))
			return got, err
		})
	}
	for k := EpRegular; k <= EpPV; k++ {
		check("episode kind", k, func(v string) (text, error) {
			got := EpPV
			err := got.UnmarshalText([]byte(v))
			return got, err
		})
	}
	for o := GroupNone; o <= GroupWord; o++ {
		check("group origin", o, func(v string) (text, error) {
			got := GroupWord
			err := got.UnmarshalText([]byte(v))
			return got, err
		})
	}
	// each constant has a name of its own, and the zero value alone has none
	if Series.String() == "" || SchemeDaily.String() == "" || EpPV.String() == "" || GroupWord.String() == "" {
		t.Error("expected a name for the last constant of each type")
	}
	// a name that is none fails and leaves the value as it was
	typ, scheme, kind, origin := Movie, SchemeAbsolute, EpOVA, GroupSource
	for name, err := range map[string]error{
		"type":         typ.UnmarshalText([]byte("film")),
		"scheme":       scheme.UnmarshalText([]byte("256")),
		"episode kind": kind.UnmarshalText([]byte("regular")),
		"group origin": origin.UnmarshalText([]byte("tag")),
	} {
		if err == nil || !strings.Contains(err.Error(), "rls: unknown "+name) {
			t.Errorf("%s: expected an error for a name that is none, got: %v", name, err)
		}
	}
	if typ != Movie || scheme != SchemeAbsolute || kind != EpOVA || origin != GroupSource {
		t.Errorf("expected the values to stay, got: %d %d %d %d", typ, scheme, kind, origin)
	}
}

// An unnamed value must not overwrite the zero value or another unnamed
// key when the map is written as JSON.
func TestUnnamedEnums(t *testing.T) {
	checkEnumMap(t, Unknown, Movie, Type(99), Type(-1), Type(math.MinInt), Type(math.MaxInt))
	checkEnumMap(t, SchemeNone, SchemeDaily, Scheme(99), Scheme(255))
	checkEnumMap(t, EpRegular, EpPV, EpKind(99), EpKind(255))
	checkEnumMap(t, GroupNone, GroupSuffix, GroupOrigin(99), GroupOrigin(255))

	var typ Type
	if err := json.Unmarshal([]byte(`"99"`), &typ); err != nil || typ != 99 {
		t.Errorf("type from decimal text = %d, %v", typ, err)
	}
	for _, s := range []string{"9223372036854775808", "-9223372036854775809", " 1", "1.0", "0x10"} {
		if err := typ.UnmarshalText([]byte(s)); err == nil || typ != 99 {
			t.Errorf("type after %q = %d, %v", s, typ, err)
		}
	}
	kind := EpOVA
	for _, s := range []string{"-1", "256", "99999999999999999999"} {
		if err := kind.UnmarshalText([]byte(s)); err == nil || kind != EpOVA {
			t.Errorf("kind after %q = %d, %v", s, kind, err)
		}
	}
	if err := kind.UnmarshalText([]byte("2")); err != nil || kind != EpOVA {
		t.Errorf("kind from decimal text = %d, %v", kind, err)
	}
}

func checkEnumMap[T comparable](t *testing.T, keys ...T) {
	t.Helper()
	want := make(map[T]int)
	for i, k := range keys {
		want[k] = i
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got map[T]int
	if err := json.Unmarshal(b, &got); err != nil || !maps.Equal(got, want) {
		t.Errorf("map of %T failed to round trip through %s: %v", keys[0], b, err)
	}
}

// TestEnumJSON checks the enums of a release in JSON: they are the names, as
// values and as the keys of a map, a release reads back as it was written,
// and a number, which they were written as before, is an error.
func TestEnumJSON(t *testing.T) {
	r := ParseString("[Group] Show S2 - OVA 02 + 04 [1080p]")
	r2 := ParseString("Show.S01E02.1080p.WEB.x264-GRP")
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`"Type":"episode"`, `"GroupOrigin":"bracket"`, `"Scheme":"seasoned"`, `"Kind":"ova"`, `"Kind":""`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("expected %s in the JSON of the release, got: %s", s, b)
		}
	}
	for _, r := range []Release{r, r2, {}} {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var back Release
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatalf("%s: %v", b, err)
		}
		if b2, _ := json.Marshal(back); string(b2) != string(b) {
			t.Errorf("expected the release back from its JSON\n%s\ngot:\n%s", b, b2)
		}
		if back.Type != r.Type || back.GroupOrigin != r.GroupOrigin || back.Numbering.Scheme != r.Numbering.Scheme {
			t.Errorf("expected %q %q %q back, got: %q %q %q", r.Type, r.GroupOrigin, r.Numbering.Scheme, back.Type, back.GroupOrigin, back.Numbering.Scheme)
		}
	}
	if b, err := json.Marshal(map[Type]int{Movie: 1, Unknown: 0}); err != nil || string(b) != `{"":0,"movie":1}` {
		t.Errorf("expected the names as keys, got: %s, %v", b, err)
	}
	var m map[Type]int
	if err := json.Unmarshal([]byte(`{"series":2}`), &m); err != nil || m[Series] != 2 {
		t.Errorf("expected the key read as Series, got: %v, %v", m, err)
	}
	var v struct {
		Type   Type
		Scheme Scheme
		Kind   EpKind
		Origin GroupOrigin
	}
	for _, s := range []string{`{"Type":9}`, `{"Scheme":1}`, `{"Kind":2}`, `{"Origin":1}`} {
		if err := json.Unmarshal([]byte(s), &v); err == nil {
			t.Errorf("%s: expected an error for a number, got: %+v", s, v)
		}
	}
	// null leaves the value as it is, as encoding/json does for its own types
	v.Type = Movie
	if err := json.Unmarshal([]byte(`{"Type":null}`), &v); err != nil || v.Type != Movie {
		t.Errorf("expected null to leave the type, got: %q, %v", v.Type, err)
	}
}

// TestUnused checks the words a release gives as left over: in the order of
// the name, without the words of the titles, the group and the checksum, and
// nil when there are none.
func TestUnused(t *testing.T) {
	for _, test := range []struct {
		name string
		exp  []string
	}{
		{"Movie.2020.1080p.Foo.BluRay.x264-Moe-GRP", []string{"Foo", "Moe"}},
		{"Show S01E02 1080p WEB-DL AAC2.0 H 264-VARYG (Alt Title, Multi-Subs)", []string{"Alt", "Title"}},
		{"[Group] Show - 01 [1080p x265-Moe-Fansub]", []string{"Moe", "Fansub"}},
		{"Show.S01E02.The.Title.1080p.WEB.h264-GRP", nil},
		{"[SubsPlease] Show - 04 (1080p) [ABCD1234].mkv", nil},
		{"Show - 05 (BD 1080p - Kyoshi Mura)", nil},
		{"", nil},
	} {
		if got := ParseString(test.name).Unused(); !slices.Equal(got, test.exp) || (got == nil) != (test.exp == nil) {
			t.Errorf("%q: expected unused %q, got: %q", test.name, test.exp, got)
		}
	}
	if got := (Release{}).Unused(); got != nil {
		t.Errorf("expected no unused words of the zero release, got: %q", got)
	}
	// a Release that was not parsed has no words, whatever its fields say:
	// one built by hand, and one that went through JSON, which keeps the
	// fields and not the name
	parsed := ParseString("Movie.2020.1080p.Foo.BluRay.x264-Moe-GRP")
	b, err := json.Marshal(parsed)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Release
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.GroupLead != "Moe" || decoded.Group != "GRP" {
		t.Fatalf("expected the fields back from JSON, got lead %q, group %q", decoded.GroupLead, decoded.Group)
	}
	for label, r := range map[string]Release{"decoded": decoded, "by hand": {Title: "Movie", Group: "GRP", GroupLead: "Moe"}} {
		if got := r.Unused(); got != nil || r.String() != "" || fmt.Sprintf("%o", r) != "" {
			t.Errorf("%s: expected no unused words and no name, got: %q, %q", label, got, r.String())
		}
	}
	// the words are the caller's: changing them leaves the release as it was
	r := ParseString("Movie.2020.1080p.Foo.BluRay.x264-Moe-GRP")
	r.Unused()[0] = "Bar"
	if got := r.Unused(); got[0] != "Foo" {
		t.Errorf("expected the release to keep its words, got: %q", got)
	}
}

// TestBuilderWithoutInit checks that a builder used without Init builds a
// name with a language after the group hyphen, which needs the language rows
// it does not have.
func TestBuilderWithoutInit(t *testing.T) {
	const name = "[Group] Movie (BD 1080p) - VOSTFR"
	p := NewParser()
	p.setBuilder(newTagBuilder())
	if r := p.ParseRelease([]byte(name)); r.Title == "" {
		t.Errorf("%q: expected a title, got: %q", name, r)
	}
}
