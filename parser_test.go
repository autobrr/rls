package rls

import (
	"fmt"
	"math"
	"runtime/metrics"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/autobrr/rls/taginfo"
	"golang.org/x/text/transform"
)

// callDeadline is how long a call that a fault could make spin may take, and
// callRoom how much it may allocate. The calls here take milliseconds and a
// few megabytes, also under the race detector.
const (
	callDeadline = 20 * time.Second
	callRoom     = 256 << 20
)

// allocated returns the bytes the program has allocated so far.
func allocated() uint64 {
	sample := []metrics.Sample{{Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(sample)
	return sample[0].Value.Uint64()
}

// inTime runs f, which a fault could make spin and allocate without end, and
// returns what it returned and what it panicked with, nil for no panic.
//
// When f has not come back in time, or the program has allocated more than
// callRoom since it started, the test binary is stopped with a panic. A
// failed test alone would leave f running, and a walk that does not end makes
// a tag at every step: it fills gigabytes in the seconds a deadline alone
// would wait, so the allocation is watched as well and stops it within
// milliseconds.
func inTime[T any](t *testing.T, f func() T) (T, any) {
	t.Helper()
	type result struct {
		v T
		p any
	}
	done := make(chan result, 1)
	begin, room := time.Now(), allocated()
	go func() {
		var r result
		defer func() {
			r.p = recover()
			done <- r
		}()
		r.v = f()
	}()
	tick := time.NewTicker(2 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case r := <-done:
			return r.v, r.p
		case <-tick.C:
			switch used := allocated() - room; {
			case used > callRoom:
				panic(fmt.Sprintf("%s: the call allocated %d MB and has not returned; the test binary stops here so that it cannot fill the memory", t.Name(), used>>20))
			case time.Since(begin) > callDeadline:
				panic(fmt.Sprintf("%s: the call did not return within %s; the test binary stops here", t.Name(), callDeadline))
			}
		}
	}
}

// parserName is the name the tests of the zero and the nil parser parse. It
// is short on purpose: a walk that does not end is the fault they are for.
const parserName = "Show.S01E02.1080p.WEB.H264-GRP"

// TestParserZero checks that the zero Parser is ready to use, however it is
// written, and reads a name as NewParser() does, with and without a hint, and
// that it builds nothing of its own: every zero Parser parses with what the
// default parser parses with.
func TestParserZero(t *testing.T) {
	src := []byte(parserName)
	fresh := NewParser()
	exp := fresh.ParseRelease(src)
	hint := Hint{Type: Movie, DayFirst: true}
	expHint := fresh.ParseHint(src, hint)
	if exp.Group != "GRP" || exp.Type != Episode || expHint.Type != Movie {
		t.Fatalf("expected the episode of GRP and the movie of the hint, got: %s %q, %s", exp.Type, exp.Group, expHint.Type)
	}
	var zero Parser
	for label, p := range map[string]*Parser{
		"var p Parser": &zero,
		"new(Parser)":  new(Parser),
		"&Parser{}":    {},
	} {
		r, pnc := inTime(t, func() Release { return p.ParseRelease(src) })
		if pnc != nil || !sameRelease(r, exp) {
			t.Errorf("%s: expected the release of NewParser(), panic %v:%s", label, pnc, diffRelease(r, exp))
		}
		r, pnc = inTime(t, func() Release { return p.ParseHint(src, hint) })
		if pnc != nil || !sameRelease(r, expHint) || r.Type != Movie {
			t.Errorf("%s: expected the hinted release of NewParser(), panic %v:%s", label, pnc, diffRelease(r, expHint))
		}
	}
	// a value and not a pointer, as 'var p rls.Parser; p.ParseRelease(...)' is
	r, pnc := inTime(t, func() Release {
		var p Parser
		return p.ParseRelease(src)
	})
	if pnc != nil || !sameRelease(r, exp) {
		t.Errorf("zero value: expected the release of NewParser(), panic %v:%s", pnc, diffRelease(r, exp))
	}
	// from several goroutines at once, each with a zero Parser of its own
	var wg sync.WaitGroup
	got := make([]Release, 8)
	for g := range got {
		wg.Go(func() {
			var p Parser
			got[g], _ = inTime(t, func() Release { return p.ParseRelease(src) })
		})
	}
	wg.Wait()
	for g, r := range got {
		if !sameRelease(r, exp) {
			t.Errorf("goroutine %d: expected the release of NewParser():%s", g, diffRelease(r, exp))
		}
	}
	if r := ParseString(parserName); !sameRelease(r, exp) {
		t.Errorf("expected the default parser to read as the zero Parser does:%s", diffRelease(r, exp))
	}
	if n := defaultBuilds.Load(); n != 1 {
		t.Errorf("expected the zero Parsers and the default parser to share one state, built %d times", n)
	}
}

// TestParserCopy checks that a copy of a Parser by value parses as the
// original does, whichever way the original was made, and that the original
// parses as before once it has been copied.
func TestParserCopy(t *testing.T) {
	const footv = "Show.S01E02.1080p.FOOTV.WEB-DL.H.264-GRP"
	extra := extraCollections(t, []string{"FOOTV", "FOOTV", "", "", "", ""})
	for label, p := range map[string]*Parser{
		"the default parser":   DefaultParser,
		"NewParser()":          NewParser(),
		"NewParser with rows":  NewParser(WithTaginfo(extra)),
		"the zero Parser":      new(Parser),
		"a copy of a copy":     new(*NewParser(WithTaginfo(extra))),
		"a parser that parsed": parsed(NewParser(WithTaginfo(extra))),
	} {
		for _, name := range []string{parserName, footv} {
			src := []byte(name)
			exp := p.ParseRelease(src)
			cp := *p
			r, pnc := inTime(t, func() Release { return cp.ParseRelease(src) })
			if pnc != nil || !sameRelease(r, exp) {
				t.Errorf("%s, %q: expected the copy to parse as the original, panic %v:%s", label, name, pnc, diffRelease(r, exp))
			}
			if r := p.ParseRelease(src); !sameRelease(r, exp) {
				t.Errorf("%s, %q: expected the original to parse as before the copy:%s", label, name, diffRelease(r, exp))
			}
			if rows := strings.Contains(label, "rows") || strings.Contains(label, "cop") || strings.Contains(label, "parsed"); name == footv && (string(r.Collection) == "FOOTV") != rows {
				t.Errorf("%s: expected the rows of the original in its copy, got collection %q", label, r.Collection)
			}
		}
	}
}

// parsed returns p after it has parsed a name.
func parsed(p *Parser) *Parser {
	p.ParseRelease([]byte(parserName))
	return p
}

// TestParserNil checks that a method of a nil *Parser and a function of the
// package with a nil DefaultParser panic at once, each with a message that
// names what is nil. It sets DefaultParser, so it does not run in parallel.
func TestParserNil(t *testing.T) {
	src := []byte(parserName)
	var p *Parser
	for label, f := range map[string]func() Release{
		"ParseRelease": func() Release { return p.ParseRelease(src) },
		"ParseHint":    func() Release { return p.ParseHint(src, Hint{Type: Movie}) },
	} {
		if _, pnc := inTime(t, f); pnc != "rls: nil *Parser" {
			t.Errorf("%s on a nil *Parser: expected the panic 'rls: nil *Parser', got: %v", label, pnc)
		}
	}
	saved := DefaultParser
	t.Cleanup(func() { DefaultParser = saved })
	DefaultParser = nil
	for label, f := range map[string]func() Release{
		"Parse":           func() Release { return Parse(src) },
		"ParseString":     func() Release { return ParseString(parserName) },
		"ParseHint":       func() Release { return ParseHint(src, Hint{}) },
		"ParseStringHint": func() Release { return ParseStringHint(parserName, Hint{}) },
	} {
		if _, pnc := inTime(t, f); pnc != "rls: DefaultParser is nil" {
			t.Errorf("%s with a nil DefaultParser: expected the panic 'rls: DefaultParser is nil', got: %v", label, pnc)
		}
	}
	DefaultParser = saved
	if r := ParseString(parserName); r.Group != "GRP" {
		t.Errorf("expected the default parser back, got group %q", r.Group)
	}
}

// TestNewParserNilOption checks that a nil option changes nothing, alone and
// among others.
func TestNewParserNilOption(t *testing.T) {
	src := []byte(parserName)
	exp := NewParser().ParseRelease(src)
	r, pnc := inTime(t, func() Release { return NewParser(nil).ParseRelease(src) })
	if pnc != nil || !sameRelease(r, exp) {
		t.Errorf("NewParser(nil): expected the release of NewParser(), panic %v:%s", pnc, diffRelease(r, exp))
	}
	extra := extraCollections(t, []string{"FOOTV", "FOOTV", "", "", "", ""})
	r, pnc = inTime(t, func() Release {
		return NewParser(nil, WithTaginfo(extra), nil).ParseRelease([]byte("Show.S01E02.1080p.FOOTV.WEB-DL.H.264-GRP"))
	})
	if pnc != nil || r.Collection != "FOOTV" {
		t.Errorf("expected the option between two nil ones to count, panic %v, collection %q", pnc, r.Collection)
	}
}

// TestWithTaginfoUnknownKey checks what rows do under a key that is no tag
// type, which a tag type in another case is too. No field takes them, and a
// name with a long word of such a row reads as it does with no extra rows.
// A word of fewer than five letters still counts as a tag where the parser
// tells a tag from a group: the lexers leave it to a tag that nothing reads,
// so the group after a hyphen is read as the last word left over and the
// bracket that opens a name is not the site.
func TestWithTaginfoUnknownKey(t *testing.T) {
	rows := func() []*taginfo.Taginfo {
		long, err := taginfo.New("MYSVC", "My Service", "", "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		short, err := taginfo.New("ZZQ", "Zzq", "", "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		return []*taginfo.Taginfo{long, short}
	}
	plain := NewParser()
	for _, key := range []string{"collection", "nosuchtype", "Collection", ""} {
		p, pnc := inTime(t, func() *Parser { return NewParser(WithTaginfo(map[string][]*taginfo.Taginfo{key: rows()})) })
		if pnc != nil {
			t.Fatalf("key %q: expected a parser, got the panic %v", key, pnc)
		}
		if key == "collection" {
			for name, exp := range map[string]string{
				"Show.S01E02.1080p.MYSVC.WEB-DL.H264-GRP": "MYSVC",
				"Show.S01E02.1080p.ZZQ.WEB-DL.H264-GRP":   "ZZQ",
			} {
				if r, pnc := inTime(t, func() Release { return p.ParseRelease([]byte(name)) }); pnc != nil || r.Collection != exp {
					t.Errorf("key %q, %q: expected the collection %q, panic %v, got: %q", key, name, exp, pnc, r.Collection)
				}
			}
			continue
		}
		for _, test := range []struct {
			name string
			// same is whether the tags are those of a parser with no extra rows
			same        bool
			group, site string
			origin      GroupOrigin
		}{
			{"Show.S01E02.1080p.MYSVC.WEB-DL.H264-GRP", true, "GRP", "", GroupSuffix},
			{"Show.S01E02.1080p.ZZQ.WEB-DL.H264-GRP", true, "GRP", "", GroupSuffix},
			{"The.Zzq.Story.2020.1080p.WEB-DL.H264-GRP", true, "GRP", "", GroupSuffix},
			{"Show.S01E02.1080p.WEB-DL.H264.ZZQ", true, "ZZQ", "", GroupWord},
			{parserName, true, "GRP", "", GroupSuffix},
			// the two effects of a short word in a row that no field takes
			{"Show.S01E02.1080p.WEB-DL.H264-ZZQ", false, "ZZQ", "", GroupWord},
			{"[ZZQ] Show - 01 [1080p]", false, "ZZQ", "", GroupBracket},
		} {
			r, pnc := inTime(t, func() Release { return p.ParseRelease([]byte(test.name)) })
			exp := plain.ParseRelease([]byte(test.name))
			switch {
			case pnc != nil:
				t.Errorf("key %q, %q: expected a release, got the panic %v", key, test.name, pnc)
			case test.same && !sameRelease(r, exp):
				t.Errorf("key %q, %q: expected the release of a parser with no extra rows:%s", key, test.name, diffRelease(r, exp))
			case r.Group != test.group || r.Site != test.site || r.GroupOrigin != test.origin || r.Collection != "":
				t.Errorf("key %q, %q: expected the group %q from %q, the site %q and no collection, got: %q from %q, %q, %q",
					key, test.name, test.group, test.origin, test.site, r.Group, r.GroupOrigin, r.Site, r.Collection)
			case r.Title != exp.Title || r.Subtitle != exp.Subtitle || r.Type != exp.Type:
				t.Errorf("key %q, %q: expected the titles and the type of a parser with no extra rows, got: %s %q %q", key, test.name, r.Type, r.Title, r.Subtitle)
			}
		}
	}
	// with no extra rows the two names read the group as a suffix, and the
	// bracket as the site
	if r := plain.ParseRelease([]byte("Show.S01E02.1080p.WEB-DL.H264-ZZQ")); r.Group != "ZZQ" || r.GroupOrigin != GroupSuffix {
		t.Errorf("expected the group ZZQ as a suffix with no extra rows, got: %q from %q", r.Group, r.GroupOrigin)
	}
	if r := plain.ParseRelease([]byte("[ZZQ] Show - 01 [1080p]")); r.Group != "ZZQ" || r.Site != "ZZQ" {
		t.Errorf("expected the group and the site ZZQ with no extra rows, got: %q, %q", r.Group, r.Site)
	}
}

// original returns the texts of tags joined, which is the name they were
// lexed from.
func original(tags []nameTag) string {
	var sb strings.Builder
	for _, tag := range tags {
		sb.WriteString(tag.val(0))
	}
	return sb.String()
}

// TestWalkWrongState checks that the walk over a name ends for a state that
// was put together wrongly on purpose, where a step leaves the window as it
// was: the zero state, whose empty ellipsis matches at every position and
// takes nothing, and the built-in state with its ellipsis taken away. The
// tags that come back still spell the name.
func TestWalkWrongState(t *testing.T) {
	src := []byte(parserName)
	noEllip, pooled := *builtin(), *builtin()
	noEllip.ellip, noEllip.pooled = nil, false
	pooled.ellip, pooled.pooled = []byte{}, true
	for label, st := range map[string]*tagParser{
		"the zero state":                    {},
		"the built-in state, no ellipsis":   &noEllip,
		"the same, lexed into the scratch":  &pooled,
		"the zero state of an owned Parser": &(&Parser{own: true}).tagParser,
	} {
		tags, pnc := inTime(t, func() []nameTag {
			mem := make([]byte, 2*len(src))
			n := copy(mem, src)
			tags, _ := st.run(mem[:n:n], mem[n:])
			return tags
		})
		if pnc != nil {
			t.Errorf("%s: expected the walk to return, got the panic %v", label, pnc)
			continue
		}
		if s := original(tags); s != parserName {
			t.Errorf("%s: expected the tags to spell %q, got: %q", label, parserName, s)
		}
		// no step that took nothing left a tag behind
		for _, tag := range tags {
			if tag.val(0) == "" {
				t.Errorf("%s: expected no tag without text, got: %q", label, tags)
				break
			}
		}
	}
	// the scratch a wrong state lexed into is clean for the next parse
	if r := ParseString(parserName); r.Group != "GRP" || fmt.Sprintf("%o", r) != parserName {
		t.Errorf("expected the default parser to parse as before, got: %q %q", r.Group, r)
	}
	// a Parser around a wrong state: it has no builder, so the build panics,
	// and the walk in front of it ends
	p := &Parser{own: true}
	if tags, pnc := inTime(t, func() []nameTag {
		tags, _ := p.parseTags(src)
		return tags
	}); pnc != nil || original(tags) != parserName {
		t.Errorf("expected the tags of the name from a Parser with a wrong state, panic %v, got: %q", pnc, tags)
	}
	if _, pnc := inTime(t, func() Release { return p.ParseRelease(src) }); pnc == nil {
		t.Error("expected a Parser with no builder to panic in the build, behind the walk")
	}
}

// TestWalkLexerShrinksWindow checks that the walk ends for a lexer that takes
// input from the end of the window alone. The window gets shorter with every
// step, and the walk has to go on from where the step left it.
func TestWalkLexerShrinksWindow(t *testing.T) {
	var calls int
	shrink := tagLexer{
		Lex: func(src, buf []byte, start, end []nameTag, i, n int) ([]nameTag, []nameTag, int, int, bool) {
			calls++
			return start, append(end, makeTag(tagTypeText, nil, src[n-1:n], src[n-1:n])), i, n - 1, true
		},
	}
	p := NewParser(withLexers(append([]nameLexer{shrink}, defaultLexers()...)...))
	r, pnc := inTime(t, func() Release { return p.ParseRelease([]byte(parserName)) })
	if pnc != nil {
		t.Fatalf("expected a release, got the panic %v", pnc)
	}
	if s := fmt.Sprintf("%o", r); s != parserName {
		t.Errorf("expected %q, got: %q", parserName, s)
	}
	if calls == 0 || calls > len(parserName) {
		t.Errorf("expected the lexer to be called once for each byte it took at most, got: %d calls", calls)
	}
}

// TestZeroValuesReturn checks that the exported values a caller can write
// without a parse give a result and take no time: a Release that is zero,
// built by hand or read from JSON, a Collapser with no field set, a Hint with
// a type that is none, and the two parse functions on a megabyte.
func TestZeroValuesReturn(t *testing.T) {
	decoded := Release{Type: Movie, Title: "Movie", Year: 2020, Group: "GRP", GroupOrigin: GroupSuffix, GroupLead: "A"}
	for label, r := range map[string]Release{
		"zero":    {},
		"by hand": decoded,
	} {
		s, pnc := inTime(t, func() string {
			ev, ok := r.Event()
			return fmt.Sprintf("[%s][%o][%e][%v][%+v][%#v][%q][%d][%s]%q %v %v %d", r, r, r, r, r, r, r, r, r.String(), r.Unused(), ev, ok, Compare(r, r))
		})
		if exp := `[][][][][][][""][][][] {  0  0   } false 0`; pnc != nil || s != exp {
			t.Errorf("%s: expected a Release with no tags to print nothing, panic %v, got: %s", label, pnc, s)
		}
	}
	if s, pnc := inTime(t, func() string {
		out, _, err := transform.String(Collapser{}, "  Some  Text\twith  spaces  ")
		return fmt.Sprint(out, err)
	}); pnc != nil || s != "  Some  Text\twith  spaces  <nil>" {
		t.Errorf("expected a Collapser with no field set to give the text back, panic %v, got: %q", pnc, s)
	}
	exp := ParseString(parserName)
	for _, typ := range []Type{99, -5, math.MaxInt, math.MinInt} {
		r, pnc := inTime(t, func() Release { return ParseStringHint(parserName, Hint{Type: typ}) })
		if pnc != nil || !sameRelease(r, exp) || r.Type != exp.Type {
			t.Errorf("Hint{Type: %d}: expected the release with no hint, panic %v:%s", typ, pnc, diffRelease(r, exp))
		}
	}
	mb := strings.Repeat("HDR10+.", 1<<20/7)
	if s, pnc := inTime(t, func() string { return fmt.Sprint(ParseType(mb), ParseDynamicRange(mb)) }); pnc != nil || s != " " {
		t.Errorf("expected no type and no format for a megabyte, panic %v, got: %q", pnc, s)
	}
}
