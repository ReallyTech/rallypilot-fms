package nexus

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

const (
	pollPeriod   = 10 * time.Second
	pitsPeriod   = 5 * time.Minute
	sendQueue    = 64
	sendAttempts = 2
	retryAfter   = 2 * time.Second
	hookQueue    = 64
	finalSetKey  = "f1"
	callTimeout  = 15 * time.Second
)

// Field is the part of match control lineups go through. *flow.Flow satisfies it.
type Field interface {
	// LineupMatch returns the scheduled match on the field while its lineup can
	// still change: loaded, not started.
	LineupMatch() (event.Match, bool)
	// ReplaceLineup loads that match again with these teams.
	ReplaceLineup(ctx context.Context, key string, teams [field.NumStations]int) error
}

// Lineup states, for the console.
const (
	LineupNone    = "none"    // No practice or playoff match is waiting on the field.
	LineupOff     = "off"     // Lineups from Nexus are turned off.
	LineupMissing = "missing" // Nexus does not list the match.
	LineupWaiting = "waiting" // Nexus lists the match but no teams yet.
	LineupSynced  = "synced"  // The field has the Nexus lineup.
	LineupManual  = "manual"  // Changed by hand; Nexus leaves it alone.
	LineupError   = "error"   // The Nexus lineup could not be applied.
)

// LineupStatus is how the match on the field compares with Nexus.
type LineupStatus struct {
	MatchKey string                 `json:"matchKey,omitempty"`
	Label    string                 `json:"label,omitempty"`
	State    string                 `json:"state"`
	Message  string                 `json:"message,omitempty"`
	Teams    [field.NumStations]int `json:"teams"`
	// AppliedAtMs is when FMS last loaded the Nexus lineup.
	AppliedAtMs int64 `json:"appliedAtMs,omitempty"`
}

// AutoQueueStatus is the last field event sent to Nexus.
type AutoQueueStatus struct {
	Enabled bool   `json:"enabled"`
	Event   string `json:"event,omitempty"`
	Match   string `json:"match,omitempty"`
	OK      bool   `json:"ok"`
	// Declined means Nexus took the event but chose not to move queuing on,
	// such as a break ending with no match on deck; Reply says why. It is not
	// a fault in FMS or the connection.
	Declined bool   `json:"declined,omitempty"`
	Reply    string `json:"reply,omitempty"`
	AtMs     int64  `json:"atMs,omitempty"`
}

// Status is what the console shows about Nexus.
type Status struct {
	Enabled       bool            `json:"enabled"`
	EventCode     string          `json:"eventCode,omitempty"`
	BaseURL       string          `json:"baseUrl"`
	Reading       bool            `json:"reading"`
	LastFetchMs   int64           `json:"lastFetchMs,omitempty"`
	FetchError    string          `json:"fetchError,omitempty"`
	NowQueuing    string          `json:"nowQueuing,omitempty"`
	Matches       int             `json:"matches"`
	Announcements int             `json:"announcements"`
	Pits          int             `json:"pits"`
	AutoQueue     AutoQueueStatus `json:"autoQueue"`
	Lineup        LineupStatus    `json:"lineup"`
}

// QueueInfo is Nexus's queuing state of one FMS match.
type QueueInfo struct {
	Status             string `json:"status"`
	EstimatedQueueTime *int64 `json:"estimatedQueueTime,omitempty"`
}

// PublicAnnouncement is an announcement as pit screens show it.
type PublicAnnouncement struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	PostedTime int64  `json:"postedTime"`
}

// Public is what pit screens show from Nexus. It is served without a login and
// holds only what Nexus shows teams anyway.
type Public struct {
	Enabled       bool                 `json:"enabled"`
	NowQueuing    string               `json:"nowQueuing,omitempty"`
	Announcements []PublicAnnouncement `json:"announcements"`
	// Queue is keyed by FMS match key.
	Queue map[string]QueueInfo `json:"queue"`
	// Pits maps team numbers to pit addresses.
	Pits map[string]string `json:"pits"`
}

