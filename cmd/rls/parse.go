package main

import (
	"bufio"
	"encoding/json"
	"io"
	"slices"
	"strings"

	"github.com/autobrr/rls"
	"github.com/spf13/cobra"
)

// newParseCmd returns the parse command.
func newParseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "parse [name ...]",
		Short: "Parse release names and write them as JSON Lines",
		Long: `Parses release names and writes each one to standard output as a JSON
object on its own line. Names are read from the arguments or, when there
are none, from standard input, one per line. Use -- before a name that
starts with a dash.`,
		Example: `  rls parse The.Matrix.1999.1080p.BluRay.x264-GROUP
  rls parse < names.txt`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(cmd.OutOrStdout(), cmd.InOrStdin(), args)
		},
	}
}

// release is the JSON form of a parsed release.
type release struct {
	Input  string        `json:"input"`
	Output releaseOutput `json:"output"`
}

type releaseOutput struct {
	Type string `json:"type"`

	Artist   string   `json:"artist"`
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle"`
	Alt      []string `json:"alt"`

	Platform string `json:"platform"`
	Arch     string `json:"arch"`

	Source     rls.Source     `json:"source"`
	Resolution rls.Resolution `json:"resolution"`
	FrameRate  string         `json:"framerate"`
	Collection string         `json:"collection"`

	Year    int `json:"year"`
	Month   int `json:"month"`
	Day     int `json:"day"`
	YearEnd int `json:"year_end"`

	HasSeason  bool            `json:"has_season"`
	Series     int             `json:"series"`
	Seasons    []int           `json:"seasons"`
	HasEpisode bool            `json:"has_episode"`
	Episode    int             `json:"episode"`
	Episodes   [][]int         `json:"episodes"`
	Numbering  numberingOutput `json:"numbering"`
	Version    string          `json:"version"`
	Disc       string          `json:"disc"`

	Codec        []rls.Codec      `json:"codec"`
	DynamicRange rls.DynamicRange `json:"dynamic_range"`
	BitDepth     string           `json:"bit_depth"`
	Audio        []string         `json:"audio"`
	Channels     string           `json:"channels"`
	Other        []string         `json:"other"`
	Cut          []string         `json:"cut"`
	Edition      []string         `json:"edition"`
	Language     []string         `json:"language"`

	Size        string    `json:"size"`
	Region      string    `json:"region"`
	Container   string    `json:"container"`
	Genre       string    `json:"genre"`
	ID          string    `json:"id"`
	Group       string    `json:"group"`
	GroupOrigin string    `json:"group_origin"`
	GroupLead   string    `json:"group_lead"`
	Meta        []string  `json:"meta"`
	Site        string    `json:"site"`
	Sum         string    `json:"sum"`
	Pass        string    `json:"pass"`
	Req         bool      `json:"req"`
	Ext         string    `json:"ext"`
	Flags       rls.Flags `json:"flags"`
	Repack      int       `json:"repack"`
	IsProper    bool      `json:"is_proper"`
	IsRepack    bool      `json:"is_repack"`
	Unused      []string  `json:"unused"`
}

// numberingOutput is the JSON form of the numbering of a release, field by
// field. Shape is what the numbering covers, which the fields give together.
type numberingOutput struct {
	Scheme   string     `json:"scheme"`
	Shape    string     `json:"shape"`
	Seasons  []int      `json:"seasons"`
	Episodes []epOutput `json:"episodes"`
	Alt      []epOutput `json:"alt"`
	Volume   int        `json:"volume"`
	Contents []string   `json:"contents"`
	Batch    bool       `json:"batch"`
}

// epOutput is the JSON form of one episode or range of episodes. Season is -1
// for an episode the name gives no season for.
type epOutput struct {
	Season int    `json:"season"`
	First  int    `json:"first"`
	Last   int    `json:"last"`
	Frac   int    `json:"frac"`
	Kind   string `json:"kind"`
}

func numberingToOutput(n rls.Numbering) numberingOutput {
	eps := func(v []rls.Ep) []epOutput {
		out := make([]epOutput, 0, len(v))
		for _, e := range v {
			out = append(out, epOutput{Season: e.Season, First: e.First, Last: e.Last, Frac: int(e.Frac), Kind: e.Kind.String()})
		}
		return out
	}
	return numberingOutput{
		Scheme:   n.Scheme.String(),
		Shape:    n.Shape().String(),
		Seasons:  orEmpty(n.Seasons),
		Episodes: eps(n.Episodes),
		Alt:      eps(n.Alt),
		Volume:   n.Volume,
		Contents: orEmpty(n.Contents),
		Batch:    n.Batch,
	}
}

