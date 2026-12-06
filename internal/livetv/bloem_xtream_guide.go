package livetv

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

const (
	GuideSourceXtream  = "xtream"
	xtreamXMLLimit     = 64 << 20
	xtreamProgramLimit = 250000
)

var (
	xtreamSeasonEpRE         = regexp.MustCompile(`(?i)\bS(\d{1,2})\s*E(\d{1,3})\b`)
	xtreamAltEpRE            = regexp.MustCompile(`(?i)\b(\d{1,2})x(\d{1,3})\b`)
	xtreamWordEpRE           = regexp.MustCompile(`(?i)\b(?:episode|ep\.?)\s*(\d{1,4})\b`)
	xtreamWordSeasonRE       = regexp.MustCompile(`(?i)\bseason\s*(\d{1,2})\b`)
	xtreamTrailingEpMarkerRE = regexp.MustCompile(`(?i)(?:\s*[-:|/]\s*|\s+)(?:S\d{1,2}\s*E\d{1,3}|\d{1,2}x\d{1,3}|(?:episode|ep\.?)\s*\d{1,4}|season\s*\d{1,2})(?:\b.*)?$`)
	xtreamMovieYearRE        = regexp.MustCompile(`\((?:19|20)\d{2}\)\s*$`)
)

type xtreamXMLIcon struct {
	Src string `xml:"src,attr"`
}

type xtreamXMLEpisode struct {
	System string `xml:"system,attr"`
	Value  string `xml:",chardata"`
}

type xtreamXMLChannel struct {
	ID    string          `xml:"id,attr"`
	Icons []xtreamXMLIcon `xml:"icon"`
}

type xtreamXMLProgramme struct {
	Channel     string             `xml:"channel,attr"`
	Start       string             `xml:"start,attr"`
	Stop        string             `xml:"stop,attr"`
	Title       []xtreamXMLText    `xml:"title"`
	Subtitle    []xtreamXMLText    `xml:"sub-title"`
	Description []xtreamXMLText    `xml:"desc"`
	Categories  []string           `xml:"category"`
	Episodes    []xtreamXMLEpisode `xml:"episode-num"`
	Icons       []xtreamXMLIcon    `xml:"icon"`
	New         *struct{}          `xml:"new"`
	Premiere    *struct{}          `xml:"premiere"`
	Previous    *struct{}          `xml:"previously-shown"`
	Live        *struct{}          `xml:"live"`
}

type xtreamXMLText struct {
	Lang  string `xml:"lang,attr"`
	Value string `xml:",chardata"`
}

func xtreamText(values []xtreamXMLText) string {
	for _, value := range values {
		if strings.EqualFold(value.Lang, "en") && strings.TrimSpace(value.Value) != "" {
			return strings.TrimSpace(value.Value)
		}
	}
	for _, value := range values {
		if strings.TrimSpace(value.Value) != "" {
			return strings.TrimSpace(value.Value)
		}
	}
	return ""
}

