package rls

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// The group of a release has one owner, which is this file. The group lexer
// guesses that what follows the last hyphen of a name is its group, and reads
// the rows of the group vocabulary. Everything else a name says about its
// group is read here, in three steps, each where what it needs is known:
//
//   - settleGroup, with the zones of the name, before the type is read from
//     the tags and the title from the text: whether the guess of the lexer is
//     the group or a word, and the '-GROUP' in front of brackets that the
//     lexer does not read.
//   - settleGroupType, with the type: a known group of another type, the tag
//     in the opening bracket of an episode, a source after the last hyphen of
//     a video.
//   - group, with the titles read, as the last word left over is only known
//     then: the group of the release from all the candidates, by rank, where
//     it was read, and what becomes of the site.
//
// Nothing else sets Release.Group, and nothing else makes a group tag or
// gives one another type.

// groupOrigin is where the group of a release was read.
type groupOrigin uint8

const (
	// groupNone is a release with no group.
	groupNone groupOrigin = iota
	// groupSuffix is what follows the last hyphen of the name, which the
	// group lexer read ('x264-GRP', 'x264 - YIFY').
	groupSuffix
	// groupKnown is a row of the group vocabulary ('-CODEX').
	groupKnown
	// groupBeforeBrackets is what follows a hyphen in front of the brackets
	// that close the name, which the group lexer does not read ('Some.Title-
	// GROUP (2019) [Windows]', 'H 264-VARYG (Alt Title, Multi-Subs)').
	groupBeforeBrackets
	// groupSource is a source or a streaming service after the last hyphen of
	// a video ('XviD-DVD', 'x264-TBS').
	groupSource
	// groupLeading is the bracket that opens the name ('[SubsPlease] Show -
	// 04', '[DSD] Show - 01').
	groupLeading
	// groupTrailing is the bracket that closes the name ('Show - 04
	// [1080p][Group].mkv').
	groupTrailing
	// groupWord is the last word that nothing else read ('Title PS4 GRP',
	// '(1080p x265 AAC Group)', '- Kyoshi Mura)').
	groupWord
)

// GroupOrigin is where the group of a release was read.
type GroupOrigin uint8

// The origins of a group.
const (
	// GroupNone is a release with no group, and the zero value.
	GroupNone GroupOrigin = iota
	// GroupSuffix is a group recognized after a hyphen, as in
	// 'Show.S01E02.1080p.WEB.H264-GRP', or a known group at the end,
	// as in 'Some.Game.v1.2.CODEX'.
	// A closing bracket can follow the group ('Some.Title-GROUP (2019)
	// [Windows]'). A hyphen alone does not determine the origin. See GroupWord.
	GroupSuffix
	// GroupBracket is a group in an opening or closing bracket, as in
	// '[SubsPlease] Show - 04' or 'Show - 04 [1080p][Group].mkv'.
	GroupBracket
	// GroupSource is a source or streaming service read as the group
	// after the last hyphen of a video ('Movie.1985.DVDRip.XviD-DAW-DVD').
	GroupSource
	// GroupWord is a group inferred from a leftover word. It can follow
	// a hyphen before a bracket ('H 264-VARYG (Alt Title, Multi-Subs)')
	// or end the name ('Movie.2019.1080p.WEB.h264-CODEX'). In the latter
	// example, CODEX is a known game group on a movie.
	GroupWord
)

// groupOriginNames are the names of the origins, in the order of the
// constants.
var groupOriginNames = []string{"", "suffix", "bracket", "source", "word"}

// String returns the name of the origin in lower case ('suffix'), and the
// empty string for GroupNone.
func (o GroupOrigin) String() string {
	return nameOf(o, groupOriginNames...)
}

// MarshalText writes the name of o, the empty string for GroupNone,
// or decimal text for a value without a name.
func (o GroupOrigin) MarshalText() ([]byte, error) {
	return enumText(o), nil
}

// UnmarshalText reads a case-insensitive name, the empty string for GroupNone,
// or a decimal integer that fits in GroupOrigin.
func (o *GroupOrigin) UnmarshalText(text []byte) error {
	return readName(o, "group origin", text, GroupWord)
}

// public returns the origin as a Release gives it. tagged is whether the
// group is a group tag. Three things are merged: a known group and a suffix
// in front of brackets are a suffix like any other, and the bracket that
// opens the name is not told from the one that closes it. One is split:
// groupBeforeBrackets is a suffix when the builder made the word a group tag
// (suffixBeforeBrackets), and a word when it was taken from the words left
// over (bracketedGroup).
func (o groupOrigin) public(tagged bool) GroupOrigin {
	switch o {
	case groupSuffix, groupKnown:
		return GroupSuffix
	case groupBeforeBrackets:
		if tagged {
			return GroupSuffix
		}
		return GroupWord
	case groupSource:
		return GroupSource
	case groupLeading, groupTrailing:
		return GroupBracket
	case groupWord:
		return GroupWord
	}
	return GroupNone
}