// Config holds a Service's dependencies.
type Config struct {
	DB     *sql.DB
	Log    *slog.Logger
	Client *Client
	Field  Field
	Now    func() time.Time
}

// Service keeps FMS and Nexus in step. Match hooks never block.
type Service struct {
	cfg     Config
	hooks   chan func(context.Context)
	sends   chan AutoQueueEvent
	refresh chan struct{}

	mu       sync.Mutex
	settings Settings
	status   Status
	latest   *EventStatus
	pits     map[string]string
	pitsAt   time.Time
}

// NewService returns a Service. Call Run to start it.
func NewService(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Service{
		cfg:     cfg,
		hooks:   make(chan func(context.Context), hookQueue),
		sends:   make(chan AutoQueueEvent, sendQueue),
		refresh: make(chan struct{}, 1),
		pits:    map[string]string{},
		status:  Status{BaseURL: cfg.Client.BaseURL, Lineup: LineupStatus{State: LineupNone}},
	}
}

// Settings returns the stored settings.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	return LoadSettings(ctx, s.cfg.DB)
}

// SaveSettings stores the settings and reads Nexus again with them.
func (s *Service) SaveSettings(ctx context.Context, settings Settings) error {
	if err := SaveSettings(ctx, s.cfg.DB, settings); err != nil {
		return err
	}
	s.mu.Lock()
	s.pitsAt = time.Time{}
	s.latest = nil
	s.pits = map[string]string{}
	s.mu.Unlock()
	s.Refresh()
	return nil
}

// Refresh reads Nexus now instead of at the next poll.
func (s *Service) Refresh() {
	select {
	case s.refresh <- struct{}{}:
	default:
	}
}

// Status returns how Nexus is doing.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Service) tell(work func(context.Context)) {
	select {
	case s.hooks <- work:
	default:
		s.cfg.Log.Error("nexus: event dropped, the queue is full")
	}
}

// MatchLoaded follows a scheduled match being put on the field; its lineup is
// checked straight away.
func (s *Service) MatchLoaded(string) { s.Refresh() }

// MatchStarted follows the match clock starting.
func (s *Service) MatchStarted(matchKey string) {
	s.tell(func(ctx context.Context) { s.queueMatchEvent(ctx, EventMatchStart, matchKey) })
}

// MatchPosted follows a result being posted.
func (s *Service) MatchPosted(matchKey string) {
	s.tell(func(ctx context.Context) { s.queueMatchEvent(ctx, EventPostScores, matchKey) })
}

// BreakStarted follows a break countdown starting or being extended.
func (s *Service) BreakStarted(seconds int) {
	s.tell(func(context.Context) { s.queueEvent(AutoQueueEvent{Event: EventBreakStart, DurationSec: seconds}) })
}

// BreakEnded follows a break countdown ending.
func (s *Service) BreakEnded() {
	s.tell(func(context.Context) { s.queueEvent(AutoQueueEvent{Event: EventBreakEnd}) })
}

// MatchName is a match's label in Nexus. Practice and qualification labels
// already match; playoff matches count up as "Playoff 8" and the finals as
// "Final 1".
func MatchName(match event.Match) string {
	switch match.Type {
	case field.MatchPractice:
		return fmt.Sprintf("Practice %d", match.Number)
	case field.MatchQualification:
		return fmt.Sprintf("Qualification %d", match.Number)
	case field.MatchPlayoff:
		if match.SetKey == finalSetKey {
			return fmt.Sprintf("Final %d", match.SetMatch)
		}
		return fmt.Sprintf("Playoff %d", match.Number)
	}
	return match.Label
}

func (s *Service) currentSettings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

func (s *Service) queueMatchEvent(ctx context.Context, kind, matchKey string) {
	if !s.sendsAutoQueue() {
		return
	}
	match, err := event.GetMatch(ctx, s.cfg.DB, matchKey)
	if err != nil {
		s.cfg.Log.Error("nexus: find match for AutoQueue", "match", matchKey, "error", err)
		return
	}
	queued := AutoQueueEvent{Event: kind, Match: MatchName(match), MatchNumber: match.Number}
	if match.Type == field.MatchPlayoff && match.SetKey == finalSetKey {
		queued.MatchNumber = match.SetMatch
	}
	if kind == EventPostScores {
		queued.Winner = match.Winner
	}
	s.queueEvent(queued)
}

