// Package reports builds the event's printable reports and CSV exports. Every
// report is a title, columns and rows of text, so the print page and the CSV
// writer stay generic. Audience-facing content is English.
package reports

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/playoff"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
)

// ErrUnknown is returned for a report name that does not exist.
var ErrUnknown = errors.New("unknown report")

// Report names.
const (
	NameTeams                 = "teams"
	NameSchedulePractice      = "schedule-practice"
	NameScheduleQualification = "schedule-qualification"
	NameSchedulePlayoff       = "schedule-playoff"
	NameRankings              = "rankings"
	NameResults               = "results"
	NameFoulsCards            = "fouls-cards"
	NameAlliances             = "alliances"
	NameBackups               = "backups"
	NameBracket               = "bracket"
	NameCycleQualification    = "cycle-qualification"
	NameCyclePlayoff          = "cycle-playoff"
	NameAwards                = "awards"
	NameScoreEdits            = "score-edits"
	NameWPAKeys               = "wpa-keys"
)

var titles = map[string]string{
	NameTeams:                 "Team List",
	NameSchedulePractice:      "Practice Schedule",
	NameScheduleQualification: "Qualification Schedule",
	NameSchedulePlayoff:       "Playoff Schedule",
	NameRankings:              "Team Standings",
	NameResults:               "Match Results",
	NameFoulsCards:            "Fouls and Cards",
	NameAlliances:             "Playoff Alliances",
	NameBackups:               "Backup Teams",
	NameBracket:               "Playoff Bracket",
	NameCycleQualification:    "Qualification Cycle Times",
	NameCyclePlayoff:          "Playoff Cycle Times",
	NameAwards:                "Awards",
	NameScoreEdits:            "Score Edits",
	NameWPAKeys:               "WPA Keys",
}

// Time layouts used in reports.
const (
	layoutScheduleTime = "Mon 1/2 3:04 PM"
	layoutClock        = "3:04 PM"
	layoutDateTime     = "2006-01-02 3:04 PM"
)

// Known reports whether a report name exists.
func Known(name string) bool {
	_, ok := titles[name]
	return ok
}

// Report is one report's content.
type Report struct {
	EventName   string `json:"eventName"`
	EventKey    string `json:"-"`
	Title       string `json:"title"`
	GeneratedAt string `json:"generatedAt"`
	// Columns head the table; every row has one cell per column. A cell may hold
	// a line break, which the print page shows as a second line.
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Notes   []string   `json:"notes"`
}

func (report *Report) addRow(cells ...string) {
	report.Rows = append(report.Rows, cells)
}

// Service builds reports from the event database.
type Service struct{ db *sql.DB }

// New returns a Service.
func New(db *sql.DB) *Service {
	return &Service{db: db}
}

// source is what every report builder reads, inside one read transaction.
type source struct {
	ctx   context.Context
	tx    *sql.Tx
	rules scoring.Rules
	teams []event.Team
	// teamByNumber looks teams up for names and locations.
	teamByNumber map[int]event.Team
}

// Build makes one report from a consistent view of the database.
func (s *Service) Build(ctx context.Context, name string) (Report, error) {
	report := Report{
		Title:       titles[name],
		GeneratedAt: time.Now().Format(time.RFC3339),
		Columns:     []string{},
		Rows:        [][]string{},
		Notes:       []string{},
	}
	if !Known(name) {
		return report, ErrUnknown
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return report, err
	}
	defer tx.Rollback()
	settings, err := event.GetSettings(ctx, tx)
	if err != nil {
		return report, err
	}
	report.EventName, report.EventKey = settings.Name, settings.EventKey
	data := source{ctx: ctx, tx: tx, teamByNumber: map[int]event.Team{}}
	if data.teams, err = event.ListTeams(ctx, tx); err != nil {
		return report, err
	}
	for _, team := range data.teams {
		data.teamByNumber[team.Number] = team
	}
	if data.rules, err = results.LoadRules(ctx, tx); err != nil {
		return report, err
	}

	switch name {
	case NameTeams:
		err = data.teamList(&report)
	case NameSchedulePractice:
		err = data.schedule(&report, field.MatchPractice)
	case NameScheduleQualification:
		err = data.schedule(&report, field.MatchQualification)
	case NameSchedulePlayoff:
		err = data.schedule(&report, field.MatchPlayoff)
	case NameRankings:
		err = data.rankings(&report)
	case NameResults:
		err = data.results(&report)
	case NameFoulsCards:
		err = data.foulsAndCards(&report)
	case NameAlliances:
		err = data.alliances(&report)
	case NameBackups:
		err = data.backups(&report)
	case NameBracket:
		err = data.bracket(&report)
	case NameCycleQualification:
		err = data.cycleTimes(&report, field.MatchQualification)
	case NameCyclePlayoff:
		err = data.cycleTimes(&report, field.MatchPlayoff)
	case NameAwards:
		err = data.awards(&report)
	case NameScoreEdits:
		err = data.scoreEdits(&report)
	case NameWPAKeys:
		err = data.wpaKeys(&report)
	}
	return report, err
}

