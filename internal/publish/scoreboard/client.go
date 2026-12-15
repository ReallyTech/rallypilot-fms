// Package scoreboard keeps a Scoreboard results site up to date through its
// signed FMS sync API.
package scoreboard

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/publish"
)

// MaxBodySize is the largest sync body Scoreboard accepts, in bytes.
const MaxBodySize = 4 * 1024 * 1024

// requestTimeout bounds one HTTP request when the caller gives no client.
const requestTimeout = 15 * time.Second

// StringToSign is what a request's signature covers. target is the path with its
// query, exactly as sent on the wire.
func StringToSign(method, target, timestamp string, body []byte) string {
	digest := sha256.Sum256(body)
	return strings.Join([]string{"v1", method, target, timestamp, hex.EncodeToString(digest[:])}, "\n")
}

// Signature is the X-Scoreboard-Signature header value for a request.
func Signature(secret, method, target, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(StringToSign(method, target, timestamp, body)))
	return "v1=" + hex.EncodeToString(mac.Sum(nil))
}

// Status is the site's view of the event, from the status endpoint.
type Status struct {
	Revision int64 `json:"revision"`
	Season   struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
		Kind    string `json:"kind"`
		Name    string `json:"name"`
	} `json:"season"`
	PlayoffType *string `json:"playoffType"`
	EventStatus string  `json:"eventStatus"`
	LastSyncAt  string  `json:"lastSyncAt"`
}

// Warning is a problem the site accepted the upload with, such as a bracket that
// no longer matches after a correction.
type Warning struct {
	Code string `json:"code"`
	Key  string `json:"key"`
}

type syncResponse struct {
	Revision int64     `json:"revision"`
	Warnings []Warning `json:"warnings"`
}

// problem is an RFC 9457 error body from the site.
type problem struct {
	Type    string `json:"type"`
	Current Status `json:"current"`
	Errors  []struct {
		Path    string `json:"path"`
		Message string `json:"message"`
	} `json:"errors"`
}

// code is the error code: the last path segment of the problem type.
func (p problem) code() string {
	return p.Type[strings.LastIndex(p.Type, "/")+1:]
}

// reply is the HTTP status with the site's problem code when it sent one, such as
// "401 bad-signature", without a dangling space the console could not translate.
func (p problem) reply(status int) string {
	return strings.TrimSpace(fmt.Sprintf("%d %s", status, p.code()))
}

// maxReportedErrors is how many validation errors an operator message lists.
const maxReportedErrors = 3

type client struct {
	settings   publish.ScoreboardSettings
	version    string
	httpClient *http.Client
}

// New returns a Target for the current settings. version is the FMS build version
// sent as source.version.
func New(version string, httpClient *http.Client) publish.NewTarget {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: requestTimeout}
	}
	return func(settings publish.Settings) publish.Target {
		return &client{settings: settings.Scoreboard, version: version, httpClient: httpClient}
	}
}

// request sends one signed request. A 200 response is decoded into result; any
// other status comes back with its problem body and an operator-facing error,
// wrapped with publish.Stop when retrying cannot help.
func (c *client) request(ctx context.Context, method, suffix string, body []byte, result any) (int, problem, error) {
	target := strings.TrimRight(c.settings.BaseURL, "/") + "/api/fms/v1/events/" +
		url.PathEscape(c.settings.EventKey) + suffix
	request, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return 0, problem{}, publish.Stop(messages.Wrap(nil, "scoreboard.bad_url"))
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	request.Header.Set("X-Scoreboard-Key-Id", c.settings.KeyID)
	request.Header.Set("X-Scoreboard-Timestamp", timestamp)
	request.Header.Set("X-Scoreboard-Signature",
		Signature(c.settings.Secret, method, request.URL.RequestURI(), timestamp, body))
	request.Header.Set("Content-Type", "application/json")
	reply, err := c.httpClient.Do(request)
	if err != nil {
		// The cause, such as a refused connection or a timeout, tells the operator
		// where to look. It holds the URL but never the secret.
		return 0, problem{}, messages.WrapCause(nil, err, "scoreboard.connect_failed")
	}
	defer reply.Body.Close()
	data, err := io.ReadAll(io.LimitReader(reply.Body, MaxBodySize+1))
	if err != nil {
		return reply.StatusCode, problem{}, messages.WrapCause(nil, err, "scoreboard.read_failed")
	}
	if reply.StatusCode == http.StatusOK {
		if err := json.Unmarshal(data, result); err != nil {
			return http.StatusOK, problem{}, messages.Wrap(nil, "scoreboard.bad_reply")
		}
		return http.StatusOK, problem{}, nil
	}
	var issue problem
	_ = json.Unmarshal(data, &issue)
	err = failureMessage(reply.StatusCode, issue)
	switch reply.StatusCode {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
		http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity, http.StatusLocked:
		err = publish.Stop(err)
	}
	return reply.StatusCode, issue, err
}

