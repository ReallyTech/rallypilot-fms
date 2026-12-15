package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"github.com/penguin04172/rallypilot-fms/internal/scoring"
)

// scoringPanelStatusPeriod is how often a scoring tablet hears whether its
// submission still stands, which clears it once the next match opens.
const scoringPanelStatusPeriod = 250 * time.Millisecond

// scoringPanelMessage is what a scoring tablet sends: only "submit" for now.
type scoringPanelMessage struct {
	Command string `json:"command"`
}

// scoringPanelReply tells a scoring tablet where its submission stands, or why a
// submission was refused.
type scoringPanelReply struct {
	Submitted bool   `json:"submitted"`
	Error     string `json:"error,omitempty"`
}

// handleScoringPanel keeps one scoring tablet registered for as long as its
// connection lasts, like Cheesy Arena's scoring panels: the match cannot be
// committed until every connected tablet has submitted, and a tablet that goes
// away is no longer waited for. A scorer bound
// to one alliance may not open the other's.
func (s *Server) handleScoringPanel(w http.ResponseWriter, r *http.Request, user auth.User) {
	alliance := scoring.Alliance(r.URL.Query().Get("alliance"))
	if alliance != scoring.Red && alliance != scoring.Blue {
		writeProblem(w, http.StatusUnprocessableEntity, "invalid-alliance", messages.New("scoring.choose_alliance"))
		return
	}
	if !scorerMaySide(user, alliance) {
		writeProblem(w, http.StatusForbidden, "other-alliance", messages.New("scoring.other_alliance"))
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1024)
	panel, err := s.Flow.ConnectPanel(alliance)
	if err != nil {
		return
	}
	defer s.Flow.DisconnectPanel(panel)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	commands := make(chan scoringPanelMessage)
	go func() {
		defer cancel()
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var message scoringPanelMessage
			if json.Unmarshal(data, &message) != nil {
				continue
			}
			select {
			case commands <- message:
			case <-ctx.Done():
				return
			}
		}
	}()

	ticker := time.NewTicker(scoringPanelStatusPeriod)
	defer ticker.Stop()
	lastSent := scoringPanelReply{}
	sent := false
	for {
		reply := scoringPanelReply{}
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusNormalClosure, "")
			return
		case message := <-commands:
			if message.Command == "submit" {
				if err := s.Flow.SubmitPanel(panel); errors.Is(err, scoring.ErrClosed) {
					reply.Error = messages.New("scoring.not_open").String()
				} else if err != nil {
					reply.Error = operatorMessage(err)
				} else {
					s.audit(r, user.Username, "match.panel_submit", string(alliance))
				}
			}
		case <-ticker.C:
		}
		reply.Submitted = s.Flow.PanelSubmitted(panel)
		if sent && reply == lastSent {
			continue
		}
		if writePanelReply(ctx, conn, reply) != nil {
			return
		}
		lastSent, sent = reply, true
	}
}

func writePanelReply(ctx context.Context, conn *websocket.Conn, reply scoringPanelReply) error {
	data, _ := json.Marshal(reply)
	writeCtx, cancel := context.WithTimeout(ctx, streamWriteTimeout)
	defer cancel()
	return conn.Write(writeCtx, websocket.MessageText, data)
}

// scorerMaySide reports whether user may score alliance: a scorer bound to one
// alliance scores only that one, and every other role may score either.
func scorerMaySide(user auth.User, alliance scoring.Alliance) bool {
	return user.Role != auth.RoleScorer || user.Alliance == "" || user.Alliance == string(alliance)
}