// groupTag returns the position of the group tag of tags, or -1. With more
// than one it is the last.
func groupTag(tags []nameTag) int {
	for i := len(tags) - 1; i >= 0; i-- {
		if tags[i].typ == tagTypeGroup {
			return i
		}
	}
	return -1
}

// leadGroup reads the group of a name that opens with it in parentheses, ie
// the 'CBB' of '(CBB) Aoki Hagane no Arpeggio - The Complete Series (BD
// 1080p)', and reports whether it made a group tag. The meta lexer reads a
// group in square brackets alone. in and spans are the brackets of the name,
// see brackets: the first is parentheses around one word of at most twelve
// bytes, a title of two words or more follows it outside any bracket, and a
// bracket of tags closes the name, as the parentheses that open a film or a
// record hold a word of its title ('(Un)Well', '(500) Days of Summer').
func (b *tagBuilder) leadGroup(r *Release, in []uint8, spans []span) bool {
	s := spans[0]
	if s.meta || s.role != roleWords || s.words != 1 || groupTag(r.tags) != -1 {
		return false
	}
	g := -1
	for i := s.open; i < s.end; i++ {
		switch {
		case r.tags[i].Is(tagTypeText) && g == -1:
			g = i
		case !r.tags[i].Is(tagTypeDelim, tagTypeWhitespace):
			return false
		}
	}
	if g == -1 || !gap(r.tags, 0, s.open) {
		return false
	}
	if s.by != '(' || len(r.tags[g].v[0]) > 12 {
		return false
	}
	var words int
	for i := s.end + 1; i < len(r.tags) && in[i] == bracketNone && r.tags[i].Is(tagTypeText, tagTypeDelim); i++ {
		if r.tags[i].Is(tagTypeText) {
			words++
		}
	}
	if last := spans[len(spans)-1]; words < 2 || last.role != roleTags || !gap(r.tags, last.end, len(r.tags)) && !r.tags[len(r.tags)-1].Is(tagTypeExt) {
		return false
	}
	r.tags[g], r.groupFrom = r.tags[g].as(tagTypeGroup, nil), groupLeading
	return true
}

// handBackMarker hands a guessed group back to the name when it is a word
// that says what the release holds, ie the 'NCED' of '[Group] Title NCOP-NCED'
// and the 'OVA' of '[Group] Title - OVA'. The structure stage calls it in a
// name it reads, in front of its own reading of such words, and marker
// reports whether a word is one. It reports whether it handed one back.
func (b *tagBuilder) handBackMarker(r *Release, marker func(string) bool) bool {
	g := groupTag(r.tags)
	if g < 1 || r.tags[g].f != nil || !marker(r.tags[g].v[1]) {
		return false
	}
	// the group tag holds the spaces behind its hyphen, which go to the
	// delimiter in front of it
	text, grp := r.tags[g].v[0], r.tags[g].v[1]
	if sp := text[:len(text)-len(strings.TrimLeft(text, " \t_"))]; sp != "" && r.tags[g-1].Is(tagTypeDelim) {
		d := r.tags[g-1].v[0] + sp
		r.tags[g-1], text = makeTag(tagTypeDelim, nil, []byte(d), []byte(d)), text[len(sp):]
	}
	if r.tags[g] = makeTag(tagTypeText, nil, []byte(text), []byte(grp)); r.end == g-1 || r.end == g {
		r.end = g + 1
	}
	return true
}

// settleGroup decides what the lexers left open about the group tag, with the
// zones of the name: a guess of the group lexer that is the end of a range of
// episodes or a word of the name is given back to it, and a '-GROUP' in front
// of brackets is made the group.
func (b *tagBuilder) settleGroup(r *Release, z zones) {
	b.handBackRange(r)
	b.handBack(r, z)
	b.suffixBeforeBrackets(r)
}

