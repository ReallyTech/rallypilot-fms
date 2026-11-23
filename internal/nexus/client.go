// Package nexus connects FMS to Nexus for FRC (frc.nexus): it tells Nexus when
// matches start, results post and breaks run, so Nexus can queue teams, and it
// reads lineups, announcements and pit addresses back.
package nexus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the Nexus site.
const DefaultBaseURL = "https://frc.nexus"

const (
	requestTimeout = 15 * time.Second
	readLimit      = 4 << 20
)

// ErrKey means Nexus refused the key: missing, wrong or disabled.
var ErrKey = errors.New("nexus refused the key")

// ErrEventNotFound means Nexus does not know the event code.
var ErrEventNotFound = errors.New("nexus does not know the event")

// Match is one match as Nexus lists it.
type Match struct {
	// Label is Nexus's name, such as "Practice 1", "Qualification 24",
	// "Qualification 24 Replay", "Playoff 8" or "Final 1".
	Label string `json:"label"`
	// Status is "Queuing soon", "Now queuing", "On deck" or "On field".
	Status    string     `json:"status"`
	RedTeams  []*string  `json:"redTeams"`
	BlueTeams []*string  `json:"blueTeams"`
	Times     MatchTimes `json:"times"`
	// BreakAfter names a break that follows the match, such as "Lunch".
	BreakAfter *string `json:"breakAfter"`
	ReplayOf   *string `json:"replayOf"`
}

// MatchTimes are Unix milliseconds; Nexus leaves unknown ones null.
type MatchTimes struct {
	ScheduledStartTime   *int64 `json:"scheduledStartTime"`
	EstimatedQueueTime   *int64 `json:"estimatedQueueTime"`
	EstimatedOnDeckTime  *int64 `json:"estimatedOnDeckTime"`
	EstimatedOnFieldTime *int64 `json:"estimatedOnFieldTime"`
	EstimatedStartTime   *int64 `json:"estimatedStartTime"`
}

// Announcement is a message the event posted to teams.
type Announcement struct {
	ID           string `json:"id"`
	Announcement string `json:"announcement"`
	PostedTime   int64  `json:"postedTime"`
}

// PartsRequest is a team asking other teams for parts.
type PartsRequest struct {
	ID              string `json:"id"`
	Parts           string `json:"parts"`
	RequestedByTeam string `json:"requestedByTeam"`
	PostedTime      int64  `json:"postedTime"`
}

// EventStatus is the live state of an event in Nexus.
type EventStatus struct {
	EventKey      string         `json:"eventKey"`
	DataAsOfTime  int64          `json:"dataAsOfTime"`
	NowQueuing    *string        `json:"nowQueuing"`
	Matches       []Match        `json:"matches"`
	Announcements []Announcement `json:"announcements"`
	PartsRequests []PartsRequest `json:"partsRequests"`
}

// AutoQueue event kinds, as Nexus's AutoQueue expects them from an FMS.
const (
	EventMatchStart = "match-start"
	EventPostScores = "post-scores"
	EventBreakStart = "break-start"
	EventBreakEnd   = "break-end"
)

// AutoQueueEvent is one thing that happened on the field.
type AutoQueueEvent struct {
	Event       string `json:"event"`
	Match       string `json:"match,omitempty"`
	MatchNumber int    `json:"matchNumber,omitempty"`
	// Winner is "red", "blue" or "tie" when scores post.
	Winner      string `json:"winner,omitempty"`
	DurationSec int    `json:"duration,omitempty"`
}

// Client calls the Nexus API.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient returns a client for the Nexus site, or for baseURL when given.
func NewClient(baseURL string, httpClient *http.Client) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: requestTimeout}
	}
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: httpClient}
}

// StatusError is an answer Nexus gave that FMS cannot use.
type StatusError struct {
	Status  int
	Message string
}

func (e *StatusError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("status %d", e.Status)
	}
	return fmt.Sprintf("status %d: %s", e.Status, e.Message)
}

func (c *Client) eventPath(eventCode, rest string) string {
	return c.BaseURL + "/api/v1/event/" + url.PathEscape(eventCode) + rest
}

// EventStatus reads the event's live status with an API key.
func (c *Client) EventStatus(ctx context.Context, eventCode, apiKey string) (EventStatus, error) {
	var status EventStatus
	err := c.get(ctx, c.eventPath(eventCode, ""), apiKey, &status)
	return status, err
}

// Pits reads each team's pit address, keyed by team number.
func (c *Client) Pits(ctx context.Context, eventCode, apiKey string) (map[string]string, error) {
	pits := map[string]string{}
	err := c.get(ctx, c.eventPath(eventCode, "/pits"), apiKey, &pits)
	return pits, err
}

// AutoQueue sends one field event and returns Nexus's reply text.
func (c *Client) AutoQueue(ctx context.Context, eventCode, key string, event AutoQueueEvent) (string, error) {
	body, err := json.Marshal(event)
	if err != nil {
		return "", err
	}
	address := c.eventPath(eventCode, "/auto-queue") + "?key=" + url.QueryEscape(key)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	var reply struct {
		Response string `json:"response"`
	}
	if err := c.do(request, &reply); err != nil {
		return "", err
	}
	return reply.Response, nil
}

func (c *Client) get(ctx context.Context, address, apiKey string, into any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Nexus-Api-Key", apiKey)
	return c.do(request, into)
}

func (c *Client) do(request *http.Request, into any) error {
	request.Header.Set("Accept", "application/json")
	response, err := c.HTTP.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, readLimit))
	if err != nil {
		return err
	}
	switch {
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return ErrKey
	case response.StatusCode == http.StatusNotFound:
		return ErrEventNotFound
	case response.StatusCode != http.StatusOK:
		return &StatusError{Status: response.StatusCode, Message: replyText(body)}
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("nexus reply: %w", err)
	}
	return nil
}

// replyText is the readable part of an error reply, which Nexus sends as JSON
// with a response field or as plain text.
func replyText(body []byte) string {
	var reply struct {
		Response string `json:"response"`
	}
	if json.Unmarshal(body, &reply) == nil && reply.Response != "" {
		return reply.Response
	}
	text := strings.TrimSpace(string(body))
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}