// seasons returns the seasons of n in rising order, which is how the seasons
// key lists them.
func seasons(n rls.Numbering) []int {
	v := slices.Clone(n.Seasons)
	slices.Sort(v)
	return v
}

// episodes returns each season and episode of n once and in rising order,
// with the episodes inside a range, which is how the episodes key lists them.
// An episode the name gives no season for is in season 0 there.
func episodes(n rls.Numbering) [][]int {
	var v [][]int
	for season, episode := range n.All() {
		v = append(v, []int{max(season, 0), episode})
	}
	slices.SortFunc(v, slices.Compare[[]int])
	return slices.CompactFunc(v, slices.Equal[[]int])
}

func rlsToOutput(rel rls.Release) releaseOutput {
	series, hasSeason := rel.Numbering.Season()
	episode, hasEpisode := rel.Numbering.Episode()
	return releaseOutput{
		Artist:       rel.Artist,
		Type:         rel.Type.String(),
		Title:        rel.Title,
		Subtitle:     rel.Subtitle,
		Alt:          orEmpty(rel.Alt),
		Platform:     rel.Platform,
		Arch:         rel.Arch,
		Source:       rel.Source,
		Resolution:   rel.Resolution,
		FrameRate:    rel.FrameRate,
		Collection:   rel.Collection,
		Year:         rel.Year,
		Month:        rel.Month,
		Day:          rel.Day,
		YearEnd:      rel.YearEnd,
		HasSeason:    hasSeason,
		Series:       series,
		Seasons:      orEmpty(seasons(rel.Numbering)),
		HasEpisode:   hasEpisode,
		Episode:      episode,
		Episodes:     orEmpty(episodes(rel.Numbering)),
		Numbering:    numberingToOutput(rel.Numbering),
		Version:      rel.Version,
		Disc:         rel.Disc,
		Codec:        orEmpty(rel.Codec),
		DynamicRange: rel.DynamicRange,
		BitDepth:     rel.BitDepth,
		Audio:        orEmpty(rel.Audio),
		Channels:     rel.Channels,
		Other:        orEmpty(rel.Other),
		Cut:          orEmpty(rel.Cut),
		Edition:      orEmpty(rel.Edition),
		Language:     orEmpty(rel.Language),
		Size:         rel.Size,
		Region:       rel.Region,
		Container:    rel.Container,
		Genre:        rel.Genre,
		ID:           rel.ID,
		Group:        rel.Group,
		GroupOrigin:  rel.GroupOrigin.String(),
		GroupLead:    rel.GroupLead,
		Meta:         orEmpty(rel.Meta),
		Site:         rel.Site,
		Sum:          rel.Sum,
		Pass:         rel.Pass,
		Req:          rel.Req,
		Ext:          rel.Ext,
		Flags:        rel.Flags,
		Repack:       rel.Repack,
		IsProper:     rel.Flags.Has(rls.FlagProper),
		IsRepack:     rel.Repack != 0,
		Unused:       orEmpty(rel.Unused()),
	}
}

// orEmpty returns s, or an empty slice when s is nil, so the field is written
// as [] and not null.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// run parses each name in args, or each line read from r when args is empty,
// and writes the releases to w as JSON Lines.
func run(w io.Writer, r io.Reader, args []string) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	write := func(name string) error {
		// strip a UTF-8 byte order mark, as written by some Windows tools
		name = strings.TrimSpace(strings.TrimPrefix(name, "\ufeff"))
		if name == "" {
			return nil
		}
		rel := rls.ParseString(name)
		return enc.Encode(release{Input: name, Output: rlsToOutput(rel)})
	}
	if len(args) != 0 {
		for _, arg := range args {
			if err := write(arg); err != nil {
				return err
			}
		}
		return nil
	}
	s := bufio.NewScanner(r)
	for s.Scan() {
		if err := write(s.Text()); err != nil {
			return err
		}
	}
	return s.Err()
}
