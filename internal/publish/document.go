// Package publish keeps external results sites up to date. It builds one
// Document from what the event has made public, and a Worker hands that document
// to each enabled Target whenever the outbox says something changed.
package publish

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/playoff"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

// Match statuses, as the Scoreboard sync format names them.
const (
	StatusScheduled = "scheduled"
	StatusCompleted = "completed"
)

// Scoreboard playoff type IDs. Both formats are cut from a 16-alliance template.
const (
	PlayoffTypeSingle = "single_elim_16"
	PlayoffTypeDouble = "double_elim_16"
)

// Document is everything the event has made public, ready to upload. Content
// follows the Scoreboard sync format (spec/schemas/sync.schema.json in the
// Scoreboard repository) field for field; Event carries what other sites need.
type Document struct {
	Event   EventInfo
	Content Content
}

// EventInfo describes the event a Document belongs to.
type EventInfo struct {
	Key      string
	Name     string
	SeasonID string
	// Year is the competition year, from a season ID like "frc2026", or the
	// current year for seasons without one.
	Year           int
	RankingColumns []season.RankingColumn
	// PlayoffFormat is empty before playoffs are generated.
	PlayoffFormat playoff.Format
	// TBAPlayoffType is The Blue Alliance's bracket type, or nil where TBA has none.
	TBAPlayoffType *int
}

// Content is the part of a Document that is uploaded to Scoreboard as is.
type Content struct {
	// PlayoffType is nil until playoffs are generated.
	PlayoffType *string    `json:"playoffType"`
	Teams       []Team     `json:"teams"`
	Matches     []Match    `json:"matches"`
	Rankings    []Ranking  `json:"rankings"`
	Alliances   []Alliance `json:"alliances"`
	Awards      []Award    `json:"awards"`
}

// Team is a participating team.
type Team struct {
	Number     int    `json:"number"`
	Name       string `json:"name"`
	Nickname   string `json:"nickname,omitempty"`
	SchoolName string `json:"schoolName,omitempty"`
	City       string `json:"city,omitempty"`
	StateProv  string `json:"stateProv,omitempty"`
	Country    string `json:"country,omitempty"`
	RobotName  string `json:"robotName,omitempty"`
	RookieYear int    `json:"rookieYear,omitempty"`
}

// Match is a published qualification or playoff match.
type Match struct {
	// Key follows TBA: qm12, sf7m1, f1m2.
	Key             string         `json:"key"`
	Status          string         `json:"status"`
	DisplayName     string         `json:"displayName,omitempty"`
	ScheduledTime   string         `json:"scheduledTime,omitempty"`
	ActualStartTime string         `json:"actualStartTime,omitempty"`
	PostResultTime  string         `json:"postResultTime,omitempty"`
	Alliances       MatchAlliances `json:"alliances"`
	// Winner is "red", "blue" or "tie" once completed.
	Winner         string     `json:"winner,omitempty"`
	ScoreBreakdown *Breakdown `json:"scoreBreakdown,omitempty"`

	// Not part of the Scoreboard format.
	Type     field.MatchType `json:"-"`
	Number   int             `json:"-"`
	SetKey   string          `json:"-"`
	SetMatch int             `json:"-"`
	// ScheduledAt is ScheduledTime as a time, zero when the match has no time.
	ScheduledAt time.Time `json:"-"`
}

// MatchAlliances holds both sides of a match.
type MatchAlliances struct {
	Red  MatchAlliance `json:"red"`
	Blue MatchAlliance `json:"blue"`
}

// MatchAlliance is one side of a match.
type MatchAlliance struct {
	// AllianceSeed is set in playoffs once the alliance is known.
	AllianceSeed int `json:"allianceSeed,omitempty"`
	// Teams is empty for a playoff match whose alliance is not yet known.
	Teams       []int `json:"teams"`
	Surrogates  []int `json:"surrogates,omitempty"`
	DQs         []int `json:"dqs,omitempty"`
	YellowCards []int `json:"yellowCards,omitempty"`
	RedCards    []int `json:"redCards,omitempty"`
	// Score is nil until the match is completed.
	Score *int `json:"score"`
}

// Breakdown is each alliance's score details in the season's upload format.
type Breakdown struct {
	Red  map[string]any `json:"red"`
	Blue map[string]any `json:"blue"`
}

// Ranking is a team's qualification standing.
type Ranking struct {
	Rank          int     `json:"rank"`
	Team          int     `json:"team"`
	Played        int     `json:"played"`
	RankingPoints int     `json:"rankingPoints"`
	RankingScore  float64 `json:"rankingScore"`
	// Values are keyed by the season's ranking column keys.
	Values map[string]float64 `json:"values"`
	Wins   int                `json:"wins"`
	Losses int                `json:"losses"`
	Ties   int                `json:"ties"`
	DQs    int                `json:"dqs"`
}

