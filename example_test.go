package rls_test

import (
	"fmt"

	"github.com/autobrr/rls"
	"github.com/autobrr/rls/taginfo"
)

func ExampleParse() {
	const title = "The_Velvet_Underground-The_Complete_Matrix_Tapes-Reissue_Limited_Edition_Boxset-8LP-2019-NOiR"
	r := rls.ParseString(title)
	fmt.Printf("%q:\n", r)
	fmt.Printf("  type: %s\n", r.Type)
	fmt.Printf("  artist: %s\n", r.Artist)
	fmt.Printf("  title: %s\n", r.Title)
	fmt.Printf("  year: %d\n", r.Year)
	fmt.Printf("  disc: %s\n", r.Disc)
	fmt.Printf("  source: %s\n", r.Source)
	fmt.Printf("  edition: %q\n", r.Edition)
	fmt.Printf("  other: %q\n", r.Other)
	fmt.Printf("  group: %s\n", r.Group)
	// Output:
	// "The_Velvet_Underground-The_Complete_Matrix_Tapes-Reissue_Limited_Edition_Boxset-8LP-2019-NOiR":
	//   type: music
	//   artist: The Velvet Underground
	//   title: The Complete Matrix Tapes
	//   year: 2019
	//   disc: 8x
	//   source: LP
	//   edition: ["Limited.Edition"]
	//   other: ["REISSUE" "BOXSET"]
	//   group: NOiR
}

func ExampleDynamicRange() {
	r := rls.ParseString("Movie.2020.2160p.WEB-DL.HDR10.DV.HEVC-GRP")
	fmt.Println(r.DynamicRange)
	fmt.Printf("%q\n", r.DynamicRange.Strings())
	fmt.Println(r.DynamicRange.Has(rls.DV))
	fmt.Println(r.DynamicRange.Has(rls.DV | rls.HDR10Plus))
	// Output:
	// DV,HDR10
	// ["DV" "HDR10"]
	// true
	// false
}

func ExampleFlags() {
	r := rls.ParseString("Movie.2020.REAL.PROPER.REPACK2.1080p.BluRay.x264-GRP")
	fmt.Printf("%q\n", r.Other)
	fmt.Println(r.Flags)
	fmt.Println(r.Flags.Has(rls.FlagProper))
	fmt.Println(r.Repack)
	// Output:
	// ["REAL.PROPER" "REREPACK"]
	// PROPER,REAL
	// true
	// 2
}

func ExampleSource_Kind() {
	r := rls.ParseString("Movie.2020.2160p.UHD.WEB-DL.DV.HDR10.H265-GRP")
	fmt.Println(r.Source, r.Source.Kind() == rls.SourceWebDL, r.Source.UHD())
	fmt.Println(r.Codec[0], r.Codec[0].Kind() == rls.CodecHEVC)
	fmt.Println(r.Resolution, r.Resolution.Height(), r.Resolution.Interlaced())
	// Output:
	// UHD.WEB-DL true true
	// H.265 true
	// 2160p 2160 false
}

func ExampleNewParser() {
	// a streaming service the built-in rows do not know. A program that wants
	// every parse to know it assigns the parser to rls.DefaultParser at start-up
	service, err := taginfo.New("FOOTV", "Foo TV", "(?-i:FOOTV)", "", "", "")
	if err != nil {
		panic(err)
	}
	p := rls.NewParser(rls.WithTaginfo(map[string][]*taginfo.Taginfo{"collection": {service}}))
	const name = "Show.S01E02.1080p.FOOTV.WEB-DL.H.264-GRP"
	fmt.Printf("%q %q\n", p.ParseRelease([]byte(name)).Collection, rls.ParseString(name).Collection)
	// Output:
	// "FOOTV" ""
}

func ExampleParser_ParseHint() {
	p := rls.NewParser()
	const name = "UEFA.Champions.League.05.06.2024.Arsenal.vs.Chelsea.1080p.WEB.h264-GRP"
	r := p.ParseRelease([]byte(name))
	h := p.ParseHint([]byte(name), rls.Hint{DayFirst: true})
	fmt.Printf("%d-%02d-%02d\n", r.Year, r.Month, r.Day)
	fmt.Printf("%d-%02d-%02d\n", h.Year, h.Month, h.Day)
	// Output:
	// 2024-05-06
	// 2024-06-05
}

func ExampleGroupOrigin() {
	for _, name := range []string{
		"Show.S01E02.1080p.WEB.H264-GRP",
		"[SubsPlease] Show - 04 (1080p) [ABCD1234].mkv",
		"Show.S25.720p.WEB-DL.x264-TBS",
		"Show - 05 (1080p x265 AAC Group)",
		"Show.S01E02.1080p.WEB.H264",
	} {
		r := rls.ParseString(name)
		fmt.Printf("%q %q\n", r.Group, r.GroupOrigin)
	}
	r := rls.ParseString("Akira.1988.1080p.BluRay.x264-D-Z0N3")
	fmt.Println(r.Group, r.GroupOrigin == rls.GroupSuffix, r.GroupLead)
	// Output:
	// "GRP" "suffix"
	// "SubsPlease" "bracket"
	// "TBS" "source"
	// "Group" "word"
	// "" ""
	// Z0N3 true D
}

func ExampleRelease_Unused() {
	r := rls.ParseString("Movie.2020.1080p.Foo.BluRay.x264-Moe-GRP")
	fmt.Printf("%q %q %q\n", r.Unused(), r.GroupLead, r.Group)
	// Output:
	// ["Foo" "Moe"] "Moe" "GRP"
}

func ExampleRelease_Format() {
	r := rls.ParseString("Show.S01E02.1080p.WEB.h264-GRP")
	// the name as given, each part as it is read, and the parts with what
	// they were read as
	fmt.Printf("%o\n%s\n%e\n", r, r, r)
	// Output:
	// Show.S01E02.1080p.WEB.h264-GRP
	// Show.S01E02.1080p.WEB.H.264-GRP
	// <Text:Show><Delim:.><Series:S01E02><Delim:.><Resolution:1080p><Delim:.><Source:WEB><Delim:.><Codec:H.264><Delim:-><Group:GRP>
}
