package displays

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/allianceselect"
	"github.com/penguin04172/rallypilot-fms/internal/arena"
	"github.com/penguin04172/rallypilot-fms/internal/broadcast"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/flow"
	"github.com/penguin04172/rallypilot-fms/internal/presentation"
	"github.com/penguin04172/rallypilot-fms/internal/results"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
	"github.com/penguin04172/rallypilot-fms/internal/season"
)

// The topics displays subscribe to. Each carries one kind of information, so a
// change to one never resends the others.
const (
	TopicAudienceMode      broadcast.Topic = "audienceMode"
	TopicMatchLoad         broadcast.Topic = "matchLoad"
	TopicMatchTime         broadcast.Topic = "matchTime"
	TopicRealtimeScore     broadcast.Topic = "realtimeScore"
	TopicScorePosted       broadcast.Topic = "scorePosted"
	TopicAllianceSelection broadcast.Topic = "allianceSelection"
	TopicLowerThird        broadcast.Topic = "lowerThird"
	TopicPlaySound         broadcast.Topic = "playSound"
)

// stateTopics are every topic with a current value, resent after the database
// changes underneath them.
var stateTopics = []broadcast.Topic{
	TopicAudienceMode,
	TopicMatchLoad,
	TopicMatchTime,
	TopicRealtimeScore,
	TopicScorePosted,
	TopicAllianceSelection,
	TopicLowerThird,
}

// DisplayTopics says what each display type subscribes to. Types with no topics
// still read their lists the old way.
var DisplayTopics = map[string][]broadcast.Topic{
	"audience": {
		TopicAudienceMode, TopicMatchLoad, TopicMatchTime, TopicRealtimeScore,
		TopicScorePosted, TopicAllianceSelection, TopicLowerThird, TopicPlaySound,
	},
	"wall":          {TopicAudienceMode, TopicMatchLoad, TopicMatchTime, TopicRealtimeScore},
	"announcer":     {TopicAudienceMode, TopicMatchLoad, TopicMatchTime, TopicRealtimeScore, TopicScorePosted},
	"lower_third":   {TopicLowerThird},
	"station":       {TopicAudienceMode, TopicMatchLoad, TopicMatchTime},
	"queueing":      {},
	"rankings":      {},
	"bracket":       {},
	"sponsors":      {},
	"field_monitor": {},
	"cover":         {TopicMatchLoad},
}

// stationOrder is the order of a lineup's six teams.
var stationOrder = [field.NumStations]string{"R1", "R2", "R3", "B1", "B2", "B3"}

const (
	// fieldSamplePeriod is how often the field clock is compared; it also caps
	// live score updates at ten a second.
	fieldSamplePeriod = 100 * time.Millisecond
)

// Broadcast packages what the services hold into display topics. Every topic is
// read without a login, so each one carries public data only.
type Broadcast struct {
	Hub          *broadcast.Hub
	Store        *Store
	Flow         *flow.Flow
	Arena        *arena.Arena
	Results      *results.Service
	Presentation *presentation.Service
	Selection    *allianceselect.Service

	// postedMu guards posted, the last result revealed to the audience. It is kept
	// apart from whatever loads next, which replaces the match on the field.
	postedMu sync.Mutex
	posted   any
	// scoreChanged collects live score changes between samples, so a burst of
	// tablet taps goes out as one update.
	scoreChanged chan struct{}
}

// NewBroadcast registers every topic and packages its first value.
func NewBroadcast(
	store *Store,
	matchFlow *flow.Flow,
	fieldArena *arena.Arena,
	resultService *results.Service,
	screens *presentation.Service,
	selection *allianceselect.Service,
) *Broadcast {
	service := &Broadcast{
		Hub:          broadcast.NewHub(),
		Store:        store,
		Flow:         matchFlow,
		Arena:        fieldArena,
		Results:      resultService,
		Presentation: screens,
		Selection:    selection,
		scoreChanged: make(chan struct{}, 1),
	}
	service.Hub.AddState(TopicAudienceMode, service.audienceMode)
	service.Hub.AddState(TopicLowerThird, service.lowerThird)
	service.Hub.AddState(TopicMatchLoad, service.matchLoad)
	service.Hub.AddState(TopicMatchTime, service.matchTime)
	service.Hub.AddState(TopicRealtimeScore, service.realtimeScore)
	service.Hub.AddState(TopicScorePosted, service.scorePosted)
	service.Hub.AddState(TopicAllianceSelection, service.allianceSelection)
	service.Hub.AddEvent(TopicPlaySound)
	return service
}

// Notify repackages a topic after its data changed. Live score changes wait for
// the next sample instead.
func (s *Broadcast) Notify(topic string) {
	if broadcast.Topic(topic) == TopicRealtimeScore {
		select {
		case s.scoreChanged <- struct{}{}:
		default:
		}
		return
	}
	s.Hub.Notify(broadcast.Topic(topic))
}