// Alliance is a playoff alliance. Picks start with the captain.
type Alliance struct {
	Seed  int   `json:"seed"`
	Picks []int `json:"picks"`
	// Backup is the first backup team called in, if any. Scoreboard keeps one
	// backup per alliance; any further backups are listed after the picks.
	Backup int `json:"backup,omitempty"`
}

// Award is a published award.
type Award struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Team   int    `json:"team,omitempty"`
	Person string `json:"person,omitempty"`
}

// Build reads the published state in one transaction, so the document is never
// half old and half new. Only posted results count, so it never contains anything
// the public cannot already see.
func Build(ctx context.Context, db *sql.DB) (Document, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Document{}, err
	}
	defer tx.Rollback()
	return build(ctx, tx)
}

func build(ctx context.Context, tx *sql.Tx) (Document, error) {
	settings, err := event.GetSettings(ctx, tx)
	if err != nil {
		return Document{}, err
	}
	rules, err := results.LoadRules(ctx, tx)
	if err != nil {
		return Document{}, err
	}
	doc := Document{Event: EventInfo{
		Key:            settings.EventKey,
		Name:           settings.Name,
		SeasonID:       settings.SeasonID,
		Year:           SeasonYear(settings.SeasonID),
		RankingColumns: rules.Game.Info().RankingColumns,
	}}
	bracket, format, err := results.StoredBracket(ctx, tx)
	if err != nil {
		return Document{}, err
	}
	if bracket != nil {
		doc.Event.PlayoffFormat = format
		doc.Event.TBAPlayoffType = bracket.TBAPlayoffType
		playoffType := PlayoffTypeSingle
		if format == playoff.FormatDouble {
			playoffType = PlayoffTypeDouble
		}
		doc.Content.PlayoffType = &playoffType
	}
	if doc.Content.Teams, err = buildTeams(ctx, tx); err != nil {
		return Document{}, err
	}
	if doc.Content.Matches, err = buildMatches(ctx, tx, rules); err != nil {
		return Document{}, err
	}
	if doc.Content.Rankings, err = buildRankings(ctx, tx); err != nil {
		return Document{}, err
	}
	if doc.Content.Alliances, err = buildAlliances(ctx, tx); err != nil {
		return Document{}, err
	}
	if doc.Content.Awards, err = buildAwards(ctx, tx); err != nil {
		return Document{}, err
	}
	return doc, nil
}

// SeasonYear reads the competition year from a season ID such as "frc2026", or
// returns the current year for seasons without one.
func SeasonYear(seasonID string) int {
	digits := strings.TrimLeft(seasonID, "abcdefghijklmnopqrstuvwxyz")
	if year, err := strconv.Atoi(digits); err == nil && year >= 1992 {
		return year
	}
	return time.Now().Year()
}

func buildTeams(ctx context.Context, tx *sql.Tx) ([]Team, error) {
	teams, err := event.ListTeams(ctx, tx)
	if err != nil {
		return nil, err
	}
	published := make([]Team, 0, len(teams))
	for _, team := range teams {
		name := strings.TrimSpace(team.Name)
		if name == "" {
			name = fmt.Sprintf("Team %d", team.Number)
		}
		published = append(published, Team{
			Number: team.Number, Name: name, Nickname: team.Nickname, SchoolName: team.SchoolName,
			City: team.City, StateProv: team.StateProv, Country: team.Country,
			RobotName: team.RobotName, RookieYear: team.RookieYear,
		})
	}
	return published, nil
}

// buildMatches lists the qualification and playoff matches the public can see:
// those whose schedule has been activated, without hidden spare playoff matches.
func buildMatches(ctx context.Context, tx *sql.Tx, rules scoring.Rules) ([]Match, error) {
	var published []Match
	for _, matchType := range []field.MatchType{field.MatchQualification, field.MatchPlayoff} {
		active, err := event.LevelActive(ctx, tx, matchType)
		if err != nil {
			return nil, err
		}
		if !active {
			continue
		}
		matches, err := event.ListMatches(ctx, tx, matchType)
		if err != nil {
			return nil, err
		}
		for _, match := range matches {
			if match.Hidden {
				continue
			}
			result, err := results.PublishedResult(ctx, tx, match.Key)
			if err != nil {
				return nil, err
			}
			built, err := buildMatch(match, result, rules)
			if err != nil {
				return nil, fmt.Errorf("match %s: %w", match.Key, err)
			}
			published = append(published, built)
		}
	}
	if published == nil {
		published = []Match{}
	}
	return published, nil
}

