package telemetry

import (
	"cmp"
	"context"
	"slices"

	"github.com/penguin04172/rallypilot-fms/internal/field"
)

// Recording summarizes one recorded play for the match log list.
type Recording struct {
	Key        string `json:"key"`
	PlayNumber int    `json:"play"`
	// StartedAtMs is the Unix time in milliseconds when the play started. It is
	// 0 for plays recorded before start times were kept.
	StartedAtMs int64                  `json:"startedAtMs,omitempty"`
	DurationMs  int64                  `json:"durationMs"`
	Teams       [field.NumStations]int `json:"teams"`
}

// Station flags pack a sample's on/off states into one number, so a full play
// stays small enough to send to a browser at once.
const (
	FlagDS uint16 = 1 << iota
	FlagRadio
	FlagRio
	FlagRobot
	FlagAuto
	FlagEnabled
	FlagEStop
	FlagAStop
	FlagBypass
	FlagDSReportValid
	FlagDSReportAuto
	FlagDSReportTeleop
	FlagDSReportEnabled
)

// StationTrack is one station's samples in a play, stored column by column.
// Every slice has one value per sample.
type StationTrack struct {
	Team          int       `json:"team"`
	TimeMs        []int64   `json:"timeMs"`
	Flags         []uint16  `json:"flags"`
	BatteryVolts  []float64 `json:"batteryVolts"`
	TripTimeMs    []int     `json:"tripTimeMs"`
	MissedPackets []int     `json:"missedPackets"`
	WrongStation  []string  `json:"wrongStation"`
}

// ScoreTrack is the score over a play, one value per sample.
type ScoreTrack struct {
	TimeMs []int64 `json:"timeMs"`
	Red    []int   `json:"red"`
	Blue   []int   `json:"blue"`
}

// PlayLog is everything recorded for one play.
type PlayLog struct {
	Recording
	Stations [field.NumStations]StationTrack `json:"stations"`
	Score    ScoreTrack                      `json:"score"`
}

// TeamPlay summarizes one team's connection in one play.
type TeamPlay struct {
	Key         string `json:"key"`
	PlayNumber  int    `json:"play"`
	StartedAtMs int64  `json:"startedAtMs,omitempty"`
	Station     string `json:"station"`
	DurationMs  int64  `json:"durationMs"`
	// MinBatteryVolts is the lowest battery reading while the robot was
	// connected; 0 means the robot never connected.
	MinBatteryVolts float64 `json:"minBatteryVolts"`
	MaxTripTimeMs   int     `json:"maxTripTimeMs"`
	// MissedPackets adds up the Driver Station's counter, which restarts when it reconnects.
	MissedPackets int `json:"missedPackets"`
	// DSDrops and RobotDrops count losses of a link that had been up.
	DSDrops    int  `json:"dsDrops"`
	RobotDrops int  `json:"robotDrops"`
	EStop      bool `json:"eStop"`
	AStop      bool `json:"aStop"`
	Bypass     bool `json:"bypass"`
	firstID    int64
}