// handBackRange hands a guessed group back to the numbering when it is the
// end of a range of episodes. The group lexer takes whatever follows the last
// hyphen, and that is the last episode when a bare hyphen joins it to an
// episode in front of it and it is written the same way with a higher number:
// the '317' of 'Detective Conan - 316-317 [DCTP][2411959B].mkv', and the
// 'S01E182' of 'S01E001-S01E182'. A group is no number, and none is named
// like an episode of the season at hand.
func (b *tagBuilder) handBackRange(r *Release) {
	g := groupTag(r.tags)
	if g < 2 || r.tags[g].f != nil || !r.tags[g-1].rangeDelim() || !r.tags[g-2].Is(tagTypeSeries) {
		return
	}
	s, first := r.tags[g].v[0], r.tags[g-2]
	season, last := "", s
	// 'S01E182' behind an episode of the same season
	if k := strings.IndexAny(s, "eE"); len(s) > 3 && s[0]|0x20 == 's' && k > 1 && first.val(1) != "" {
		if season, last = s[1:k], s[k+1:]; atoi(season) != atoi(first.val(1)) || atoi(season) == 0 && strings.Trim(season, "0") != "" {
			return
		}
	} else if first.val(1) != "" {
		return
	}
	from := first.val(2)
	if from == "" || len(first.v) != 3 || len(last) > 4 || len(last) != len(from) || strings.Trim(last, "0123456789") != "" || atoi(last) <= atoi(from) {
		return
	}
	if season != "" {
		if r.tags[g] = (nameTag{typ: tagTypeSeries, v: []string{s, season, last}, was: tagTypeGroup ^ wasBit}); r.end == g {
			r.end = g + 1
		}
		return
	}
	// two bare numbers are one range, as the range lexer reads '316-317'
	// where no group can be ('- 316-317 [720p]')
	text := first.v[0] + r.tags[g-1].v[0] + s
	tags := slices.Clone(r.tags)
	tags = slices.Replace(tags, g-2, g+1, nameTag{typ: tagTypeSeries, v: []string{text, "", "", from, "-", last}, was: tagTypeGroup ^ wasBit})
	if r.tags = tags; r.end >= g-1 {
		r.end = max(r.end-2, g-1)
	}
}

// handBack hands a guessed group back to the name when the name opens with
// its group in a bracket. The group lexer takes whatever follows the last
// hyphen, which is a group after a tag ('[TGx] Movie.1080p.x264-GRP'). It is
// the end of the title after a word ('[Commie] Hataraku Maou-sama!'). After a
// hyphen set off by spaces it is a note after an edition ('[Group] Movie -
// 30th Anniversary - Patch Subs'), the title of the episode after a series
// tag ('[Group] Show Episode 00 - Prologue'), and a language when the word
// names one ('[Group] Movie (BD 1080p) - VOSTFR'), which it also is right
// after another language ('VF-VOSTFR').
func (b *tagBuilder) handBack(r *Release, z zones) {
	// the site is the first tag of the lead, which ends where the title
	// starts
	i := 0
	for ; i < z.start && r.tags[i].Is(tagTypeWhitespace, tagTypeDelim); i++ {
	}
	if i >= z.start || !r.tags[i].Is(tagTypeMeta) {
		return
	}
	if k, _ := r.tags[i].Meta(); k != "site" {
		return
	}
	for g := i + 2; g < len(r.tags); g++ {
		if !r.tags[g].Is(tagTypeGroup) || r.tags[g].f != nil || !r.tags[g-1].Is(tagTypeDelim) {
			continue
		}
		// the hyphen is the last one of the delimiters in front of the
		// group, with the spaces after it
		d := r.tags[g-1].v[0]
		h := strings.LastIndexByte(d, '-')
		if h == -1 {
			continue
		}
		p := g - 2
		for ; p > i && r.tags[p].Is(tagTypeWhitespace, tagTypeDelim); p-- {
		}
		tight, spaced := d == "-", h+1 < len(d) && strings.HasSuffix(d[:h], " ")
		s, grp := r.tags[g].v[0], r.tags[g].v[1]
		var tag nameTag
		switch {
		case r.tags[p].Is(tagTypeText), spaced && r.tags[p].Is(tagTypeSeries, tagTypeEdition):
			tag = makeTag(tagTypeText, nil, []byte(s), []byte(grp))
		case tight && p == g-2 && r.tags[p].Is(tagTypeOther) && afterBracket(r.tags[p-1]) && isInitials(r.tags[p].v[0], r.tags[i]):
			// a hyphenated word alone after the last bracket is the mark
			// of the group in the leading bracket when it begins with the
			// initials of that group ('[Hakata Ramen] Show (S2) 02 [1080p
			// HEVC] HR-DR'). Its first half only looks like an other tag.
			// Any other word there is the tag it looks like, with the
			// group after it ('[TGx] Movie (2020) [1080p] REPACK-GRP')
			r.tags[p] = r.tags[p].As(tagTypeText, nil)
			tag = makeTag(tagTypeText, nil, []byte(s), []byte(grp))
		case spaced || r.tags[p].Is(tagTypeLanguage):
			// a builder that was not initialized has no language rows
			if b.languagef == nil {
				continue
			}
			// not a row that takes any word with 'sub' or 'dub' in it
			if info := b.languagef.find(grp); info == nil || strings.Contains(info.Tag(), "$") {
				continue
			}
			tag = makeTag(tagTypeLanguage, b.languagef.fn, []byte(s), []byte(grp))
		default:
			continue
		}
		// the word is then read with the tags from the start of the name
		if r.tags[g] = tag; r.end == g-1 || r.end == g {
			r.end = g + 1
		}
	}
}