// setMatchSuffix finds the match number a playoff label ends with, as in "Final-2".
var setMatchSuffix = regexp.MustCompile(`-(\d+)$`)

// MatchName is a match's name for printed reports. Practice and qualification
// matches are named from their number; a playoff label has its match number
// spelled out: "Final-2" becomes "Final Match 2", "QF1-2" becomes "QF1 Match 2".
func MatchName(match event.Match) string {
	switch match.Type {
	case field.MatchPractice:
		return fmt.Sprintf("Practice %d", match.Number)
	case field.MatchQualification:
		return fmt.Sprintf("Qualification %d", match.Number)
	}
	return setMatchSuffix.ReplaceAllString(match.Label, " Match $1")
}

// contestName is a playoff contest's English name, such as "Final" or "M3".
func contestName(label string) string {
	return MatchName(event.Match{Type: field.MatchPlayoff, Label: label})
}

func number(value int) string {
	return strconv.Itoa(value)
}

// optional leaves zero, such as an unknown team, blank.
func optional(value int) string {
	if value == 0 {
		return ""
	}
	return number(value)
}

func decimal(value float64) string {
	return fmt.Sprintf("%.2f", value)
}

// clock formats a Unix time, leaving an unset time blank.
func clock(unixSeconds int64, layout string) string {
	if unixSeconds == 0 {
		return ""
	}
	return time.Unix(unixSeconds, 0).Local().Format(layout)
}

// duration formats seconds like "7m12s"; signed adds "+" to positive values.
func duration(seconds int64, signed bool) string {
	prefix := ""
	if seconds < 0 {
		prefix = "-"
		seconds = -seconds
	} else if signed {
		prefix = "+"
	}
	return fmt.Sprintf("%s%dm%ds", prefix, seconds/60, seconds%60)
}

func teamName(team event.Team) string {
	if team.Nickname != "" {
		return team.Nickname
	}
	return team.Name
}

func location(team event.Team) string {
	parts := []string{}
	for _, part := range []string{team.City, team.StateProv, team.Country} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, ", ")
}

func yesOrBlank(value bool) string {
	if value {
		return "Yes"
	}
	return ""
}

func (data source) teamList(report *Report) error {
	report.Columns = []string{"Team", "Name", "Location", "Rookie Year"}
	for _, team := range data.teams {
		report.addRow(number(team.Number), teamName(team), location(team), optional(team.RookieYear))
	}
	return nil
}

// publicMatches lists a level's visible matches once its schedule is activated.
func (data source) publicMatches(matchType field.MatchType) ([]event.Match, error) {
	active, err := event.LevelActive(data.ctx, data.tx, matchType)
	if err != nil || !active {
		return nil, err
	}
	return data.visibleMatches(matchType)
}

// visibleMatches lists a level's matches without hidden spare playoff matches.
func (data source) visibleMatches(matchType field.MatchType) ([]event.Match, error) {
	matches, err := event.ListMatches(data.ctx, data.tx, matchType)
	if err != nil {
		return nil, err
	}
	visible := []event.Match{}
	for _, match := range matches {
		if !match.Hidden {
			visible = append(visible, match)
		}
	}
	return visible, nil
}