func xtreamXMLTime(value string) (time.Time, error) {
	value = strings.Join(strings.Fields(value), " ")
	for _, layout := range []string{"20060102150405 -0700", "20060102150405-0700", "20060102150405"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, errors.New("Xtream XMLTV programme has an invalid timestamp") //nolint:staticcheck // ST1005: "Xtream" is a product name
}

func xtreamEpisodeIndex(value string) *int {
	value, _, _ = strings.Cut(strings.TrimSpace(value), "/")
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 || n >= 100000 {
		return nil
	}
	n++
	return &n
}

func xtreamSafeIconURL(icons []xtreamXMLIcon) string {
	for _, icon := range icons {
		src := strings.TrimSpace(icon.Src)
		if src == "" || len(src) > 2048 {
			continue
		}
		if err := ValidatePublicMediaFetchURL(src); err != nil {
			continue
		}
		return src
	}
	return ""
}

func xtreamHasEpisodeMarker(title, subtitle string, episodes []xtreamXMLEpisode) bool {
	for _, text := range []string{title, subtitle} {
		if xtreamMatchesEpisodeMarker(text) {
			return true
		}
	}
	for _, ep := range episodes {
		val := strings.TrimSpace(ep.Value)
		if val == "" {
			continue
		}
		if xtreamMatchesEpisodeMarker(val) {
			return true
		}
		if strings.EqualFold(strings.TrimSpace(ep.System), "dd_progid") {
			upper := strings.ToUpper(val)
			if strings.HasPrefix(upper, "EP") || strings.HasPrefix(upper, "SH") {
				return true
			}
		}
	}
	return false
}

func xtreamMatchesEpisodeMarker(text string) bool {
	if text == "" {
		return false
	}
	return xtreamSeasonEpRE.MatchString(text) ||
		xtreamAltEpRE.MatchString(text) ||
		xtreamWordEpRE.MatchString(text) ||
		xtreamWordSeasonRE.MatchString(text)
}

func xtreamIsNonSeriesCategory(categories []string) bool {
	for _, cat := range categories {
		switch strings.ToLower(strings.TrimSpace(cat)) {
		case "movie", "movies", "film", "films", "feature film", "cinema",
			"news", "newscast", "weather", "breaking news", "news bulletin",
			"local news", "national news", "world news",
			"special", "sports event", "live sports", "pay-per-view", "ppv":
			return true
		}
	}
	return false
}

func xtreamLooksLikeNewsOrMovieTitle(title string) bool {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return false
	}
	if xtreamMovieYearRE.MatchString(trimmed) {
		return true
	}
	fields := strings.Fields(strings.ToLower(trimmed))
	if len(fields) > 0 {
		first := strings.Trim(fields[0], ".,:;!?()[]\"'")
		last := strings.Trim(fields[len(fields)-1], ".,:;!?()[]\"'")
		if first == "news" || last == "news" || last == "newscast" || last == "weather" {
			return true
		}
	}
	return false
}

func xtreamNormalizeSeriesID(title string) string {
	base := strings.TrimSpace(xtreamTrailingEpMarkerRE.ReplaceAllString(strings.TrimSpace(title), ""))
	if base == "" {
		base = strings.TrimSpace(title)
	}
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(base) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevDash = false
		} else if b.Len() > 0 && !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return ""
	}
	return "xtream-series:" + slug
}

// xtreamGuideSkips counts in-window programmes for mapped channels that were
// dropped because the entry itself is invalid. Messy IPTV feeds routinely
// contain such entries; they must not prevent the valid ones from publishing.
type xtreamGuideSkips struct {
	InvalidTimestamp    int
	InvalidDuration     int
	MissingTitle        int
	OversizedMetadata   int
	ConflictingIdentity int
}

func (k xtreamGuideSkips) Total() int {
	return k.InvalidTimestamp + k.InvalidDuration + k.MissingTitle + k.OversizedMetadata + k.ConflictingIdentity
}

// String summarizes counts only; it never contains provider data.
func (k xtreamGuideSkips) String() string {
	parts := []string{}
	for _, reason := range []struct {
		n    int
		name string
	}{
		{k.InvalidTimestamp, "invalid timestamp"},
		{k.InvalidDuration, "invalid duration"},
		{k.MissingTitle, "missing title"},
		{k.OversizedMetadata, "oversized metadata"},
		{k.ConflictingIdentity, "conflicting duplicate"},
	} {
		if reason.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", reason.n, reason.name))
		}
	}
	return strings.Join(parts, ", ")
}

// parseXtreamGuide returns the valid programmes overlapping [from, to) for
// the enabled channels. Only structural problems (not XMLTV, malformed or
// oversized document, entity declarations, hard limits) fail the parse;
// invalid individual programmes are skipped and counted.
func parseXtreamGuide(reader io.Reader, sourceID string, channels []Channel, from, to time.Time) ([]Program, xtreamGuideSkips, error) {
	programs, _, skipped, err := parseXtreamGuideWithIcons(reader, sourceID, channels, from, to)
	return programs, skipped, err
}

type xtreamProgrammeIdentity struct {
	title string
	stop  time.Time
}