// suffixBeforeBrackets reads the group of a scene name that a tracker wrote
// out with brackets of tags after it, ie 'Some.Title-GROUP (2019) [Windows /
// Multi-Language / Full ISO]'. The group lexer reads no group in front of a
// bracket, nor in front of the first year, as a hyphen there is part of the
// title ('Spider-Man (2002) [1080p]', 'Artist-Album (2019) [FLAC]'). A
// platform or an arch in the brackets is what sets the scene name apart, as a
// film or a record names neither. A known group gives its type ('-CODEX').
//
// A game can still end its title in a hyphenated word ('Half-Life (1998)
// [Windows]'), so the word is the group only when it is a known group, when
// the name joins its words with dots or underscores as a scene name does, or
// when it is not written as a word is ('GROUP', 'TiNYiSO', not 'Life').
func (b *tagBuilder) suffixBeforeBrackets(r *Release) {
	if groupTag(r.tags) != -1 {
		return
	}
	o := slices.IndexFunc(r.tags, func(tag nameTag) bool {
		return tag.Is(tagTypeDelim) && strings.ContainsAny(tag.Delim(), "()[]{}")
	})
	if o < 3 || !r.tags[o-1].Is(tagTypeText) || r.tags[o-1].Retyped() ||
		!r.tags[o-2].Is(tagTypeDelim) || r.tags[o-2].Delim() != "-" || r.tags[o-3].Is(tagTypeDelim, tagTypeWhitespace) {
		return
	}
	if s := strings.TrimLeft(r.tags[o].Delim(), " ._"); s == "" || (s[0] != '(' && s[0] != '[') {
		return
	}
	// only tags in brackets after it, and a file extension, one of which names
	// what it runs on. One in front of the year was read as a word, and may
	// yet be a tag again, see unsettle
	var platform bool
	for i, depth := o, 0; i < len(r.tags); i++ {
		switch {
		case r.tags[i].Is(tagTypeDelim):
			depth = bracketDepth(r.tags[i].Delim(), depth)
		case r.tags[i].Is(tagTypeWhitespace, tagTypeExt):
		case depth == 0:
			return
		default:
			platform = platform || r.tags[i].Is(tagTypePlatform, tagTypeArch) || r.tags[i].Was(tagTypePlatform, tagTypeArch)
		}
	}
	if !platform {
		return
	}
	tag := r.tags[o-1].as(tagTypeGroup, b.groupf)
	dotted := slices.ContainsFunc(r.tags[:o-2], func(tag nameTag) bool {
		return tag.Is(tagTypeDelim) && (tag.Delim() == "." || tag.Delim() == "_")
	})
	if tag.Info() == nil && !dotted && plainWord.MatchString(tag.Group()) {
		return
	}
	r.tags[o-1], r.groupFrom = tag, groupBeforeBrackets
}

// plainWord matches a word written as words are, in lower case after its
// first letter.
var plainWord = regexp.MustCompile(`^[A-Za-z][a-z]*$`)

// isInitials reports whether s is the first letters of the words of the site
// that the meta tag site holds, without regard to case ('HR' of 'Hakata
// Ramen'). A site of one word has no initials to speak of.
func isInitials(s string, site nameTag) bool {
	_, v := site.Meta()
	words := strings.FieldsFunc(v, func(r rune) bool {
		return r == ' ' || r == '_' || r == '.' || r == '-'
	})
	if len(words) < 2 || len(words) != len(s) {
		return false
	}
	for i, word := range words {
		if !strings.EqualFold(word[:1], s[i:i+1]) {
			return false
		}
	}
	return true
}

// afterBracket reports whether tag is a delimiter that closes a bracket and
// then a space ('] ', ') ').
func afterBracket(tag nameTag) bool {
	if !tag.Is(tagTypeDelim) {
		return false
	}
	d := strings.TrimRight(tag.Delim(), " \t")
	return d != "" && len(d) < len(tag.Delim()) && strings.IndexByte("])}", d[len(d)-1]) != -1
}