func (data source) schedule(report *Report, matchType field.MatchType) error {
	report.Columns = []string{"Time", "Match", "Red 1", "Red 2", "Red 3", "Blue 1", "Blue 2", "Blue 3"}
	matches, err := data.publicMatches(matchType)
	if err != nil {
		return err
	}
	matchesPerTeam := make(map[int]int, len(data.teams))
	for _, team := range data.teams {
		matchesPerTeam[team.Number] = 0
	}
	hasSurrogate := false
	for _, match := range matches {
		row := []string{clock(match.ScheduledTime, layoutScheduleTime), MatchName(match)}
		for station, team := range match.Teams {
			cell := optional(team)
			if team > 0 {
				matchesPerTeam[team]++
				if match.Surrogates[station] {
					cell += " (S)"
					hasSurrogate = true
				}
			}
			row = append(row, cell)
		}
		report.addRow(row...)
	}
	if hasSurrogate {
		report.Notes = append(report.Notes, "(S) Surrogate")
	}
	if matchType != field.MatchPlayoff && len(matches) > 0 {
		report.Notes = append(report.Notes, "Matches per team: "+countRange(matchesPerTeam))
	}
	return nil
}

// countRange is "8", or "7–8" when teams play different numbers of matches.
func countRange(counts map[int]int) string {
	if len(counts) == 0 {
		return "0"
	}
	fewest, most := -1, 0
	for _, count := range counts {
		if fewest < 0 || count < fewest {
			fewest = count
		}
		most = max(most, count)
	}
	if fewest == most {
		return number(fewest)
	}
	return number(fewest) + "–" + number(most)
}

func (data source) rankings(report *Report) error {
	rankings, err := results.ListRankings(data.ctx, data.tx)
	if err != nil {
		return err
	}
	columns := data.rules.Game.Info().RankingColumns
	report.Columns = []string{"Rank", "Team", "RP"}
	for _, column := range columns {
		report.Columns = append(report.Columns, column.Short)
	}
	report.Columns = append(report.Columns, "W-L-T", "DQ", "Played")
	for _, ranking := range rankings {
		row := []string{number(ranking.Rank), number(ranking.Team), decimal(ranking.RankingScore)}
		for _, column := range columns {
			row = append(row, decimal(ranking.Averages[column.Key]))
		}
		record := fmt.Sprintf("%d-%d-%d", ranking.Wins, ranking.Losses, ranking.Ties)
		row = append(row, record, number(ranking.Disqualifications), number(ranking.Played))
		report.addRow(row...)
	}
	return nil
}

var winnerNames = map[string]string{"red": "Red", "blue": "Blue", "tie": "Tie"}

// results lists posted results only: this report can be posted for everyone.
func (data source) results(report *Report) error {
	report.Columns = []string{"Match", "Red teams", "Blue teams", "Red score", "Blue score", "Winner"}
	for _, matchType := range []field.MatchType{field.MatchQualification, field.MatchPlayoff} {
		matches, err := data.publicMatches(matchType)
		if err != nil {
			return err
		}
		for _, match := range matches {
			result, err := results.PublishedResult(data.ctx, data.tx, match.Key)
			if err != nil {
				return err
			}
			if result == nil || match.Winner == "" {
				continue
			}
			totals, err := data.rules.Totals(result.Doc)
			if err != nil {
				return err
			}
			report.addRow(MatchName(match), teamList(result.Teams[:3]), teamList(result.Teams[3:]),
				number(totals.Red.Score), number(totals.Blue.Score), winnerNames[match.Winner])
		}
	}
	return nil
}

var cardNames = map[scoring.Card]string{
	scoring.CardYellow: "Yellow card", scoring.CardRed: "Red card", scoring.CardDQ: "Disqualified",
}

// foulsAndCards lists every foul and card in the posted results, match by match,
// so a head referee taking over can see who carries a yellow card.
func (data source) foulsAndCards(report *Report) error {
	report.Columns = []string{"Match", "Alliance", "Team", "Call", "Rule", "Called by", "Time"}
	for _, matchType := range []field.MatchType{field.MatchQualification, field.MatchPlayoff} {
		matches, err := data.publicMatches(matchType)
		if err != nil {
			return err
		}
		for _, match := range matches {
			result, err := results.PublishedResult(data.ctx, data.tx, match.Key)
			if err != nil {
				return err
			}
			if result == nil {
				continue
			}
			name := MatchName(match)
			for _, foul := range result.Doc.FoulList {
				call := "Minor foul"
				if foul.Major {
					call = "Major foul"
				}
				when := ""
				if foul.MatchSec != nil {
					when = fmt.Sprintf("%d:%02d", *foul.MatchSec/60, *foul.MatchSec%60)
				} else if foul.CalledBy != "" {
					when = "After match"
				}
				report.addRow(name, winnerNames[string(foul.Alliance)], optional(foul.Team), call, foul.Rule, foul.CalledBy, when)
			}
			for station, team := range result.Teams {
				card, ok := cardNames[result.Doc.Cards[strconv.Itoa(team)]]
				if team == 0 || !ok {
					continue
				}
				alliance := "Red"
				if station >= field.NumStations/2 {
					alliance = "Blue"
				}
				report.addRow(name, alliance, number(team), card, "", "", "")
			}
		}
	}
	if len(report.Rows) == 0 {
		report.Notes = append(report.Notes, "No fouls or cards in the posted results.")
	}
	return nil
}