type xtreamGuideState struct {
	sourceID         string
	from, to         time.Time
	stations         map[string][]Channel
	programs         []Program
	programNonSeries []bool
	stationIcons     map[string]string
	seen             map[string]xtreamProgrammeIdentity
	skipped          xtreamGuideSkips
	entries          int
}

func indexXtreamStations(channels []Channel) map[string][]Channel {
	stations := map[string][]Channel{}
	for _, channel := range channels {
		if !channel.Enabled {
			continue
		}
		station := channel.GuideStationID
		if station == "" {
			station = channel.Number
		}
		if station != "" {
			stations[station] = append(stations[station], channel)
		}
	}
	return stations
}

func openXtreamXMLReader(reader io.Reader) (*bufio.Reader, *io.LimitedReader, *io.LimitedReader, func(), error) {
	rawLimited := &io.LimitedReader{R: reader, N: xtreamXMLLimit + 1}
	rawBuffered := bufio.NewReader(rawLimited)
	limited := rawLimited
	buffered := rawBuffered
	cleanup := func() {}
	if magic, _ := rawBuffered.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(rawBuffered)
		if err != nil {
			return nil, nil, nil, cleanup, errors.New("Xtream XMLTV feed is malformed or exceeds its size limit") //nolint:staticcheck // ST1005: "Xtream" is a product name
		}
		cleanup = func() { _ = gz.Close() }
		limited = &io.LimitedReader{R: gz, N: xtreamXMLLimit + 1}
		buffered = bufio.NewReader(limited)
	}
	if prefix, _ := buffered.Peek(3); string(prefix) == "\xef\xbb\xbf" {
		_, _ = buffered.Discard(3)
	}
	return buffered, limited, rawLimited, cleanup, nil
}

func (s *xtreamGuideState) decodeChannelElement(decoder *xml.Decoder, start *xml.StartElement) error {
	s.entries++
	if s.entries > 1000000 {
		return errors.New("Xtream XMLTV entry limit exceeded") //nolint:staticcheck // ST1005: "Xtream" is a product name
	}
	var chEntry xtreamXMLChannel
	if err := decoder.DecodeElement(&chEntry, start); err != nil {
		return errors.New("Xtream XMLTV feed is malformed") //nolint:staticcheck // ST1005: "Xtream" is a product name
	}
	if chID := strings.TrimSpace(chEntry.ID); chID != "" {
		if icon := xtreamSafeIconURL(chEntry.Icons); icon != "" {
			if _, exists := s.stationIcons[chID]; !exists {
				s.stationIcons[chID] = icon
			}
		}
	}
	return nil
}

func (s *xtreamGuideState) decodeProgrammeElement(decoder *xml.Decoder, start *xml.StartElement) error {
	s.entries++
	if s.entries > 1000000 {
		return errors.New("Xtream XMLTV entry limit exceeded") //nolint:staticcheck // ST1005: "Xtream" is a product name
	}
	var entry xtreamXMLProgramme
	if err := decoder.DecodeElement(&entry, start); err != nil {
		return errors.New("Xtream XMLTV programme is malformed") //nolint:staticcheck // ST1005: "Xtream" is a product name
	}
	matches := s.stations[entry.Channel]
	if len(matches) == 0 {
		return nil
	}
	return s.appendProgrammeMatches(entry, matches)
}

func (s *xtreamGuideState) appendProgrammeMatches(entry xtreamXMLProgramme, matches []Channel) error {
	start, startErr := xtreamXMLTime(entry.Start)
	stop, stopErr := xtreamXMLTime(entry.Stop)
	if startErr != nil || stopErr != nil {
		if (startErr == nil && !start.Before(s.to)) || (stopErr == nil && !stop.After(s.from)) {
			return nil
		}
		s.skipped.InvalidTimestamp++
		return nil
	}
	if !start.Before(s.to) || !stop.After(s.from) {
		return nil
	}
	if !stop.After(start) || stop.Sub(start) > 48*time.Hour {
		s.skipped.InvalidDuration++
		return nil
	}
	title, subtitle, description := xtreamText(entry.Title), xtreamText(entry.Subtitle), xtreamText(entry.Description)
	if title == "" {
		s.skipped.MissingTitle++
		return nil
	}
	if xtreamProgrammeOversized(title, subtitle, description, entry.Categories) {
		s.skipped.OversizedMetadata++
		return nil
	}
	if s.hasConflictingIdentity(matches, start, stop, title) {
		s.skipped.ConflictingIdentity++
		return nil
	}
	return s.recordMatchedPrograms(entry, matches, start, stop, title, subtitle, description)
}