// Recordings lists recorded plays, newest first.
func (r *Recorder) Recordings(ctx context.Context) ([]Recording, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.match_key, s.play, COALESCE(p.started_at, 0), MAX(s.time_ms)
		FROM samples s
		LEFT JOIN plays p ON p.match_key = s.match_key AND p.play = s.play
		WHERE s.kind = 0
		GROUP BY s.match_key, s.play
		ORDER BY MAX(s.id) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	recordings := []Recording{}
	index := map[MatchRef]int{}
	for rows.Next() {
		var recording Recording
		if err := rows.Scan(&recording.Key, &recording.PlayNumber, &recording.StartedAtMs, &recording.DurationMs); err != nil {
			return nil, err
		}
		index[MatchRef{recording.Key, recording.PlayNumber}] = len(recordings)
		recordings = append(recordings, recording)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	teamRows, err := r.db.QueryContext(ctx, `
		SELECT match_key, play, station, MAX(team)
		FROM samples
		WHERE kind = 0 AND station BETWEEN 0 AND ?
		GROUP BY match_key, play, station`, field.NumStations-1)
	if err != nil {
		return nil, err
	}
	defer teamRows.Close()
	for teamRows.Next() {
		var ref MatchRef
		var station, team int
		if err := teamRows.Scan(&ref.Key, &ref.PlayNumber, &station, &team); err != nil {
			return nil, err
		}
		if position, ok := index[ref]; ok {
			recordings[position].Teams[station] = team
		}
	}
	return recordings, teamRows.Err()
}

// Play returns every sample of one play, or ErrNoData.
func (r *Recorder) Play(ctx context.Context, m MatchRef) (PlayLog, error) {
	log := PlayLog{Recording: Recording{Key: m.Key, PlayNumber: m.PlayNumber}}
	if err := r.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(started_at), 0) FROM plays WHERE match_key = ? AND play = ?`,
		m.Key, m.PlayNumber).Scan(&log.StartedAtMs); err != nil {
		return PlayLog{}, err
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT time_ms, station, team, ds, radio, rio, robot, auto, enabled, estop, astop, bypass,
		       battery, trip, missed, COALESCE(wrong, ''), ds_valid, ds_auto, ds_teleop, ds_enabled
		FROM samples
		WHERE match_key = ? AND play = ? AND kind = 0
		ORDER BY time_ms, station, id`, m.Key, m.PlayNumber)
	if err != nil {
		return PlayLog{}, err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var (
			timeMs                      int64
			station, team, trip, missed int
			battery                     float64
			wrong                       string
			states                      [13]bool
		)
		if err := rows.Scan(&timeMs, &station, &team,
			&states[0], &states[1], &states[2], &states[3], &states[4], &states[5], &states[6], &states[7], &states[8],
			&battery, &trip, &missed, &wrong,
			&states[9], &states[10], &states[11], &states[12]); err != nil {
			return PlayLog{}, err
		}
		if station < 0 || station >= field.NumStations {
			continue
		}
		found = true
		// The states are scanned in the same order as the flag bits.
		var flags uint16
		for bit, on := range states {
			if on {
				flags |= 1 << bit
			}
		}
		track := &log.Stations[station]
		track.Team = max(track.Team, team)
		track.TimeMs = append(track.TimeMs, timeMs)
		track.Flags = append(track.Flags, flags)
		track.BatteryVolts = append(track.BatteryVolts, battery)
		track.TripTimeMs = append(track.TripTimeMs, trip)
		track.MissedPackets = append(track.MissedPackets, missed)
		track.WrongStation = append(track.WrongStation, wrong)
		log.DurationMs = max(log.DurationMs, timeMs)
	}
	if err := rows.Err(); err != nil {
		return PlayLog{}, err
	}
	if !found {
		return PlayLog{}, ErrNoData
	}
	for station := range log.Stations {
		log.Teams[station] = log.Stations[station].Team
	}

	scoreRows, err := r.db.QueryContext(ctx, `
		SELECT time_ms, red, blue FROM samples
		WHERE match_key = ? AND play = ? AND kind = 1
		ORDER BY time_ms, id`, m.Key, m.PlayNumber)
	if err != nil {
		return PlayLog{}, err
	}
	defer scoreRows.Close()
	log.Score = ScoreTrack{TimeMs: []int64{}, Red: []int{}, Blue: []int{}}
	for scoreRows.Next() {
		var timeMs int64
		var red, blue int
		if err := scoreRows.Scan(&timeMs, &red, &blue); err != nil {
			return PlayLog{}, err
		}
		log.Score.TimeMs = append(log.Score.TimeMs, timeMs)
		log.Score.Red = append(log.Score.Red, red)
		log.Score.Blue = append(log.Score.Blue, blue)
	}
	return log, scoreRows.Err()
}

// TeamPlays summarizes every play a team was recorded in, newest first.
func (r *Recorder) TeamPlays(ctx context.Context, team int) ([]TeamPlay, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.id, s.match_key, s.play, COALESCE(p.started_at, 0), s.station, s.time_ms,
		       s.ds, s.robot, s.estop, s.astop, s.bypass, s.battery, s.trip, s.missed
		FROM samples s
		LEFT JOIN plays p ON p.match_key = s.match_key AND p.play = s.play
		WHERE s.kind = 0 AND s.team = ?
		ORDER BY s.match_key, s.play, s.time_ms, s.id`, team)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	plays := []TeamPlay{}
	var current *TeamPlay
	var dsWasUp, robotWasUp bool
	var lastMissed int
	for rows.Next() {
		var (
			id, startedAtMs, timeMs         int64
			key                             string
			play, station, trip, missed     int
			ds, robot, eStop, aStop, bypass bool
			battery                         float64
		)
		if err := rows.Scan(&id, &key, &play, &startedAtMs, &station, &timeMs,
			&ds, &robot, &eStop, &aStop, &bypass, &battery, &trip, &missed); err != nil {
			return nil, err
		}
		if current == nil || current.Key != key || current.PlayNumber != play {
			plays = append(plays, TeamPlay{
				Key: key, PlayNumber: play, StartedAtMs: startedAtMs,
				Station: field.Station(station).String(), firstID: id,
			})
			current = &plays[len(plays)-1]
			dsWasUp, robotWasUp, lastMissed = false, false, -1
		}
		current.DurationMs = max(current.DurationMs, timeMs)
		if dsWasUp && !ds {
			current.DSDrops++
		}
		if robotWasUp && !robot {
			current.RobotDrops++
		}
		dsWasUp, robotWasUp = ds, robot
		if robot && battery > 0 && (current.MinBatteryVolts == 0 || battery < current.MinBatteryVolts) {
			current.MinBatteryVolts = battery
		}
		current.MaxTripTimeMs = max(current.MaxTripTimeMs, trip)
		// The counter already includes packets missed before the match, so the
		// first sample only sets the baseline. A lower count means the Driver
		// Station reconnected and started over.
		switch {
		case lastMissed < 0:
		case missed >= lastMissed:
			current.MissedPackets += missed - lastMissed
		default:
			current.MissedPackets += missed
		}
		lastMissed = missed
		current.EStop = current.EStop || eStop
		current.AStop = current.AStop || aStop
		current.Bypass = current.Bypass || bypass
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(plays, func(a, b TeamPlay) int { return cmp.Compare(b.firstID, a.firstID) })
	return plays, nil
}
