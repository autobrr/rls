package rls

import (
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
)

// lazyChildEnv names the case a child process of TestDefaultParserLazy runs.
const lazyChildEnv = "RLS_LAZY_CHILD"

// TestDefaultParserLazy runs each case in a child process of its own, where
// nothing has parsed before the case starts.
func TestDefaultParserLazy(t *testing.T) {
	if os.Getenv(lazyChildEnv) != "" {
		t.Skip("running in a child process")
	}
	for _, name := range []string{"import", "assign", "builder", "copy", "concurrent", "zero"} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestDefaultParserLazyChild$", "-test.v")
			cmd.Env = append(os.Environ(), lazyChildEnv+"="+name)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("child %s: %v\n%s", name, err, out)
			}
		})
	}
}

// TestDefaultParserLazyChild is the child process of TestDefaultParserLazy.
func TestDefaultParserLazyChild(t *testing.T) {
	mode := os.Getenv(lazyChildEnv)
	if mode == "" {
		t.Skip("run by TestDefaultParserLazy")
	}
	if n := defaultBuilds.Load(); n != 0 {
		t.Fatalf("expected the default parser not to be built at start-up, built %d times", n)
	}
	const name = "Show.Title.S01E02.The.Episode.1080p.WEB-DL.DDP5.1.H.264-GRP"
	switch mode {
	case "import":
		if DefaultParser == nil {
			t.Fatal("expected a DefaultParser at start-up")
		}
		if r := ParseString(name); r.Group != "GRP" {
			t.Errorf("expected group GRP, got: %q", r.Group)
		}
		if n := defaultBuilds.Load(); n != 1 {
			t.Errorf("expected the default parser to be built once, built %d times", n)
		}
	case "assign":
		// the functions of the package parse with the parser assigned, which
		// is told from any other by its builder
		p := NewParser()
		b := &countBuilder{releaseBuilder: p.state().builder}
		p.setBuilder(b)
		DefaultParser = p
		r := ParseString(name)
		Parse([]byte(name))
		ParseHint([]byte(name), Hint{})
		ParseStringHint(name, Hint{})
		if r.Group != "GRP" {
			t.Errorf("expected group GRP, got: %q", r.Group)
		}
		if n := b.n.Load(); n != 4 {
			t.Errorf("expected the assigned parser to parse 4 times, got: %d", n)
		}
		if n := defaultBuilds.Load(); n != 0 {
			t.Errorf("expected the built-in default parser never to be built, built %d times", n)
		}
	case "builder":
		// the default parser has the builder the package set at start-up,
		// whatever defaultBuilder is when it first parses
		defaultBuilder = markBuilder{}
		if r := ParseString(name); r.Title != "Show Title" {
			t.Errorf("expected the builder of start-up, got title: %q", r.Title)
		}
		if r := NewParser().ParseRelease([]byte(name)); r.Title != "marked" {
			t.Errorf("expected a new parser to have the builder set, got title: %q", r.Title)
		}
		defaultBuilder = nil
		if r := ParseString(name); r.Group != "GRP" {
			t.Errorf("expected group GRP with no defaultBuilder, got: %q", r.Group)
		}
	case "copy":
		// a copy made before the first parse parses as the default parser
		// does, with what is built once for both
		cp := *DefaultParser
		if r := cp.ParseRelease([]byte(name)); r.Group != "GRP" || r.Title != "Show Title" {
			t.Errorf("expected the copy to parse, got title %q, group %q", r.Title, r.Group)
		}
		if r := ParseString(name); r.Group != "GRP" {
			t.Errorf("expected group GRP, got: %q", r.Group)
		}
		if n := defaultBuilds.Load(); n != 1 {
			t.Errorf("expected the default parser to be built once, built %d times", n)
		}
		// a builder set on a copy is the copy's alone
		cp2 := *DefaultParser
		cp2.setBuilder(markBuilder{})
		if r := cp2.ParseRelease([]byte(name)); r.Title != "marked" {
			t.Errorf("expected the builder set on the copy, got title: %q", r.Title)
		}
		if r := ParseString(name); r.Title != "Show Title" {
			t.Errorf("expected the default parser to keep its builder, got title: %q", r.Title)
		}
		if r := cp.ParseRelease([]byte(name)); r.Title != "Show Title" {
			t.Errorf("expected the first copy to keep its builder, got title: %q", r.Title)
		}
	case "concurrent":
		names := storageNames
		const workers = 32
		got := make([][]Release, workers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for w := range workers {
			wg.Go(func() {
				<-start
				for _, s := range names {
					got[w] = append(got[w], ParseString(s))
				}
			})
		}
		close(start)
		wg.Wait()
		if n := defaultBuilds.Load(); n != 1 {
			t.Errorf("expected the default parser to be built once, built %d times", n)
		}
		p := NewParser()
		for w := range workers {
			for i, s := range names {
				if exp := p.ParseRelease([]byte(s)); !sameRelease(got[w][i], exp) {
					t.Errorf("worker %d, %q: expected %#v, got: %#v", w, s, exp, got[w][i])
				}
			}
		}
	case "zero":
		// zero Parsers that first parse at the same moment build what they
		// parse with once between them, and the default parser shares it
		const workers = 32
		groups := make([]string, workers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for w := range workers {
			wg.Go(func() {
				var p Parser
				<-start
				groups[w] = p.ParseRelease([]byte(name)).Group
			})
		}
		close(start)
		wg.Wait()
		for w, group := range groups {
			if group != "GRP" {
				t.Errorf("worker %d: expected group GRP, got: %q", w, group)
			}
		}
		if r := ParseString(name); r.Group != "GRP" {
			t.Errorf("expected group GRP, got: %q", r.Group)
		}
		if n := defaultBuilds.Load(); n != 1 {
			t.Errorf("expected one state for every zero Parser and the default parser, built %d times", n)
		}
	default:
		t.Fatalf("unknown case %q", mode)
	}
}

// countBuilder counts the releases it is asked to build.
type countBuilder struct {
	releaseBuilder
	n atomic.Int32
}

func (b *countBuilder) Build(tags []nameTag, end int) Release {
	b.n.Add(1)
	return b.releaseBuilder.Build(tags, end)
}

// markBuilder builds every release with the title 'marked'.
type markBuilder struct{}

func (markBuilder) Build([]nameTag, int) Release { return Release{Title: "marked"} }