func xtreamProgrammeOversized(title, subtitle, description string, categories []string) bool {
	if len(title) > 1024 || len(subtitle) > 1024 || len(description) > 16384 || len(categories) > 32 {
		return true
	}
	for _, category := range categories {
		if len(category) > 256 {
			return true
		}
	}
	return false
}

func (s *xtreamGuideState) hasConflictingIdentity(matches []Channel, start, stop time.Time, title string) bool {
	for _, channel := range matches {
		id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("bloem-xtream-program:"+s.sourceID+":"+channel.ID+":"+start.Format(time.RFC3339))).String()
		if prior, exists := s.seen[id]; exists && (prior.title != title || !prior.stop.Equal(stop)) {
			return true
		}
	}
	return false
}

func (s *xtreamGuideState) recordMatchedPrograms(entry xtreamXMLProgramme, matches []Channel, start, stop time.Time, title, subtitle, description string) error {
	imageURL := xtreamSafeIconURL(entry.Icons)
	nonSeries := xtreamIsNonSeriesCategory(entry.Categories) || xtreamLooksLikeNewsOrMovieTitle(title)
	for _, channel := range matches {
		id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("bloem-xtream-program:"+s.sourceID+":"+channel.ID+":"+start.Format(time.RFC3339))).String()
		if _, exists := s.seen[id]; exists {
			continue
		}
		if len(s.programs) >= xtreamProgramLimit {
			return errors.New("Xtream XMLTV programme limit exceeded") //nolint:staticcheck // ST1005: "Xtream" is a product name
		}
		s.seen[id] = xtreamProgrammeIdentity{title: title, stop: stop}
		program := buildXtreamProgram(id, channel.ID, s.sourceID, entry, start, stop, title, subtitle, description, imageURL, nonSeries)
		s.programs = append(s.programs, program)
		s.programNonSeries = append(s.programNonSeries, nonSeries)
	}
	return nil
}

func buildXtreamProgram(id, channelID, sourceID string, entry xtreamXMLProgramme, start, stop time.Time, title, subtitle, description, imageURL string, nonSeries bool) Program {
	program := Program{
		ID: id, ChannelID: channelID, SourceID: sourceID, ExternalID: id,
		Start: start, Stop: stop, Title: title, Subtitle: subtitle,
		Description: description, Genres: entry.Categories, ImageURL: imageURL,
		IsNew:  (entry.New != nil || entry.Premiere != nil) && entry.Previous == nil,
		IsLive: entry.Live != nil,
	}
	for _, episode := range entry.Episodes {
		if episode.System != "xmltv_ns" {
			continue
		}
		parts := strings.Split(episode.Value, ".")
		if len(parts) > 0 {
			program.Season = xtreamEpisodeIndex(parts[0])
		}
		if len(parts) > 1 {
			program.Episode = xtreamEpisodeIndex(parts[1])
		}
		break
	}
	hasEpisode := program.Season != nil || program.Episode != nil || xtreamHasEpisodeMarker(title, subtitle, entry.Episodes)
	if hasEpisode || (subtitle != "" && !nonSeries) {
		program.SeriesID = xtreamNormalizeSeriesID(title)
	}
	return program
}