// settleGroupType decides what the type of the release says about its group
// tag, once unset has given back the tags of other types.
//
// A known group of another type is no group ('-CODEX' on a film), and its
// word is left to the last step like any other.
//
// The word alone in the bracket that opens an episode or a series is its
// group, when unset gave it back as text ('[DSD] Show - 01 [1080p]', '[VBR]
// Show - 01 [1080p]'). The meta lexer leaves a word that is a short tag to
// its tag, and a tag of a record does not describe a video.
//
// A source or a collection after the last hyphen of a video name is its group
// ('Movie 1954 2160p Remux HEVC DTS-HD MA 5.1-VHS', 'Movie.1985.DVDRip.XviD-
// DVD', 'Show.S25.720p.WEB-DL.x264-TBS'). The group lexer leaves a word that
// is a short tag to its tag, and a source or a streaming service written last
// does not describe the video: a video name writes them in front of the codec
// and the audio. A codec or a resolution in front of the hyphen is what makes
// it a video name. A record ends in its source ('Artist-Title-(ID).2019-
// WEB'), and so does a name with nothing in front of the source
// ('Movie.1985-VHS'). The source and the collection of the release are then
// read from the tags that are left.
func (b *tagBuilder) settleGroupType(r *Release) {
	for i, tag := range r.tags {
		if tag.typ == tagTypeGroup && tag.InfoExcl() && tag.InfoType() != r.Type {
			r.tags[i], r.groupFrom = tag.As(tagTypeText, nil), groupNone
		}
	}
	if groupTag(r.tags) != -1 {
		return
	}
	if r.Type.Is(Series, Episode) && len(r.tags) >= 4 &&
		r.tags[0].Is(tagTypeDelim) && r.tags[0].Delim() == "[" && r.tags[1].Is(tagTypeText) &&
		r.tags[2].Is(tagTypeDelim) && strings.HasPrefix(r.tags[2].Delim(), "]") {
		r.tags[1], r.groupFrom = r.tags[1].as(tagTypeGroup, nil), groupLeading
		return
	}
	if !r.Type.Is(Movie, Series, Episode) {
		return
	}
	i := lastTag(r.tags)
	if i < 2 || !r.tags[i].Is(tagTypeSource, tagTypeCollection) || !r.tags[i-1].Is(tagTypeDelim) || r.tags[i-1].Delim() != "-" ||
		!slices.ContainsFunc(r.tags[:i-1], func(tag nameTag) bool { return tag.Is(tagTypeCodec, tagTypeResolution) }) {
		return
	}
	r.tags[i], r.groupFrom = r.tags[i].as(tagTypeGroup, nil), groupSource
	r.Source, r.Collection = sourceOf(r.tags), collectionOf(r.tags)
}

// lastTag returns the position of the last tag of the name: the one in front
// of the file extension and its dot, when the name has one, and of the
// whitespace that ends the name. It is -1 for a name of nothing else.
func lastTag(tags []nameTag) int {
	i := len(tags) - 1
	for ; i >= 0 && tags[i].Is(tagTypeWhitespace); i-- {
	}
	if i >= 2 && tags[i].Is(tagTypeExt) && tags[i-1].Is(tagTypeDelim) && tags[i-1].Delim() == "." {
		i -= 2
	}
	for ; i >= 0 && tags[i].Is(tagTypeWhitespace); i-- {
	}
	return i
}

// group decides the group of the release, where it was read, and what becomes
// of the site. It takes the first of the candidates there is, in this order:
//
//  1. The group tag: what the lexer read after the last hyphen or as a row of
//     the group vocabulary, and what settleGroup and settleGroupType made one.
//  2. The site in the bracket that opens the name ('[SubsPlease] Show - 04'),
//     past the flags in front of it ('[REPACK] [SubsPlease] Show - 04').
//     Fansub names carry the group there, and it comes before the words left
//     over so that none of those is taken for it.
//  3. A word left over that a hyphen joins to the tags, with a bracket after
//     it ('H 264-VARYG (Alt Title, Multi-Subs)'). The group lexer does not
//     read a name that ends in a bracket, and the last word left over of such
//     a name is inside the bracket.
//  4. The last word left over ('Title PS4 GRP', '(1080p x265 AAC Group)'),
//     with the words in front that belong to it, see widenGroup. Not a word
//     that reads as the checksum of the file, which unused takes, one that a
//     tag follows in its bracket, an item of a list, a word amid the tags, or
//     one that belongs to the tag in front of it ('[English Dub]').
//  5. The site in the bracket that closes the name ('Show - 04
//     [1080p][Group].mkv'). It comes last, so that a group named in the tags
//     is preferred ('(BD 1080p - Encoder)[Uploader]').
//
// A group that came from a word left over takes the word out of the unused
// text. The site stays the site, but for a leading bracket of CJK script in
// front of a scene name, see leadingAlt.
func (b *tagBuilder) group(r *Release) {
	i := groupTag(r.tags)
	switch {
	case i != -1:
		if r.Group = r.tags[i].Group(); r.groupFrom == groupNone {
			r.groupFrom = groupSuffix
			if r.tags[i].Info() != nil {
				r.groupFrom = groupKnown
			}
		}
	case leadingSite(r):
		r.Group, r.groupFrom = r.Site, groupLeading
	case b.bracketedGroup(r):
		r.groupFrom = groupBeforeBrackets
	case b.lastWord(r):
		r.groupFrom = groupWord
	case trailingSite(r):
		r.Group, r.groupFrom = r.Site, groupTrailing
	}
	r.GroupOrigin = r.groupFrom.public(i != -1)
	leadingAlt(r)
}