func (s *Service) sendsAutoQueue() bool {
	settings := s.currentSettings()
	return settings.Enabled && settings.AutoQueue && settings.AutoQueueKey != ""
}

func (s *Service) queueEvent(queued AutoQueueEvent) {
	if !s.sendsAutoQueue() {
		return
	}
	select {
	case s.sends <- queued:
	default:
		s.cfg.Log.Error("nexus: AutoQueue event dropped, the queue is full", "event", queued.Event)
	}
}

// LineupChangedByHand stops Nexus lineups for a match the scorekeeper is
// changing. It comes before the change is loaded, so a poll in between cannot
// put the Nexus lineup back; added says whether the match was following Nexus.
func (s *Service) LineupChangedByHand(ctx context.Context, matchKey string) (added bool, err error) {
	result, err := s.cfg.DB.ExecContext(ctx, `INSERT OR IGNORE INTO nexus_manual_lineups (match_key) VALUES (?)`, matchKey)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

// FollowNexusLineup lets Nexus set a match's lineup again.
func (s *Service) FollowNexusLineup(ctx context.Context, matchKey string) error {
	_, err := s.cfg.DB.ExecContext(ctx, `DELETE FROM nexus_manual_lineups WHERE match_key = ?`, matchKey)
	s.Refresh()
	return err
}

func (s *Service) changedByHand(ctx context.Context, matchKey string) (bool, error) {
	var found int
	err := s.cfg.DB.QueryRowContext(ctx, `SELECT 1 FROM nexus_manual_lineups WHERE match_key = ?`, matchKey).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Run polls Nexus, applies lineups and sends AutoQueue events until ctx ends.
func (s *Service) Run(ctx context.Context) {
	var senders sync.WaitGroup
	senders.Go(func() { s.sendLoop(ctx) })
	defer senders.Wait()
	ticker := time.NewTicker(pollPeriod)
	defer ticker.Stop()
	s.poll(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case hook := <-s.hooks:
			hook(ctx)
		case <-s.refresh:
			s.poll(ctx)
		case <-ticker.C:
			s.poll(ctx)
		}
	}
}

func (s *Service) sendLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case queued := <-s.sends:
			s.send(ctx, queued)
		}
	}
}

func (s *Service) send(ctx context.Context, queued AutoQueueEvent) {
	settings := s.currentSettings()
	var reply string
	var err error
	for attempt := 1; attempt <= sendAttempts; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, callTimeout)
		reply, err = s.cfg.Client.AutoQueue(callCtx, settings.EventCode, settings.AutoQueueKey, queued)
		cancel()
		// A refused key will not work on a second try.
		if err == nil || errors.Is(err, ErrKey) || attempt == sendAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryAfter):
		}
	}
	result := AutoQueueStatus{Enabled: true, Event: queued.Event, Match: queued.Match, OK: err == nil, AtMs: s.cfg.Now().UnixMilli()}
	var declined *StatusError
	switch {
	case errors.As(err, &declined) && declined.Status == http.StatusBadRequest && declined.Message != "":
		result.Declined = true
		result.Reply = declined.Message
		s.cfg.Log.Info("nexus: AutoQueue event not acted on", "event", queued.Event, "match", queued.Match, "reply", declined.Message)
	case err != nil:
		result.Reply = describe(err)
		s.cfg.Log.Warn("nexus: AutoQueue failed", "event", queued.Event, "match", queued.Match, "error", err)
	default:
		result.Reply = reply
		s.cfg.Log.Info("nexus: AutoQueue sent", "event", queued.Event, "match", queued.Match, "reply", reply)
	}
	s.mu.Lock()
	s.status.AutoQueue = result
	s.mu.Unlock()
}