func assignRecurringXtreamSeriesIDs(programs []Program, programNonSeries []bool) {
	type recurringKey struct {
		channelID string
		seriesID  string
	}
	recurringIndices := map[recurringKey][]int{}
	for i := range programs {
		if programs[i].SeriesID != "" || programNonSeries[i] {
			continue
		}
		sid := xtreamNormalizeSeriesID(programs[i].Title)
		if sid == "" {
			continue
		}
		key := recurringKey{channelID: programs[i].ChannelID, seriesID: sid}
		recurringIndices[key] = append(recurringIndices[key], i)
	}
	for key, idxs := range recurringIndices {
		if len(idxs) >= 2 {
			for _, idx := range idxs {
				programs[idx].SeriesID = key.seriesID
			}
		}
	}
}

// parseXtreamGuideWithIcons parses an XMLTV stream (plain or gzip-compressed
// with zip-bomb protection) and returns matched programmes plus validated
// channel icon URLs keyed by Channel.ID.
func parseXtreamGuideWithIcons(reader io.Reader, sourceID string, channels []Channel, from, to time.Time) ([]Program, map[string]string, xtreamGuideSkips, error) {
	state := &xtreamGuideState{
		sourceID:     sourceID,
		from:         from,
		to:           to,
		stations:     indexXtreamStations(channels),
		programs:     []Program{},
		stationIcons: map[string]string{},
		seen:         map[string]xtreamProgrammeIdentity{},
	}
	buffered, limited, rawLimited, cleanup, err := openXtreamXMLReader(reader)
	if err != nil {
		return nil, nil, state.skipped, err
	}
	defer cleanup()
	decoder := xml.NewTokenDecoder(&xtreamXMLTokens{decoder: xml.NewDecoder(buffered)})
	root, closed := false, false
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, state.skipped, errors.New("Xtream XMLTV feed is malformed or exceeds its size limit") //nolint:staticcheck // ST1005: "Xtream" is a product name
		}
		switch value := token.(type) {
		case xml.CharData:
			if strings.TrimSpace(string(value)) != "" {
				return nil, nil, state.skipped, errors.New("Xtream XMLTV feed contains unexpected text") //nolint:staticcheck // ST1005: "Xtream" is a product name
			}
		case xml.StartElement:
			if !root {
				if value.Name.Local != "tv" {
					return nil, nil, state.skipped, errors.New("Xtream provider did not return XMLTV") //nolint:staticcheck // ST1005: "Xtream" is a product name
				}
				root = true
				continue
			}
			if closed {
				return nil, nil, state.skipped, errors.New("Xtream XMLTV feed has multiple roots") //nolint:staticcheck // ST1005: "Xtream" is a product name
			}
			switch value.Name.Local {
			case "channel":
				if err := state.decodeChannelElement(decoder, &value); err != nil {
					return nil, nil, state.skipped, err
				}
			case "programme":
				if err := state.decodeProgrammeElement(decoder, &value); err != nil {
					return nil, nil, state.skipped, err
				}
			default:
				if err := decoder.Skip(); err != nil {
					return nil, nil, state.skipped, errors.New("Xtream XMLTV feed is malformed") //nolint:staticcheck // ST1005: "Xtream" is a product name
				}
			}
		case xml.EndElement:
			if value.Name.Local != "tv" || !root || closed {
				return nil, nil, state.skipped, errors.New("Xtream XMLTV feed is malformed") //nolint:staticcheck // ST1005: "Xtream" is a product name
			}
			closed = true
		}
	}
	if !root || !closed || limited.N <= 0 || rawLimited.N <= 0 {
		return nil, nil, state.skipped, errors.New("Xtream XMLTV feed is incomplete or exceeds its size limit") //nolint:staticcheck // ST1005: "Xtream" is a product name
	}
	assignRecurringXtreamSeriesIDs(state.programs, state.programNonSeries)
	channelIcons := map[string]string{}
	for station, icon := range state.stationIcons {
		for _, channel := range state.stations[station] {
			channelIcons[channel.ID] = icon
		}
	}
	return state.programs, channelIcons, state.skipped, nil
}

// Guard tokens even inside DecodeElement/Skip; nested declarations must not
// slip through an ignored channel element. encoding/xml never fetches external
// DTDs, and no Entity map or network-capable CharsetReader is installed.
type xtreamXMLTokens struct {
	decoder       *xml.Decoder
	root, doctype bool
}