// groupLead returns the words left over that hyphens join to the front of the
// group tag, joined as they are written: the 'Big-Moe' of 'x265-Big-Moe-
// Fansub'. The group lexer reads what follows the last hyphen, so a group
// with a hyphen in its name leaves its first part as a word ('D-Z0N3', 'Moe-
// Fansub'), and so does a word that is no part of it ('x265-Main10p-CTR',
// 'Movie-GRP-sample'). Which of the two it is the name does not say, so the
// group stays what follows the last hyphen and the words are given beside it.
// A word of the title is not left over, and a hyphen with a space beside it
// joins nothing ('x264 - YIFY').
func groupLead(r *Release) string {
	g := groupTag(r.tags)
	if g < 2 || strings.TrimLeft(r.tags[g].val(0), " \t_") != r.tags[g].val(0) {
		return ""
	}
	i := g
	for ; i >= 2 && r.tags[i-1].Is(tagTypeDelim) && r.tags[i-1].Delim() == "-"; i -= 2 {
		if _, ok := slices.BinarySearch(r.unused, i-2); !ok {
			break
		}
	}
	switch {
	case i == g:
		return ""
	case i == g-2:
		return r.tags[i].Text()
	}
	var sb strings.Builder
	for ; i < g; i += 2 {
		sb.WriteString(r.tags[i].Text())
		if i+2 < g {
			sb.WriteByte('-')
		}
	}
	return sb.String()
}

// leadingSite reports whether the site of the release is the bracket that
// opens the name, past the flags in front of it.
func leadingSite(r *Release) bool {
	if r.Site == "" {
		return false
	}
	for _, tag := range r.tags {
		switch {
		// only the meta lexer puts an other tag in front of the site, and
		// only a flag
		case tag.Is(tagTypeWhitespace, tagTypeDelim, tagTypeOther):
			continue
		case tag.Is(tagTypeMeta):
			k, v := tag.Meta()
			return k == "site" && v == r.Site
		}
		return false
	}
	return false
}

// trailingSite reports whether the site of the release is the bracket that
// closes the name. A site given by name ('[[site:name]]', '-={name}=-') is
// not a group.
func trailingSite(r *Release) bool {
	if r.Site == "" {
		return false
	}
	for _, tag := range slices.Backward(r.tags) {
		switch {
		case tag.Is(tagTypeWhitespace, tagTypeDelim, tagTypeExt):
			continue
		case tag.Is(tagTypeMeta):
			if k, v := tag.Meta(); k == "site" && v == r.Site {
				s := tag.v[0]
				return strings.HasPrefix(s, "[") && !strings.HasPrefix(s, "[[")
			}
			continue
		}
		return false
	}
	return false
}

// bracketedGroup sets the group from a leftover word that a hyphen joins to
// the tags and a bracket follows, and reports whether there is one.
func (b *tagBuilder) bracketedGroup(r *Release) bool {
	for k, i := range slices.Backward(r.unused) {
		if i < 2 || !r.tags[i-1].Is(tagTypeDelim) {
			continue
		}
		if d := r.tags[i-1].Delim(); !strings.HasSuffix(d, "-") || strings.ContainsAny(d, "()[]{}") || !r.tags[i-2].Is(
			tagTypeSource,
			tagTypeResolution,
			tagTypeFrameRate,
			tagTypeCollection,
			tagTypeCodec,
			tagTypeHDR,
			tagTypeBitDepth,
			tagTypeAudio,
			tagTypeChannels,
			tagTypeOther,
			tagTypeCut,
			tagTypeEdition,
			tagTypeLanguage,
			tagTypeContainer,
		) {
			continue
		}
		// a group may itself hold hyphens ('-Tsundere-Raws')
		last, n := i, k+1
		for ; n < len(r.unused) && r.unused[n] == last+2 && r.tags[last+1].Is(tagTypeDelim) && r.tags[last+1].Delim() == "-"; n++ {
			last += 2
		}
		if !peek(r.tags, last+1, tagTypeDelim) || !strings.ContainsAny(r.tags[last+1].Delim(), "([{") {
			continue
		}
		var sb strings.Builder
		for j := i; j <= last; j++ {
			sb.WriteString(r.tags[j].Text())
		}
		r.Group, r.unused = sb.String(), slices.Delete(r.unused, k, n)
		return true
	}
	return false
}

// lastWord sets the group from the last word left over, and reports whether
// that word can be one.
func (b *tagBuilder) lastWord(r *Release) bool {
	n := len(r.unused)
	if n == 0 {
		return false
	}
	last := r.unused[n-1]
	s := r.tags[last].Text()
	if r.Sum == "" && b.checksum(s) || !strings.ContainsFunc(s, unicode.IsLetter) ||
		beforeTag(r.tags, last) || plusList(r.tags, last) || amidTags(r.tags, last) || afterTag(r.tags, last) {
		return false
	}
	r.Group, r.unused = s, r.unused[:n-1]
	b.widenGroup(r, last)
	return true
}