func teamList(teams []int) string {
	numbers := []string{}
	for _, team := range teams {
		if team > 0 {
			numbers = append(numbers, number(team))
		}
	}
	return strings.Join(numbers, ", ")
}

// playoffProgress resolves the bracket from posted playoff winners. The bracket
// is nil before playoffs are generated.
func (data source) playoffProgress() (*playoff.Bracket, *playoff.Resolution, bool, error) {
	bracket, _, err := results.StoredBracket(data.ctx, data.tx)
	if err != nil || bracket == nil {
		return nil, nil, false, err
	}
	matches, err := event.ListMatches(data.ctx, data.tx, field.MatchPlayoff)
	if err != nil {
		return nil, nil, false, err
	}
	outcomes := playoff.Results{}
	for _, match := range matches {
		if match.Winner != "" {
			outcomes[match.SetKey] = append(outcomes[match.SetKey], playoff.MatchOutcome{
				MatchNumber: match.SetMatch, Winner: playoff.Side(match.Winner),
			})
		}
	}
	resolution, err := bracket.Resolve(outcomes)
	return bracket, resolution, len(outcomes) > 0, err
}

// allianceStatuses says where each alliance stands. Contests come in play order,
// so the last finished contest an alliance lost is where it went out, unless it
// still plays in an unfinished one, as after an upper-bracket loss in double
// elimination.
func allianceStatuses(bracket *playoff.Bracket, resolution *playoff.Resolution) map[int]string {
	statuses := map[int]string{}
	for index, contest := range resolution.Contests {
		if contest.Complete {
			statuses[contest.LoserSeed] = "Eliminated in " + contestName(bracket.Contests[index].Label)
		}
	}
	for index, contest := range resolution.Contests {
		if contest.Complete {
			continue
		}
		for _, seed := range []int{contest.RedSeed, contest.BlueSeed} {
			if seed > 0 {
				statuses[seed] = "Playing in " + contestName(bracket.Contests[index].Label)
			}
		}
	}
	if resolution.Complete {
		statuses[resolution.ChampionSeed] = "Winner"
		statuses[resolution.FinalistSeed] = "Finalist"
	}
	return statuses
}

func (data source) alliances(report *Report) error {
	report.Columns = []string{"Alliance", "Team", "Name", "Location"}
	bracket, resolution, started, err := data.playoffProgress()
	if err != nil {
		return err
	}
	statuses := map[int]string{}
	if bracket != nil && started {
		statuses = allianceStatuses(bracket, resolution)
	}
	alliances, err := event.ListAlliances(data.ctx, data.tx)
	if err != nil {
		return err
	}
	for _, alliance := range alliances {
		heading := "Alliance " + number(alliance.Seed)
		if status := statuses[alliance.Seed]; status != "" {
			heading += "\n" + status
		}
		for _, team := range alliance.Members() {
			member := data.teamByNumber[team]
			report.addRow(heading, number(team), teamName(member), location(member))
		}
	}
	return nil
}

func (data source) backups(report *Report) error {
	report.Columns = []string{"Rank", "Called", "Team", "RP"}
	alliances, err := event.ListAlliances(data.ctx, data.tx)
	if err != nil {
		return err
	}
	if len(alliances) == 0 {
		report.Notes = append(report.Notes, "Available after alliance selection.")
		return nil
	}
	picked, called := map[int]bool{}, map[int]bool{}
	for _, alliance := range alliances {
		for _, team := range alliance.Picks {
			picked[team] = true
		}
		for _, team := range alliance.Backups {
			called[team] = true
		}
	}
	rankings, err := results.ListRankings(data.ctx, data.tx)
	if err != nil {
		return err
	}
	for _, ranking := range rankings {
		if picked[ranking.Team] {
			continue
		}
		report.addRow(number(ranking.Rank), yesOrBlank(called[ranking.Team]), number(ranking.Team),
			decimal(ranking.RankingScore))
	}
	return nil
}

