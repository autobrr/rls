package rls

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// TestGroupOrigin checks the group of a name and where it was read, for each
// of the candidates group ranks: the origin the owner records, and the one a
// Release gives.
func TestGroupOrigin(t *testing.T) {
	for _, test := range []struct {
		s, group string
		from     groupOrigin
		origin   GroupOrigin
	}{
		{"Show.S01E02.1080p.WEB.H264-GRP", "GRP", groupSuffix, GroupSuffix},
		{"22 Jump Street (2014) 720p BrRip x264 - YIFY", "YIFY", groupSuffix, GroupSuffix},
		{"[TGx] Movie.2019.1080p.BluRay.x264-GRP", "GRP", groupSuffix, GroupSuffix},
		{"Some.Game.v1.2-CODEX", "CODEX", groupKnown, GroupSuffix},
		{"Some.Game.v1.2.CODEX", "CODEX", groupKnown, GroupSuffix},
		// in front of brackets a word the builder made a group tag is a
		// suffix, and one taken from the words left over is a word
		{"Some.Title-GROUP (2019) [Windows / Multi-Language / Full ISO]", "GROUP", groupBeforeBrackets, GroupSuffix},
		{"Show S01E02 1080p WEB-DL AAC2.0 H 264-VARYG (Alt Title, Multi-Subs)", "VARYG", groupBeforeBrackets, GroupWord},
		{"Movie.1985.DVDRip.XviD-DVD", "DVD", groupSource, GroupSource},
		{"Show.S25.720p.WEB-DL.x264-TBS", "TBS", groupSource, GroupSource},
		{"[SubsPlease] Show - 04 (1080p) [ABCD1234].mkv", "SubsPlease", groupLeading, GroupBracket},
		{"[REPACK] [SubsPlease] Show - 04 (1080p)", "SubsPlease", groupLeading, GroupBracket},
		{"[DSD] Show - 01 [1080p]", "DSD", groupLeading, GroupBracket},
		{"(CBB) Aoki Hagane no Arpeggio - The Complete Series (BD 1080p)", "CBB", groupLeading, GroupBracket},
		{"[Commie] Hataraku Maou-sama!", "Commie", groupLeading, GroupBracket},
		{"Show - 04 [1080p][Group].mkv", "Group", groupTrailing, GroupBracket},
		{"MiniMeters v0 8 4 Beta MacOS BTCR", "BTCR", groupWord, GroupWord},
		{"Show - 05 (1080p x265 AAC Group)", "Group", groupWord, GroupWord},
		{"Show - 05 (BD 1080p - Kyoshi Mura)", "Kyoshi Mura", groupWord, GroupWord},
		// a known group of another type is given back, and is the last word
		{"45.Minuter.Om.35-Aringen.Swedish.XviD-ELPH-TV", "TV", groupWord, GroupWord},
		{"Movie.2019.1080p.WEB.h264-CODEX", "CODEX", groupWord, GroupWord},
		{"Some.Movie.2019.1080p.WEB.h264", "", groupNone, GroupNone},
		// a word that belongs to the tag in front of it is no group
		{"Ultra Maniac Eng Sub", "", groupNone, GroupNone},
		{"Sentai Daishikkaku - 02 | Go! Go! Loser Ranger! [English Dub][1080p][DSNP]", "", groupNone, GroupNone},
		{"Vivid Strike - OP1 - Future Strike (Yui Ogura) [English Sub][Baaro][393E177A].mkv", "Baaro", groupTrailing, GroupBracket},
		{"[Group] Show - 01 [1080p] [ABCD1234]", "Group", groupLeading, GroupBracket},
	} {
		r := ParseString(test.s)
		if r.Group != test.group || r.groupFrom != test.from {
			t.Errorf("%q expected group %q from %d, got: %q from %d", test.s, test.group, test.from, r.Group, r.groupFrom)
		}
		if r.GroupOrigin != test.origin {
			t.Errorf("%q expected origin %q, got: %q", test.s, test.origin, r.GroupOrigin)
		}
	}
}

// TestGroupOriginHint checks that a release has its origin whichever way it
// was parsed, and that a group has an origin and no group has none.
func TestGroupOriginHint(t *testing.T) {
	for _, name := range benchCorpus(t) {
		r := ParseString(name)
		if (r.Group == "") != (r.GroupOrigin == GroupNone) {
			t.Errorf("%q: expected an origin with a group and none without, got: %q from %q", name, r.Group, r.GroupOrigin)
		}
		if r.GroupLead != "" && r.GroupOrigin != GroupSuffix && r.GroupOrigin != GroupSource {
			t.Errorf("%q: expected a lead in front of a suffix alone, got: %q from %q", name, r.GroupLead, r.GroupOrigin)
		}
		for _, o := range []Release{Parse([]byte(name)), ParseStringHint(name, Hint{}), ParseHint([]byte(name), Hint{})} {
			if o.GroupOrigin != r.GroupOrigin || o.GroupLead != r.GroupLead {
				t.Errorf("%q: expected origin %q and lead %q from every parse, got: %q and %q", name, r.GroupOrigin, r.GroupLead, o.GroupOrigin, o.GroupLead)
			}
		}
	}
}

