package fieldnet

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// connectionQuality maps device quality labels to status levels.
var connectionQuality = map[string]int{

	"caution": 1,

	"warning": 2,

	"good": 3,

	"excellent": 4,
}

var stationNames = [field.NumStations]string{
	"red1",
	"red2",
	"red3",
	"blue1",
	"blue2",
	"blue3",
}

// The VH-113 wire types live together because its API is not vendor documented.
// APStationConfiguration contains wireless settings for a station.
type APStationConfiguration struct {
	SSID   string `json:"ssid"`
	WPAKey string `json:"wpaKey"`
}

// APConfiguration contains access point channel and station settings.
type APConfiguration struct {
	Channel               int                               `json:"channel"`
	StationConfigurations map[string]APStationConfiguration `json:"stationConfigurations"`
}

// APStationStatus reports wireless telemetry for a station.
type APStationStatus struct {
	SSID              string  `json:"ssid"`
	HashedWPAKey      string  `json:"hashedWpaKey"`
	WPAKeySalt        string  `json:"wpaKeySalt"`
	IsLinked          bool    `json:"isLinked"`
	RxRateMbps        float64 `json:"rxRateMbps"`
	TxRateMbps        float64 `json:"txRateMbps"`
	SignalNoiseRatio  int     `json:"signalNoiseRatio"`
	BandwidthUsedMbps float64 `json:"bandwidthUsedMbps"`
	ConnectionQuality string  `json:"connectionQuality"`
}

// APStatus reports access point status.
type APStatus struct {
	Channel         int                         `json:"channel"`
	Status          string                      `json:"status"`
	StationStatuses map[string]*APStationStatus `json:"stationStatuses"`
}

func endpoint(address, path string) string {
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	return strings.TrimRight(address, "/") + path
}
func requestJSON(ctx context.Context, address, path, method, password string, body, output any) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var encoded bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&encoded).Encode(body); err != nil {
			return err
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint(address, path), &encoded)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	if password != "" {
		request.Header.Set("Authorization", "Bearer "+password)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(response.Body, 8192))
		message := string(data)
		if password != "" {
			message = strings.ReplaceAll(message, password, "[redacted]")
		}
		if configuration, ok := body.(*APConfiguration); ok {
			for _, station := range configuration.StationConfigurations {
				if station.WPAKey != "" {
					message = strings.ReplaceAll(message, station.WPAKey, "[redacted]")
				}
			}
		}
		// A failed login endpoint may echo the submitted credentials.
		if request, ok := body.(map[string]any); ok {
			if params, ok := request["params"].([]any); ok && len(params) == 4 {
				if args, ok := params[3].(map[string]any); ok {
					if secret, ok := args["password"].(string); ok && secret != "" {
						message = strings.ReplaceAll(message, secret, "[redacted]")
					}
				}
			}
		}
		return fmt.Errorf("HTTP %d: %s", response.StatusCode, message)
	}
	if output != nil {
		return json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(output)
	}
	return nil
}
func readAP(ctx context.Context, config AccessPointConfig) (APStatus, error) {
	var status APStatus
	err := requestJSON(ctx, config.Address, "/status", "GET", config.Password, nil, &status)
	if err != nil {
		return status, messages.WrapCause(nil, err, "network.ap_error")
	}
	return status, nil
}
func sendAP(ctx context.Context, config AccessPointConfig, desired *APConfiguration) error {
	if err := requestJSON(ctx, config.Address, "/configuration", "POST", config.Password, desired, nil); err != nil {
		return messages.WrapCause(nil, err, "network.ap_error")
	}
	return nil
}
func apMismatch(status APStatus, desired *APConfiguration) error {
	for index, name := range stationNames {
		actual := ""
		if station := status.StationStatuses[name]; station != nil {
			actual = station.SSID
		}
		expected := desired.StationConfigurations[name].SSID
		if actual != expected {
			return messages.Wrap(nil, "network.ap_ssid", "station", field.Station(index), "actual", actual, "expected", expected)
		}
	}
	if status.Status != "ACTIVE" {
		return messages.Wrap(nil, "network.ap_status", "status", status.Status)
	}
	return nil
}
func (m *Manager) configureAP(
	ctx context.Context,
	config AccessPointConfig,
	teams [field.NumStations]int,
	revision uint64,
) error {
	desired := &APConfiguration{
		Channel:               config.Channel,
		StationConfigurations: map[string]APStationConfiguration{},
	}
	for index, team := range teams {
		if team == 0 {
			continue
		}
		if m.keys == nil {
			return messages.Wrap(nil, "network.ap_missing_key", "station", field.Station(index), "team", team)
		}
		key, err := m.keys(ctx, team)
		if err != nil {
			return messages.Wrap(nil, "network.ap_key_failed", "station", field.Station(index), "team", team)
		}
		desired.StationConfigurations[stationNames[index]] = APStationConfiguration{
			SSID:   strconv.Itoa(team),
			WPAKey: key,
		}
	}
	if err := sendAP(ctx, config, desired); err != nil {
		return err
	}
	m.mu.Lock()
	if revision == m.revision {
		m.desired = desired
	}
	m.mu.Unlock()
	var last error
	for {
		status, err := readAP(ctx, config)
		if err == nil {
			err = apMismatch(status, desired)
		}
		if err == nil {
			return nil
		}
		last = err
		if pause(ctx, 250*time.Millisecond) != nil {
			return fmt.Errorf("%v: %w", last, ctx.Err())
		}
	}
}
func (m *Manager) runAP(ctx context.Context) {
	episode := false
	period := time.Second
	for ctx.Err() == nil {
		config, revision := m.snapshot()
		if config.AccessPoint.Enabled {
			status, err := readAP(ctx, config.AccessPoint)
			// Only an access point that does not answer backs off; one that answers
			// with an error is read every second, so its recovery shows at once.
			readErr := err
			state := StateOK
			if err == nil {
				if status.Status == "CONFIGURING" {
					state = StateConfiguring
				} else if status.Status != "ACTIVE" {
					err = messages.Wrap(nil, "network.ap_status", "status", status.Status)
				}
				m.mu.Lock()
				desired := m.desired
				if revision == m.revision {
					for index, name := range stationNames {
						wifi := WifiStatus{}
						if station := status.StationStatuses[name]; station != nil {
							wifi.Team, _ = strconv.Atoi(station.SSID)
							wifi.Linked = station.IsLinked
							wifi.Quality = connectionQuality[station.ConnectionQuality]
							wifi.SignalNoiseDb = station.SignalNoiseRatio
							wifi.RxMbps = station.RxRateMbps
							wifi.TxMbps = station.TxRateMbps
							wifi.BandwidthMbps = station.BandwidthUsedMbps
						}
						m.status.Wifi[index] = wifi
					}
				}
				m.mu.Unlock()
				mismatch := desired != nil && status.Status == "ACTIVE" && apMismatch(status, desired) != nil
				if mismatch && !episode {
					select {
					case m.gate <- struct{}{}:
						m.log.Warn("Access point configuration drift detected")
						err = sendAP(ctx, config.AccessPoint, desired)
						<-m.gate
						episode = true
					default:
					}
				} else if !mismatch {
					episode = false
				}
			}
			m.record("access_point", revision, state, err)
			period = retryPeriod(period, time.Second, readErr)
		}
		if pause(ctx, period) != nil {
			return
		}
	}
}