func (data source) bracket(report *Report) error {
	report.Columns = []string{"Contest", "Red alliance", "Blue alliance", "Wins", "Winner"}
	bracket, resolution, _, err := data.playoffProgress()
	if err != nil || bracket == nil {
		return err
	}
	for index, contest := range resolution.Contests {
		wins := fmt.Sprintf("%d-%d", contest.RedWins, contest.BlueWins)
		report.addRow(contestName(bracket.Contests[index].Label), optional(contest.RedSeed),
			optional(contest.BlueSeed), wins, optional(contest.WinnerSeed))
	}
	return nil
}

// cycleTimes is for staff, so it uses each match's official play even before
// it is posted.
func (data source) cycleTimes(report *Report, matchType field.MatchType) error {
	report.Columns = []string{"Match", "Scheduled", "Started", "Committed", "Posted", "Cycle", "Delta", "Ref"}
	matches, err := data.visibleMatches(matchType)
	if err != nil {
		return err
	}
	matchLength := int64(data.rules.Timeline.Total() / time.Second)
	var previousStart int64
	for _, match := range matches {
		var started, committed, posted int64
		err := data.tx.QueryRowContext(data.ctx, `SELECT started_at, committed_at, posted_at FROM match_results
			WHERE match_key = ? AND status = 'committed' ORDER BY play_number DESC LIMIT 1`, match.Key).
			Scan(&started, &committed, &posted)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		var cycle, delta, refereeTime string
		if started > 0 {
			if previousStart > 0 {
				cycle = duration(started-previousStart, false)
			}
			previousStart = started
			if match.ScheduledTime > 0 {
				delta = duration(started-match.ScheduledTime, true)
			}
			if committed > 0 {
				refereeTime = duration(committed-started-matchLength, false)
			}
		}
		report.addRow(MatchName(match), clock(match.ScheduledTime, layoutClock), clock(started, layoutClock),
			clock(committed, layoutClock), clock(posted, layoutClock), cycle, delta, refereeTime)
	}
	return nil
}

func (data source) awards(report *Report) error {
	report.Columns = []string{"Award", "Team", "Person", "Published"}
	awards, err := event.ListAwards(data.ctx, data.tx)
	if err != nil {
		return err
	}
	for _, award := range awards {
		team := ""
		if award.Team > 0 {
			team = number(award.Team) + " " + teamName(data.teamByNumber[award.Team])
		}
		report.addRow(award.Name, team, award.Person, yesOrBlank(award.Published))
	}
	return nil
}

func (data source) scoreEdits(report *Report) error {
	report.Columns = []string{"Time", "Match", "Changed by", "Comment"}
	rows, err := data.tx.QueryContext(data.ctx, `SELECT e.at, r.match_key, e.actor, e.comment
		FROM score_edits e JOIN match_results r ON r.id = e.result_id ORDER BY e.at, e.id`)
	if err != nil {
		return err
	}
	type edit struct {
		at                     int64
		matchKey, actor, notes string
	}
	var edits []edit
	for rows.Next() {
		var row edit
		if err := rows.Scan(&row.at, &row.matchKey, &row.actor, &row.notes); err != nil {
			rows.Close()
			return err
		}
		edits = append(edits, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, row := range edits {
		match, err := event.GetMatch(data.ctx, data.tx, row.matchKey)
		if err != nil {
			return err
		}
		report.addRow(clock(row.at, layoutDateTime), MatchName(match), row.actor, row.notes)
	}
	return nil
}

// wpaKeys has no header row: it is the radio kiosk's import format.
func (data source) wpaKeys(report *Report) error {
	rows, err := data.tx.QueryContext(data.ctx, `SELECT number, wpa_key FROM teams ORDER BY number`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var team int
		var key string
		if err := rows.Scan(&team, &key); err != nil {
			return err
		}
		report.addRow(number(team), key)
	}
	return rows.Err()
}