// failureMessage says what the site rejected and what to fix.
func failureMessage(status int, issue problem) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return messages.Wrap(nil, "scoreboard.key_rejected", "reply", issue.reply(status))
	case http.StatusNotFound:
		return messages.Wrap(nil, "scoreboard.event_not_found")
	case http.StatusLocked:
		return messages.Wrap(nil, "scoreboard.event_archived")
	case http.StatusUnprocessableEntity:
		reported := []string{}
		for index, entry := range issue.Errors {
			if index == maxReportedErrors {
				break
			}
			reported = append(reported, entry.Path+" "+entry.Message)
		}
		return messages.Wrap(nil, "scoreboard.validation_failed", "errors", strings.Join(reported, "; "))
	}
	return messages.Wrap(nil, "scoreboard.upload_failed", "reply", issue.reply(status))
}

// syncBody is the upload: the published content plus the protocol fields.
type syncBody struct {
	SpecVersion int               `json:"specVersion"`
	Revision    int64             `json:"revision"`
	Source      map[string]string `json:"source"`
	Mode        string            `json:"mode"`
	publish.Content
}

// sync uploads the whole document. Full mode means matches the site has but the
// document lacks are deleted there, which is how a withdrawn schedule disappears.
func (c *client) sync(ctx context.Context, doc publish.Document, revision int64, dryRun bool) (syncResponse, int, problem, error) {
	content := doc.Content
	// Full mode requires every section, so empty ones are sent as [] rather than null.
	if content.Teams == nil {
		content.Teams = []publish.Team{}
	}
	if content.Matches == nil {
		content.Matches = []publish.Match{}
	}
	if content.Rankings == nil {
		content.Rankings = []publish.Ranking{}
	}
	if content.Alliances == nil {
		content.Alliances = []publish.Alliance{}
	}
	if content.Awards == nil {
		content.Awards = []publish.Award{}
	}
	body, err := json.Marshal(syncBody{
		SpecVersion: 1,
		Revision:    revision,
		Source:      map[string]string{"system": "RallyPilot FMS", "version": c.version},
		Mode:        "full",
		Content:     content,
	})
	if err != nil {
		return syncResponse{}, 0, problem{}, publish.Stop(messages.WrapCause(nil, err, "scoreboard.encode_failed"))
	}
	if len(body) > MaxBodySize {
		return syncResponse{}, 0, problem{}, publish.Stop(
			messages.Wrap(nil, "scoreboard.too_large", "bytes", len(body)))
	}
	suffix := "/sync"
	if dryRun {
		suffix += "?dryRun=true"
	}
	var result syncResponse
	status, issue, err := c.request(ctx, http.MethodPost, suffix, body, &result)
	for _, warning := range result.Warnings {
		slog.Warn("Scoreboard sync warning", "code", warning.Code, "key", warning.Key)
	}
	return result, status, issue, err
}

// Publish sends everything. A revision conflict, such as after restoring an older
// backup, is retried once with a revision above the site's.
func (c *client) Publish(ctx context.Context, doc publish.Document, attempt publish.Attempt) (publish.Outcome, error) {
	revision := max(time.Now().UnixMilli(), attempt.LastRevision+1)
	_, status, issue, err := c.sync(ctx, doc, revision, false)
	conflict := issue.code() == "stale-revision" || issue.code() == "revision-conflict"
	if status == http.StatusConflict && conflict {
		revision = max(time.Now().UnixMilli(), issue.Current.Revision+1, attempt.LastRevision+1)
		if _, _, _, err = c.sync(ctx, doc, revision, false); err != nil {
			// A second conflict is left to the worker's normal retry.
			err = errors.New(err.Error())
		}
	}
	return publish.Outcome{Revision: revision}, err
}

// Test checks the key, the event and its season, then validates a full upload
// with a dry run that saves nothing.
func (c *client) Test(ctx context.Context, doc publish.Document) (string, error) {
	var status Status
	if _, _, err := c.request(ctx, http.MethodGet, "/status", nil, &status); err != nil {
		return "", err
	}
	frcMismatch := doc.Event.SeasonID == "frc2026" && status.Season.ID != "frc2026"
	genericMismatch := doc.Event.SeasonID == "generic" && status.Season.Kind != "custom"
	if frcMismatch || genericMismatch {
		return "", messages.Wrap(nil, "scoreboard.season_mismatch", "site", status.Season.ID, "fms", doc.Event.SeasonID)
	}
	result, _, _, err := c.sync(ctx, doc, max(time.Now().UnixMilli(), status.Revision+1), true)
	if err != nil {
		return "", err
	}
	site := []any{"event", c.settings.EventKey, "season", status.Season.ID, "version", status.Season.Version, "revision", status.Revision}
	if len(result.Warnings) == 0 {
		return messages.New("scoreboard.test_ok", site...).String(), nil
	}
	warnings := make([]string, len(result.Warnings))
	for index, warning := range result.Warnings {
		warnings[index] = warning.Code + " " + warning.Key
	}
	site = append(site, "count", len(result.Warnings), "warnings", strings.Join(warnings, ", "))
	return messages.New("scoreboard.test_ok_warnings", site...).String(), nil
}