// describe is a Nexus failure in English, with a catalog code the console translates.
func describe(err error) string {
	var failure *StatusError
	switch {
	case errors.Is(err, ErrKey):
		return messages.New("nexus.key_refused").String()
	case errors.Is(err, ErrEventNotFound):
		return messages.New("nexus.event_not_found").String()
	case errors.As(err, &failure):
		return messages.New("nexus.request_failed", "error", failure.Error()).String()
	}
	return messages.New("nexus.unreachable", "error", err.Error()).String()
}

// poll reads the settings and, when reading is on, Nexus, then checks the lineup.
func (s *Service) poll(ctx context.Context) {
	settings, err := LoadSettings(ctx, s.cfg.DB)
	if err != nil {
		s.cfg.Log.Error("nexus: read settings", "error", err)
		return
	}
	s.mu.Lock()
	s.settings = settings
	s.status.Enabled = settings.Enabled
	s.status.EventCode = settings.EventCode
	s.status.Reading = settings.reads()
	s.status.AutoQueue.Enabled = settings.Enabled && settings.AutoQueue
	needPits := settings.reads() && s.cfg.Now().Sub(s.pitsAt) >= pitsPeriod
	if !settings.reads() {
		s.latest, s.pits = nil, map[string]string{}
		s.status.FetchError, s.status.NowQueuing = "", ""
		s.status.Matches, s.status.Announcements, s.status.Pits = 0, 0, 0
	}
	s.mu.Unlock()
	if settings.reads() {
		s.fetch(ctx, settings, needPits)
	}
	s.checkLineup(ctx, settings)
}

func (s *Service) fetch(ctx context.Context, settings Settings, withPits bool) {
	callCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	status, err := s.cfg.Client.EventStatus(callCtx, settings.EventCode, settings.APIKey)
	var pits map[string]string
	var pitsErr error
	if err == nil && withPits {
		pits, pitsErr = s.cfg.Client.Pits(callCtx, settings.EventCode, settings.APIKey)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.status.FetchError = describe(err)
		s.cfg.Log.Warn("nexus: read event status", "error", err)
		return
	}
	s.latest = &status
	s.status.FetchError = ""
	s.status.LastFetchMs = s.cfg.Now().UnixMilli()
	s.status.NowQueuing = ""
	if status.NowQueuing != nil {
		s.status.NowQueuing = *status.NowQueuing
	}
	s.status.Matches = len(status.Matches)
	s.status.Announcements = len(status.Announcements)
	switch {
	case !withPits:
	case pitsErr == nil:
		s.pits, s.pitsAt = pits, s.cfg.Now()
		s.status.Pits = len(pits)
	case errors.Is(pitsErr, ErrEventNotFound):
		// The event has no pit addresses in Nexus.
		s.pits, s.pitsAt = map[string]string{}, s.cfg.Now()
		s.status.Pits = 0
	default:
		s.cfg.Log.Warn("nexus: read pits", "error", pitsErr)
	}
}

// nexusMatches indexes the latest Nexus matches by label. A replay comes later in
// the list, so it replaces the match it replays.
func nexusMatches(status *EventStatus) map[string]Match {
	byName := map[string]Match{}
	if status == nil {
		return byName
	}
	for _, match := range status.Matches {
		name := match.Label
		if match.ReplayOf != nil && *match.ReplayOf != "" {
			name = *match.ReplayOf
		}
		byName[name] = match
	}
	return byName
}

// lineupOf turns Nexus's team strings into the six stations; a blank or unreadable
// entry leaves its station empty. ok is false when Nexus has no teams yet.
func lineupOf(match Match) (teams [field.NumStations]int, ok bool) {
	place := func(entries []*string, first int) {
		for i, entry := range entries {
			if i >= field.NumStations/2 || entry == nil {
				continue
			}
			if number, err := strconv.Atoi(*entry); err == nil && number > 0 {
				teams[first+i] = number
				ok = true
			}
		}
	}
	place(match.RedTeams, 0)
	place(match.BlueTeams, field.NumStations/2)
	return teams, ok
}