func (t *xtreamXMLTokens) Token() (xml.Token, error) {
	token, err := t.decoder.Token()
	if err != nil {
		return nil, err
	}
	switch value := token.(type) {
	case xml.StartElement:
		t.root = true
	case xml.Directive:
		fields := strings.Fields(string(value))
		if t.root || t.doctype || len(fields) < 2 || fields[0] != "DOCTYPE" || fields[1] != "tv" || strings.Contains(string(value), "[") {
			return nil, errors.New("Xtream XMLTV entity declarations are not accepted") //nolint:staticcheck // ST1005: "Xtream" is a product name
		}
		t.doctype = true
	}
	return token, nil
}

func (s *Service) prepareXtreamGuideConfig(ctx context.Context, source *GuideSource, cfg map[string]string) error {
	if _, err := s.xtreamStore(); err != nil {
		return err
	}
	id := strings.TrimSpace(cfg["tuner_id"])
	tuner, err := s.store.GetTuner(ctx, id)
	if err != nil {
		return err
	}
	if tuner == nil || tuner.Type != TunerTypeXtream {
		return fmt.Errorf("%w: choose a configured Xtream provider", ErrInvalidArgument)
	}
	// Never copy provider credentials or arbitrary upstream URLs into public
	// guide-source configuration, even when converting an older source kind.
	source.Config = map[string]string{"tuner_id": id}
	if strings.TrimSpace(source.DisplayName) == "" {
		source.DisplayName = "Xtream guide"
	}
	return nil
}

func (s *Service) syncXtreamGuide(ctx context.Context, source *GuideSource, version string) error {
	tunerID := source.Config["tuner_id"]
	tuner, err := s.store.GetTuner(ctx, tunerID)
	if err != nil {
		return err
	}
	if tuner == nil || tuner.Type != TunerTypeXtream {
		return ErrNotFound
	}
	client, err := s.xtreamClientForTuner(ctx, tuner)
	if err != nil {
		return err
	}
	channels, err := s.store.ListChannels(ctx, tunerID)
	if err != nil {
		return err
	}
	body, err := client.openEPG(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	now := s.now()
	from, to := now.Add(-6*time.Hour), now.Add(48*time.Hour)
	programs, channelIcons, skipped, err := parseXtreamGuideWithIcons(body, source.ID, channels, from, to)
	if err != nil {
		// A body read cut by the sync deadline surfaces as a parse error.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	if skipped.Total() > 0 {
		// One summarized warning per sync; counts only, never provider data.
		slog.WarnContext(ctx, "livetv xtream guide skipped invalid programmes",
			"guide_source_id", source.ID, "skipped", skipped.Total(), "published", len(programs),
			"invalid_timestamp", skipped.InvalidTimestamp, "invalid_duration", skipped.InvalidDuration,
			"missing_title", skipped.MissingTitle, "oversized_metadata", skipped.OversizedMetadata,
			"conflicting_duplicate", skipped.ConflictingIdentity)
	}
	if len(programs) == 0 {
		if skipped.Total() > 0 {
			return fmt.Errorf("Xtream guide has no valid programmes in the current two-day window (skipped %s)", skipped) //nolint:staticcheck // ST1005: "Xtream" is a product name
		}
		return errors.New("Xtream guide has no matching programmes in the current two-day window") //nolint:staticcheck // ST1005: "Xtream" is a product name
	}
	store, err := s.xtreamStore()
	if err != nil {
		return err
	}
	if err := store.replaceXtreamPrograms(ctx, source, version, channels, programs, from, to); err != nil {
		return err
	}
	for _, ch := range channels {
		if !ch.Enabled || strings.TrimSpace(ch.LogoURL) != "" {
			continue
		}
		logo := channelIcons[ch.ID]
		if logo == "" {
			continue
		}
		logoCopy := logo
		if _, err := s.store.UpdateChannel(ctx, ch.ID, ChannelPatch{LogoURL: &logoCopy}); err != nil {
			slog.WarnContext(ctx, "livetv xtream channel logo update failed", "channel_id", ch.ID, "error", err)
		}
	}
	return nil
}