// hyphenGroup bounds a group widened from leftover words that follow a hyphen,
// as in "(... - Kyoshi Mura)": two words of any length that each contain a
// letter (ie, 'Kyoshi Mura', 'Ky0_Mura'). Leftover words have already failed
// to lex as tags, so it can be looser than the group lexer's bound.
var hyphenGroup = regexp.MustCompile(`(?i)^[a-z0-9]*[a-z][a-z0-9]*[ _][a-z0-9]*[a-z][a-z0-9]*$`)

// widenGroup joins the leftover words in front of a guessed group, so
// "(... - DarQ HONE)" yields the same group as "-DarQ HONE". Words right after
// a hyphen may be separated by single spaces or underscores, within
// hyphenGroup or spacedGroup. Other words join across single spaces within
// spacedGroup only, so trailing alternate titles like "(Meitantei Conan)" are
// not taken as a group. A run outside the bound keeps the single word.
func (b *tagBuilder) widenGroup(r *Release, i int) {
	// a comic names its scan group in the parentheses that close the name,
	// and the hyphen is part of it ('(Scan-Team).cbr')
	if n, j := widenRun(r, i, "-"); r.Type == Comic && n < len(r.unused) && j > 0 &&
		strings.HasSuffix(r.tags[j-1].Text(), "(") && peek(r.tags, i+1, tagTypeDelim) && strings.HasPrefix(r.tags[i+1].Text(), ")") {
		r.Group, r.unused = joinRun(r, n), r.unused[:n]
		return
	}
	if n, j := widenRun(r, i, " _"); n < len(r.unused) && j > 0 && strings.Contains(r.tags[j-1].Text(), "-") {
		if group := joinRun(r, n); hyphenGroup.MatchString(group) || spacedGroup.MatchString(group) {
			r.Group, r.unused = group, r.unused[:n]
			return
		}
	}
	if n, _ := widenRun(r, i, " "); n < len(r.unused) {
		if group := joinRun(r, n); spacedGroup.MatchString(group) {
			r.Group, r.unused = group, r.unused[:n]
		}
	}
}

// widenRun returns where the run of leftover words in front of the guessed
// group at tag i starts, as an index into r.unused and into r.tags, when
// single delimiters from seps separate the words.
func widenRun(r *Release, i int, seps string) (int, int) {
	n := len(r.unused)
	for ; n > 0 && r.unused[n-1] == i-2 && len(r.tags[i-1].Text()) == 1 && strings.Contains(seps, r.tags[i-1].Text()); n-- {
		i = r.unused[n-1]
	}
	return n, i
}

// joinRun joins the leftover words from n in r.unused onto the guessed group,
// keeping their delimiters.
func joinRun(r *Release, n int) string {
	var sb strings.Builder
	for _, j := range r.unused[n:] {
		sb.WriteString(r.tags[j].Text())
		sb.WriteString(r.tags[j+1].Text())
	}
	return sb.String() + r.Group
}

// beforeTag reports whether a tag follows the text at i inside the bracket
// that holds it, ie the 'HEVC2' in '(1280x720 HEVC2 AAC)' or the 'Conan' in
// '(Meitantei Conan, Multi-Subs)'. Such a word is not the group, which a block
// of tags names last ('(1080p x265 AAC Group)').
func beforeTag(tags []nameTag, i int) bool {
	var tagged bool
	for i++; i < len(tags); i++ {
		switch {
		case !tags[i].Is(tagTypeDelim):
			tagged = tagged || !tags[i].Is(tagTypeText, tagTypeWhitespace)
		case strings.ContainsAny(tags[i].Delim(), "([{"):
			return false
		case strings.ContainsAny(tags[i].Delim(), ")]}"):
			return tagged
		}
	}
	return false
}

// afterTag reports whether the text at i is a word that belongs to the tag in
// front of it, ie the 'Sub' of 'Ultra Maniac Eng Sub', the 'Dub' of '[English
// Dub][1080p]' and the 'Audio' of 'BDrip Multi Audio DD 2.0', see tagWord.
// Such a word is not the group.
func afterTag(tags []nameTag, i int) bool {
	if !tagWord(tags[i].Text()) || i < 2 || !tags[i-1].Is(tagTypeDelim) || strings.Trim(tags[i-1].Delim(), "._ ") != "" {
		return false
	}
	// 'Multi' and 'Dual' are tags in capitals alone, and the word behind
	// them belongs to them however they are written ('Multi Audio')
	prev := tags[i-2]
	return prev.Is(tagTypeLanguage, tagTypeAudio) || prev.Is(tagTypeText) && (strings.EqualFold(prev.v[0], "multi") || strings.EqualFold(prev.v[0], "dual"))
}

