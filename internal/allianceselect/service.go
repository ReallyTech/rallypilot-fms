package allianceselect

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/results"
)

// View is the selection as displays and operators read it.
type View struct {
	Active           bool        `json:"active"`
	Complete         bool        `json:"complete"`
	TeamsPerAlliance int         `json:"teamsPerAlliance"`
	Alliances        []Alliance  `json:"alliances"`
	CurrentSeed      int         `json:"currentSeed"`
	Round            int         `json:"round"`
	Available        []Available `json:"available"`
	TimerEndsAtMs    int64       `json:"timerEndsAtMs"`
	CanUndo          bool        `json:"canUndo"`
	// Last is the step that led here, for the operator to check.
	Last *Step `json:"last,omitempty"`
}

// Action names one operator step.
type Action string

const (
	ActionAccept     Action = "accept"
	ActionDecline    Action = "decline"
	ActionSkip       Action = "skip"
	ActionWithdraw   Action = "withdraw"
	ActionUndo       Action = "undo"
	ActionStartTimer Action = "start_timer"
	ActionStopTimer  Action = "stop_timer"
)

// Service stores the selection and turns a finished one into official alliances.
type Service struct {
	// OnChange, when set, hears that the selection changed, after the lock is released.
	OnChange func(string)
	db       *sql.DB
	results  *results.Service
	now      func() time.Time

	// mu makes each step's read, change and write one unit.
	mu sync.Mutex
}

// NewService returns a Service on db.
func NewService(db *sql.DB, resultService *results.Service) *Service {
	return &Service{db: db, results: resultService, now: time.Now}
}

func (s *Service) load(ctx context.Context) (*State, error) {
	var document string
	err := s.db.QueryRowContext(ctx, `SELECT document FROM alliance_selection WHERE id = 1`).Scan(&document)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	state := &State{}
	if err := json.Unmarshal([]byte(document), state); err != nil {
		return nil, fmt.Errorf("stored alliance selection: %w", err)
	}
	return state, nil
}

func (s *Service) save(ctx context.Context, state *State) error {
	document, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO alliance_selection (id, document) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET document = excluded.document`, string(document))
	return err
}

func viewOf(state *State) View {
	if state == nil {
		return View{Alliances: []Alliance{}, Available: []Available{}}
	}
	return View{
		Active:           true,
		Complete:         state.Complete(),
		TeamsPerAlliance: state.TeamsPerAlliance,
		Alliances:        state.Alliances,
		CurrentSeed:      state.CurrentSeed(),
		Round:            state.Round,
		Available:        state.AvailableTeams(),
		TimerEndsAtMs:    state.TimerEndsAtMs,
		CanUndo:          len(state.History) > 0,
		Last:             state.Last,
	}
}

// Current returns the selection in progress, if any.
func (s *Service) Current(ctx context.Context) (View, error) {
	state, err := s.load(ctx)
	if err != nil {
		return View{}, err
	}
	return viewOf(state), nil
}

// Begin starts a selection from the current rankings.
func (s *Service) Begin(ctx context.Context, numAlliances int) (View, error) {
	defer func() {
		if s.OnChange != nil {
			s.OnChange("allianceSelection")
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.load(ctx)
	if err != nil {
		return View{}, err
	}
	if existing != nil {
		return View{}, messages.Wrap(event.ErrConflict, "selection.already_running")
	}
	rankings, err := s.results.Rankings(ctx)
	if err != nil {
		return View{}, err
	}
	if len(rankings) == 0 {
		return View{}, messages.Wrap(event.ErrConflict, "selection.no_rankings")
	}
	settings, err := event.GetSettings(ctx, s.db)
	if err != nil {
		return View{}, err
	}
	ranked := make([]int, len(rankings))
	for i, ranking := range rankings {
		ranked[i] = ranking.Team
	}
	state, err := Start(ranked, numAlliances, settings.TeamsPerAlliance)
	if err != nil {
		return View{}, err
	}
	if err := s.save(ctx, state); err != nil {
		return View{}, err
	}
	return viewOf(state), nil
}

// Apply runs one operator step and stores the result.
func (s *Service) Apply(ctx context.Context, action Action, team int) (View, error) {
	defer func() {
		if s.OnChange != nil {
			s.OnChange("allianceSelection")
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.load(ctx)
	if err != nil {
		return View{}, err
	}
	if state == nil {
		return View{}, messages.Wrap(event.ErrConflict, "selection.not_started")
	}
	switch action {
	case ActionAccept:
		err = state.Accept(team)
	case ActionDecline:
		err = state.Decline(team)
	case ActionSkip:
		err = state.Skip()
	case ActionWithdraw:
		err = state.Withdraw(team)
	case ActionUndo:
		err = state.Undo()
	case ActionStartTimer:
		err = state.StartTimer(s.now())
	case ActionStopTimer:
		state.StopTimer()
	default:
		err = messages.Wrap(ErrInvalid, "selection.unknown_action", "action", action)
	}
	if err != nil {
		return View{}, err
	}
	if err := s.save(ctx, state); err != nil {
		return View{}, err
	}
	return viewOf(state), nil
}

// Finish saves a complete selection as the official alliances and closes it.
func (s *Service) Finish(ctx context.Context) error {
	defer func() {
		if s.OnChange != nil {
			s.OnChange("allianceSelection")
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.load(ctx)
	if err != nil {
		return err
	}
	if state == nil {
		return messages.Wrap(event.ErrConflict, "selection.not_started")
	}
	if !state.Complete() {
		return messages.Wrap(event.ErrConflict, "selection.not_complete")
	}
	alliances := make([]event.Alliance, len(state.Alliances))
	for i, alliance := range state.Alliances {
		alliances[i] = event.Alliance{Seed: alliance.Seed, Picks: alliance.Picks}
	}
	if err := s.results.SaveAlliances(ctx, alliances); err != nil {
		return err
	}
	return s.clear(ctx)
}

// Cancel abandons the selection without touching official alliances.
func (s *Service) Cancel(ctx context.Context) error {
	defer func() {
		if s.OnChange != nil {
			s.OnChange("allianceSelection")
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clear(ctx)
}

func (s *Service) clear(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM alliance_selection`)
	return err
}