func (s *Broadcast) audienceMode(context.Context) (any, error) {
	state := s.Presentation.State()
	return map[string]any{
		"audience":       state.Audience,
		"message":        state.Message,
		"resultMatchKey": state.ResultMatchKey,
		"break":          state.Break,
		"station":        state.Station,
	}, nil
}

func (s *Broadcast) lowerThird(context.Context) (any, error) {
	return s.Presentation.State().LowerThird, nil
}

// matchTime carries no wall clock: displays take the server time from the
// heartbeat, so an idle field sends nothing.
func (s *Broadcast) matchTime(context.Context) (any, error) {
	snapshot := s.Arena.Snapshot()
	return map[string]any{
		"state":            snapshot.State,
		"phase":            snapshot.Phase,
		"secondsRemaining": snapshot.SecondsRemaining,
	}, nil
}

// realtimeScore reads the public view, which holds the score as the match ended
// until the result is posted.
func (s *Broadcast) realtimeScore(context.Context) (any, error) {
	live := s.Flow.PublicState().Live
	return map[string]any{
		"matchKey": live.MatchKey,
		"seasonId": live.SeasonID,
		"red":      publicScore(live.Red),
		"blue":     publicScore(live.Blue),
		"state":    live.State,
		"cards":    live.Cards,
	}, nil
}

func publicScore(totals scoring.AllianceTotals) any {
	return map[string]any{
		"score":       totals.Score,
		"matchPoints": totals.MatchPoints,
		"foulPoints":  totals.FoulPoints,
		"details":     totals.Details,
	}
}

func (s *Broadcast) scorePosted(context.Context) (any, error) {
	s.postedMu.Lock()
	defer s.postedMu.Unlock()
	return s.posted, nil
}

// allianceSelection leaves out canUndo, which only the operator needs.
func (s *Broadcast) allianceSelection(ctx context.Context) (any, error) {
	view, err := s.Selection.Current(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"active":           view.Active,
		"complete":         view.Complete,
		"teamsPerAlliance": view.TeamsPerAlliance,
		"alliances":        view.Alliances,
		"currentSeed":      view.CurrentSeed,
		"round":            view.Round,
		"available":        view.Available,
		"timerEndsAtMs":    view.TimerEndsAtMs,
	}, nil
}

// series is the playoff matchup's wins so far, or nil outside the playoffs.
func (s *Broadcast) series(ctx context.Context, match event.Match) (any, error) {
	if match.Type != field.MatchPlayoff {
		return nil, nil
	}
	playoffs, err := s.Results.Playoffs(ctx)
	if err != nil || playoffs == nil {
		return nil, err
	}
	winsRequired := 1
	for _, contest := range playoffs.Bracket.Contests {
		if contest.SetKey == match.SetKey {
			winsRequired = contest.WinsRequired
		}
	}
	series := map[string]int{"redWins": 0, "blueWins": 0, "winsRequired": winsRequired}
	for _, contest := range playoffs.Resolution.Contests {
		if contest.SetKey == match.SetKey {
			series["redWins"] = contest.RedWins
			series["blueWins"] = contest.BlueWins
		}
	}
	return series, nil
}

// matchLoad packages the match on the field with each team's public record and
// rank, so screens need no further reads.
func (s *Broadcast) matchLoad(ctx context.Context) (any, error) {
	state := s.Flow.PublicState()
	payload := map[string]any{"match": nil, "stations": []any{}, "series": nil, "test": false}
	if state.Match == nil {
		return payload, nil
	}
	match := *state.Match
	payload["match"] = map[string]any{
		"key":      match.Key,
		"type":     match.Type,
		"label":    match.Label,
		"redSeed":  match.RedSeed,
		"blueSeed": match.BlueSeed,
	}
	payload["test"] = match.Type == field.MatchTest

	teams, err := event.ListTeams(ctx, s.Store.Database)
	if err != nil {
		return nil, err
	}
	teamRecords := make(map[int]event.Team, len(teams))
	for _, team := range teams {
		teamRecords[team.Number] = team
	}
	rankings, err := s.Results.Rankings(ctx)
	if err != nil {
		return nil, err
	}
	teamRanks := make(map[int]int, len(rankings))
	for _, ranking := range rankings {
		teamRanks[ranking.Team] = ranking.Rank
	}

	// A team carrying a yellow card shows it on the score bar, as at official events.
	carried, err := s.Results.CarriedYellows(ctx, match.Type, match.Key)
	if err != nil {
		return nil, err
	}

	stations := make([]any, 0, len(stationOrder))
	for index, station := range stationOrder {
		teamNumber := match.Teams[index]
		// The whole public record goes out, so station and announcer screens need
		// no team reads of their own. An empty station or an unknown team has none.
		var team *event.Team
		if record, known := teamRecords[teamNumber]; known && teamNumber != 0 {
			team = &record
		}
		stations = append(stations, map[string]any{
			"station":    station,
			"team":       team,
			"rank":       teamRanks[teamNumber],
			"yellowCard": teamNumber != 0 && carried[teamNumber],
		})
	}
	payload["stations"] = stations

	series, err := s.series(ctx, match)
	if err != nil {
		return nil, err
	}
	payload["series"] = series
	return payload, nil
}