func (s *Service) setLineup(lineup LineupStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if lineup.MatchKey == s.status.Lineup.MatchKey && lineup.AppliedAtMs == 0 {
		lineup.AppliedAtMs = s.status.Lineup.AppliedAtMs
	}
	s.status.Lineup = lineup
}

// checkLineup brings a waiting practice or playoff match in line with Nexus.
func (s *Service) checkLineup(ctx context.Context, settings Settings) {
	if s.cfg.Field == nil {
		return
	}
	match, open := s.cfg.Field.LineupMatch()
	if !open || (match.Type != field.MatchPractice && match.Type != field.MatchPlayoff) {
		s.setLineup(LineupStatus{State: LineupNone})
		return
	}
	lineup := LineupStatus{MatchKey: match.Key, Label: match.Label, Teams: match.Teams}
	if !settings.Enabled || !settings.Lineups || !settings.reads() {
		lineup.State = LineupOff
		s.setLineup(lineup)
		return
	}
	manual, err := s.changedByHand(ctx, match.Key)
	if err != nil {
		s.cfg.Log.Error("nexus: read hand-changed lineups", "error", err)
		return
	}
	if manual {
		lineup.State = LineupManual
		s.setLineup(lineup)
		return
	}
	s.mu.Lock()
	byName := nexusMatches(s.latest)
	haveStatus := s.latest != nil
	s.mu.Unlock()
	if !haveStatus {
		// Nothing read yet; the fetch error says why.
		lineup.State = LineupMissing
		s.setLineup(lineup)
		return
	}
	nexusMatch, listed := byName[MatchName(match)]
	if !listed {
		lineup.State = LineupMissing
		s.setLineup(lineup)
		return
	}
	teams, entered := lineupOf(nexusMatch)
	if !entered {
		lineup.State = LineupWaiting
		s.setLineup(lineup)
		return
	}
	if teams == match.Teams {
		lineup.State = LineupSynced
		s.setLineup(lineup)
		return
	}
	if err := s.cfg.Field.ReplaceLineup(ctx, match.Key, teams); err != nil {
		lineup.State = LineupError
		lineup.Message = messages.Describe(err)
		s.cfg.Log.Warn("nexus: apply lineup", "match", match.Key, "teams", teams, "error", err)
		s.setLineup(lineup)
		return
	}
	s.cfg.Log.Info("nexus: applied lineup", "match", match.Key, "teams", teams)
	lineup.State = LineupSynced
	lineup.Teams = teams
	lineup.AppliedAtMs = s.cfg.Now().UnixMilli()
	s.setLineup(lineup)
}

// Public returns what pit screens show from Nexus.
func (s *Service) Public(ctx context.Context) (Public, error) {
	s.mu.Lock()
	reading := s.settings.reads()
	latest := s.latest
	pits := make(map[string]string, len(s.pits))
	for team, pit := range s.pits {
		pits[team] = pit
	}
	s.mu.Unlock()
	public := Public{Enabled: reading, Announcements: []PublicAnnouncement{}, Queue: map[string]QueueInfo{}, Pits: pits}
	if !reading || latest == nil {
		return public, nil
	}
	if latest.NowQueuing != nil {
		public.NowQueuing = *latest.NowQueuing
	}
	for _, announcement := range latest.Announcements {
		public.Announcements = append(public.Announcements, PublicAnnouncement{
			ID: announcement.ID, Text: announcement.Announcement, PostedTime: announcement.PostedTime,
		})
	}
	byName := nexusMatches(latest)
	for _, level := range []field.MatchType{field.MatchPractice, field.MatchQualification, field.MatchPlayoff} {
		matches, err := event.ListMatches(ctx, s.cfg.DB, level)
		if err != nil {
			return Public{}, err
		}
		for _, match := range matches {
			if found, ok := byName[MatchName(match)]; ok {
				public.Queue[match.Key] = QueueInfo{Status: found.Status, EstimatedQueueTime: found.Times.EstimatedQueueTime}
			}
		}
	}
	return public, nil
}
