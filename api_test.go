package rls

import (
	"encoding"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
)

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
	tags, _ := ParseTagsString("Show.S01E02")
	if len(tags) < 3 {
		t.Fatalf("need at least 3 tags, got %d", len(tags))
	}
	tags = tags[:3]
	for _, count := range []int{10, -5, -1, 3, 1 << 30} {
		// copy path
		got, n := Find(tags, "", count, 'o')
		if len(got) != 3 || n != 3 {
			t.Errorf("copy path, count %d: got %d tags and n %d, want 3 and 3", count, len(got), n)
		}
		// matching path, every tag is a match for the empty pattern of a type
		got, n = Find(tags, "", count, 'o', TagTypeWhitespace, TagTypeDelim, TagTypeText, TagTypeSeries)
		if len(got) != 3 || n != 3 {
			t.Errorf("matching path, count %d: got %d tags and n %d, want 3 and 3", count, len(got), n)
		}
	}
	if got, _ := Find(tags, "", 2, 'o'); len(got) != 2 {
		t.Errorf("count 2 gave %d tags, want 2", len(got))
	}
}

func TestMatchInvalidRE(t *testing.T) {
	tags, _ := ParseTagsString("Show.S01E02.1080p")
	if got, _ := Find(tags, "(", -1, 'r'); len(got) != 0 {
		t.Errorf("invalid pattern found %d tags, want none", len(got))
	}
	if tags[0].Match("(", 'r') {
		t.Error("Match with an invalid pattern = true")
	}
}

func TestMatchValidRE(t *testing.T) {
	tags, _ := ParseTagsString("Show.S01E02.1080p")
	got, _ := Find(tags, `^S\d+E\d+$`, -1, 'r')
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
	tag := NewTag(TagTypeText, nil, []byte("abc"), []byte("abc"))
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
	p.SetBuilder(NewTagBuilder())
	if r := p.ParseRelease([]byte(name)); r.Title == "" {
		t.Errorf("%q: expected a title, got: %q", name, r)
	}
}