// Posted packages a result just revealed to the audience. It runs only when a
// post shows the result, so posting without display changes nothing here.
func (s *Broadcast) Posted(matchKey string) {
	posted, err := s.packagePosted(context.Background(), matchKey)
	if err != nil {
		slog.Error("build posted display score", "match", matchKey, "error", err)
		return
	}
	if posted == nil {
		return
	}
	s.postedMu.Lock()
	s.posted = posted
	s.postedMu.Unlock()
	s.Hub.Notify(TopicScorePosted)
	s.Notify(string(TopicRealtimeScore))
	// Rankings and the playoff series moved with this result.
	s.Hub.Notify(TopicMatchLoad)
}

func (s *Broadcast) packagePosted(ctx context.Context, matchKey string) (any, error) {
	result, err := s.Results.Published(ctx, matchKey)
	if err != nil || result == nil {
		return nil, err
	}
	match, err := event.GetMatch(ctx, s.Store.Database, matchKey)
	if err != nil {
		return nil, err
	}
	rules, err := results.LoadRules(ctx, s.Store.Database)
	if err != nil {
		return nil, err
	}
	totals, err := rules.Totals(result.Doc)
	if err != nil {
		return nil, err
	}
	changes, err := s.Store.RankChanges(ctx, result, rules)
	if err != nil {
		return nil, err
	}
	series, err := s.series(ctx, match)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"match":          match,
		"totals":         totals,
		"cards":          result.Doc.Cards,
		"rankChanges":    changes,
		"tiebreakReason": match.TiebreakCause,
		"series":         series,
	}, nil
}

// Reset forgets the last revealed result and repackages every topic, after a
// restore or a clear replaced the data underneath them.
func (s *Broadcast) Reset() {
	s.postedMu.Lock()
	s.posted = nil
	s.postedMu.Unlock()
	for _, topic := range stateTopics {
		s.Hub.Notify(topic)
	}
}

// Run samples the field outside the arena loop, so packaging for displays can
// never delay field control. It sends the clock, the live score and match sounds.
func (s *Broadcast) Run(ctx context.Context) {
	ticker := time.NewTicker(fieldSamplePeriod)
	defer ticker.Stop()
	previous := s.Arena.Snapshot()
	teleopSoundPlayed := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		select {
		case <-s.scoreChanged:
			s.Hub.Notify(TopicRealtimeScore)
		default:
		}
		current := s.Arena.Snapshot()
		clockMoved := current.State != previous.State ||
			current.Phase != previous.Phase ||
			current.SecondsRemaining != previous.SecondsRemaining
		if clockMoved {
			s.Hub.Notify(TopicMatchTime)
		}
		sound := s.matchSound(ctx, previous, current, &teleopSoundPlayed)
		if sound != "" {
			s.Hub.Emit(TopicPlaySound, map[string]string{"sound": sound})
		}
		previous = current
	}
}

// matchSound names the sound for a change in the field state, following the
// rules the audience display used to apply itself: the start of auto, the first
// teleop phase, the endgame, and the end or abort of the match.
func (s *Broadcast) matchSound(ctx context.Context, previous, current *arena.Snapshot, teleopSoundPlayed *bool) string {
	sound := ""
	if previous.State != "running" && current.State == "running" {
		*teleopSoundPlayed = false
		if current.Phase == "auto" {
			sound = "auto"
		}
	}
	if current.State == "running" && current.Phase != previous.Phase {
		if !*teleopSoundPlayed && s.isTeleopPhase(ctx, current.Phase) {
			sound = "teleop"
			*teleopSoundPlayed = true
		}
		if current.Phase == "endgame" {
			sound = "endgame"
		}
	}
	if previous.State == "running" && current.State == "post_match" {
		sound = "matchEnd"
		if current.Aborted {
			sound = "abort"
		}
	}
	return sound
}

func (s *Broadcast) isTeleopPhase(ctx context.Context, phaseName string) bool {
	rules, err := results.LoadRules(ctx, s.Store.Database)
	if err != nil {
		slog.Error("load phases for match sound", "error", err)
		return false
	}
	for _, phase := range rules.Timeline {
		if phase.Name == phaseName {
			return phase.Kind == season.PhaseTeleop
		}
	}
	return false
}