// amidTags reports whether the text at i sits inside the run of tags: a tag
// before it, an audio or video tag after it, and a single dot, underscore or
// space on each side ('TrueHD Audio.1080p', '1080p IT BD'). Such a word is a
// tag the vocabulary lacks, not the group, which comes after the tags
// ('H264.GRP', 'H264 GRP') or after a hyphen ('x264 - BTN 4K').
func amidTags(tags []nameTag, i int) bool {
	if i < 2 || i+2 >= len(tags) {
		return false
	}
	for _, tag := range []nameTag{tags[i-1], tags[i+1]} {
		if !tag.Is(tagTypeDelim, tagTypeWhitespace) || len(tag.Text()) != 1 || !strings.Contains("._ ", tag.Text()) {
			return false
		}
	}
	return !tags[i-2].Is(tagTypeText, tagTypeDelim, tagTypeWhitespace) &&
		tags[i+2].Is(tagTypeSource, tagTypeResolution, tagTypeCodec, tagTypeHDR, tagTypeAudio, tagTypeChannels)
}

// plusList reports whether the text at i is in a list that a '+' joins on,
// ie the 'Specials' in 'S01 + Specials' and in 'S01 + Movies & Specials', or
// the 'Movie' in '[720p] + Movie'. Such a word is not the group. A '+' with no
// space beside it counts only in a name that separates its words some other
// way, which 'Artist+-+Album+(ripper)' does not.
func plusList(tags []nameTag, i int) bool {
	for i--; i >= 0 && tags[i].Is(tagTypeText, tagTypeDelim); i-- {
		if !tags[i].Is(tagTypeDelim) {
			continue
		}
		// what follows the last bracket
		d := tags[i].Delim()
		k := strings.LastIndexAny(d, "()[]{}")
		switch s := d[k+1:]; {
		case strings.TrimSpace(s) != "+":
		case s != "+":
			return true
		default:
			return slices.ContainsFunc(tags, func(tag nameTag) bool {
				return tag.Is(tagTypeDelim) && (tag.Delim() == " " || tag.Delim() == ".")
			})
		}
		if k != -1 {
			return false
		}
	}
	return false
}

// leadingAlt reads a leading bracket of CJK script as the title in that
// script when a scene group closes the name ('[港灯].Harbor.Lights.S01-GRP'),
// where the bracket would otherwise be the site. It is left alone when it is
// the group ('[桜都字幕组] Show - 01 [1080p]'), when it names a fansub group
// ('[桜都字幕组] Show.S01E01.1080p.WEB-DL-GRP'), and when another bracket or a
// title in CJK script follows it.
func leadingAlt(r *Release) {
	if len(r.Alt) != 0 || r.Site == "" || r.Group == "" || r.Group == r.Site ||
		strings.ContainsFunc(r.Title, isCJK) || !cjkOnly(r.Site) || fansubMark(r.Site) {
		return
	}
	i := 0
	for ; i < len(r.tags) && r.tags[i].Is(tagTypeWhitespace, tagTypeDelim); i++ {
	}
	if i == len(r.tags) || !r.tags[i].Is(tagTypeMeta) || !strings.HasPrefix(r.tags[i].v[0], "[") {
		return
	}
	if k, v := r.tags[i].Meta(); k != "site" || v != r.Site {
		return
	}
	for i++; i < len(r.tags) && r.tags[i].Is(tagTypeWhitespace, tagTypeDelim); i++ {
		if strings.ContainsAny(r.tags[i].v[0], "[(【（") {
			return
		}
	}
	if i == len(r.tags) || !r.tags[i].Is(tagTypeText) {
		return
	}
	r.Alt, r.Site = []string{r.Site}, ""
}

// isCJK reports whether c is a letter of a CJK script.
func isCJK(c rune) bool {
	return unicode.In(c, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// cjkOnly reports whether s is written in CJK script, with spaces and CJK
// punctuation ('港灯', 'ハーバー・ライツ', '항구의 불빛').
func cjkOnly(s string) bool {
	return strings.ContainsFunc(s, isCJK) && !strings.ContainsFunc(s, func(c rune) bool {
		return !isCJK(c) && c != ' ' && c != '·' && !('　' <= c && c <= '〿') && c != '・' && c != 'ー'
	})
}

// fansubMark reports whether s names a fansub group: subtitles (字幕),
// translation (汉化, 漢化), a studio (工作室), or a group or club (组, 組, 社).
func fansubMark(s string) bool {
	return strings.Contains(s, "字幕") || strings.Contains(s, "汉化") || strings.Contains(s, "漢化") ||
		strings.Contains(s, "工作室") || strings.HasSuffix(s, "组") || strings.HasSuffix(s, "組") || strings.HasSuffix(s, "社")
}