func buildMatch(match event.Match, result *results.Result, rules scoring.Rules) (Match, error) {
	built := Match{
		Key: match.Key, Status: StatusScheduled, DisplayName: match.Label,
		Type: match.Type, Number: match.Number, SetKey: match.SetKey, SetMatch: match.SetMatch,
	}
	if match.ScheduledTime > 0 {
		built.ScheduledAt = time.Unix(match.ScheduledTime, 0).UTC()
		built.ScheduledTime = built.ScheduledAt.Format(time.RFC3339)
	}
	teams, surrogates := match.Teams, match.Surrogates
	if result != nil {
		// A played match shows who actually played.
		teams, surrogates = result.Teams, result.Surrogates
	}
	built.Alliances.Red = side(teams[:3], surrogates[:3])
	built.Alliances.Blue = side(teams[3:], surrogates[3:])
	if match.Type == field.MatchPlayoff {
		// A playoff side without teams yet has no alliance either.
		if len(built.Alliances.Red.Teams) > 0 {
			built.Alliances.Red.AllianceSeed = match.RedSeed
		}
		if len(built.Alliances.Blue.Teams) > 0 {
			built.Alliances.Blue.AllianceSeed = match.BlueSeed
		}
	}
	if result == nil || match.Winner == "" {
		return built, nil
	}

	totals, err := rules.Totals(result.Doc)
	if err != nil {
		return Match{}, err
	}
	includeRP := match.Type == field.MatchQualification
	red, err := rules.Breakdown(result.Doc, scoring.Red, includeRP)
	if err != nil {
		return Match{}, err
	}
	blue, err := rules.Breakdown(result.Doc, scoring.Blue, includeRP)
	if err != nil {
		return Match{}, err
	}
	built.Status = StatusCompleted
	built.Winner = match.Winner
	built.ScoreBreakdown = &Breakdown{Red: red, Blue: blue}
	redScore, blueScore := totals.Red.Score, totals.Blue.Score
	built.Alliances.Red.Score, built.Alliances.Blue.Score = &redScore, &blueScore
	addCards(&built.Alliances.Red, result.Doc.Cards)
	addCards(&built.Alliances.Blue, result.Doc.Cards)
	if result.StartedAt > 0 {
		built.ActualStartTime = time.Unix(result.StartedAt, 0).UTC().Format(time.RFC3339)
	}
	if result.PostedAt > 0 {
		built.PostResultTime = time.Unix(result.PostedAt, 0).UTC().Format(time.RFC3339)
	}
	return built, nil
}

// side lists one alliance's teams; empty stations are left out.
func side(teams []int, surrogates []bool) MatchAlliance {
	alliance := MatchAlliance{Teams: []int{}}
	for i, team := range teams {
		if team == 0 {
			continue
		}
		alliance.Teams = append(alliance.Teams, team)
		if surrogates[i] {
			alliance.Surrogates = append(alliance.Surrogates, team)
		}
	}
	return alliance
}

// addCards records the cards of an alliance's teams. A red card disqualifies the
// team from the match, as does a direct disqualification.
func addCards(alliance *MatchAlliance, cards map[string]scoring.Card) {
	for _, team := range alliance.Teams {
		switch cards[strconv.Itoa(team)] {
		case scoring.CardYellow:
			alliance.YellowCards = append(alliance.YellowCards, team)
		case scoring.CardRed:
			alliance.RedCards = append(alliance.RedCards, team)
			alliance.DQs = append(alliance.DQs, team)
		case scoring.CardDQ:
			alliance.DQs = append(alliance.DQs, team)
		}
	}
}

func buildRankings(ctx context.Context, tx *sql.Tx) ([]Ranking, error) {
	rankings, err := results.ListRankings(ctx, tx)
	if err != nil {
		return nil, err
	}
	published := make([]Ranking, 0, len(rankings))
	for _, ranking := range rankings {
		values := make(map[string]float64, len(ranking.Averages))
		for key, value := range ranking.Averages {
			values[key] = value
		}
		published = append(published, Ranking{
			Rank: ranking.Rank, Team: ranking.Team, Played: ranking.Played,
			RankingPoints: ranking.RankingPoints, RankingScore: ranking.RankingScore, Values: values,
			Wins: ranking.Wins, Losses: ranking.Losses, Ties: ranking.Ties, DQs: ranking.Disqualifications,
		})
	}
	return published, nil
}

func buildAlliances(ctx context.Context, tx *sql.Tx) ([]Alliance, error) {
	alliances, err := event.ListAlliances(ctx, tx)
	if err != nil {
		return nil, err
	}
	published := make([]Alliance, 0, len(alliances))
	for _, alliance := range alliances {
		built := Alliance{Seed: alliance.Seed, Picks: slices.Clone(alliance.Picks)}
		if len(alliance.Backups) > 0 {
			built.Backup = alliance.Backups[0]
			built.Picks = append(built.Picks, alliance.Backups[1:]...)
		}
		published = append(published, built)
	}
	return published, nil
}

func buildAwards(ctx context.Context, tx *sql.Tx) ([]Award, error) {
	awards, err := event.ListAwards(ctx, tx)
	if err != nil {
		return nil, err
	}
	published := []Award{}
	for _, award := range awards {
		if award.Published {
			published = append(published, Award{Key: award.Key, Name: award.Name, Team: award.Team, Person: award.Person})
		}
	}
	return published, nil
}