// TestGroupLead checks the words in front of a group read after the last
// hyphen. The first two groups have a hyphen in their name and the next two
// have a word of another kind in front, and all four read the same way.
func TestGroupLead(t *testing.T) {
	for _, test := range []struct {
		s, group, lead string
	}{
		{"Akira 1988 ITA 1080p BluRay AC3 x264-D-Z0N3", "Z0N3", "D"},
		{"Kaiju Squad S02E05 1080p BluRay FLAC 2.0 x265-Moe-Fansub", "Fansub", "Moe"},
		{"March.Comes.In.Like.a.Lion.S01.1080p.BluRay.FLAC2.0.x265-Main10p-CTR", "CTR", "Main10p"},
		{"Movie.2020.1080p.BluRay.x264-GRP-sample", "sample", "GRP"},
		// every word of the run, as written
		{"Kaiju.Squad.S02E05.1080p.BluRay.FLAC.2.0.x265-Big-Moe-Fansub.mkv", "Fansub", "Big-Moe"},
		// a dot or a space in front of the run does not end it
		{"Kaiju Squad S02E05 1080p BluRay FLAC 2.0 x265 Moe-Fansub", "Fansub", "Moe"},
		{"WinRAR.v7.23.x64.German.Incl.Keyfilemaker-CORE", "CORE", "Keyfilemaker"},
		// a tag ends the run, and so does any delimiter but a hyphen
		{"Kaiju Squad S02E05 1080p BluRay FLAC 2.0 x264-Hi10P-Moe-Fansub", "Fansub", "Moe"},
		{"Kaiju.Squad.S02E05.1080p.BluRay.FLAC.2.0.x265-Big.Moe-Fansub", "Fansub", "Moe"},
		{"Show.S01E02.1080p.WEB.H264-GRP", "GRP", ""},
		{"22 Jump Street (2014) 720p BrRip x264 Foo - YIFY", "YIFY", ""},
		// a source read as the group has its lead too
		{"Movie.1985.DVDRip.XviD-DAW-DVD", "DVD", "DAW"},
		// a word of the title is not left over
		{"Some.Game-CODEX", "CODEX", ""},
		{"Spider-Man-GRP", "GRP", ""},
		// the checksum of the file is not left over either
		{"Show.S01E02.1080p.WEB.x264-ABCD1234-GRP", "GRP", ""},
		// the last leftover word has no lead, even after a hyphen
		{"45.Minuter.Om.35-Aringen.Swedish.XviD-ELPH-TV", "TV", ""},
		// a group read elsewhere holds its hyphens itself, or has none
		{"Claymore.S01.720p-Hi10p.BluRay.FLAC5.1.x264-CTR-Kametsu (English Dubbed Dual Audio)", "CTR-Kametsu", ""},
		{"[Group] Show - 01 [1080p x265-Moe-Fansub]", "Group", ""},
		{"Show - 05 (BD 1080p - Kyoshi Mura)", "Kyoshi Mura", ""},
		// flags in front of the name leave the lead where it is
		{"[REPACK] Kaiju Squad S02E05 1080p BluRay FLAC 2.0 x265-Moe-Fansub", "Fansub", "Moe"},
	} {
		r := ParseString(test.s)
		if r.Group != test.group || r.GroupLead != test.lead {
			t.Errorf("%q expected group %q with lead %q, got: %q with %q", test.s, test.group, test.lead, r.Group, r.GroupLead)
		}
		// the words of the lead are words left over
		if test.lead != "" {
			unused := fmt.Sprintf("%s", r.Unused())
			for _, word := range strings.Split(test.lead, "-") {
				if !strings.Contains(unused, word) {
					t.Errorf("%q expected the lead %q among the unused words, got: %s", test.s, test.lead, unused)
				}
			}
		}
	}
}

// TestGroupOwner checks that the group has one owner: Release.Group is set
// and a group tag is made by the functions of group.go alone, besides the
// lexer, which makes its tags with the type in another place.
//
// The group counts as set by an assignment to a field named Group, by taking
// its address, and by a Release written out with one ('*r = Release{Group:
// s}'). See retypes for how a group tag counts as made, and for what a test
// that reads the source cannot see. A Release that is copied whole from
// another keeps the group its owner gave it, and is not counted.
func TestGroupOwner(t *testing.T) {
	sets := funcsWith(t, func(n ast.Node) bool {
		group := func(e ast.Expr) bool {
			sel, ok := e.(*ast.SelectorExpr)
			return ok && sel.Sel.Name == "Group"
		}
		switch n := n.(type) {
		case *ast.AssignStmt:
			return slices.ContainsFunc(n.Lhs, group)
		case *ast.IncDecStmt:
			return group(n.X)
		case *ast.UnaryExpr:
			return n.Op == token.AND && group(n.X)
		case *ast.CompositeLit:
			if typ, ok := n.Type.(*ast.Ident); ok && typ.Name == "Release" {
				return slices.ContainsFunc(n.Elts, func(e ast.Expr) bool {
					kv, ok := e.(*ast.KeyValueExpr)
					if !ok {
						return true
					}
					key, ok := kv.Key.(*ast.Ident)
					return ok && key.Name == "Group"
				})
			}
		}
		return false
	})
	makes := funcsWith(t, func(n ast.Node) bool {
		return retypes(n, "TagTypeGroup")
	})
	for found, owners := range map[*map[string]int][]string{
		&sets:  {"group", "bracketedGroup", "lastWord", "widenGroup"},
		&makes: {"leadGroup", "suffixBeforeBrackets", "settleGroupType"},
	} {
		for name := range *found {
			ok := false
			for _, owner := range owners {
				ok = ok || name == owner
			}
			if !ok {
				t.Errorf("%s sets the group or makes a group tag, and is not of the owner in group.go", name)
			}
		}
		for _, owner := range owners {
			if (*found)[owner] == 0 {
				t.Errorf("%s is listed as an owner and does nothing of the kind: take it off the list", owner)
			}
		}
	}
}
