// Package obsws talks to OBS Studio through its built-in WebSocket server
// (protocol version 5, OBS 28 and later).
package obsws

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Operation codes of the protocol.
const (
	opHello           = 0
	opIdentify        = 1
	opIdentified      = 2
	opEvent           = 5
	opRequest         = 6
	opRequestResponse = 7
)

// rpcVersion is the protocol version this client speaks.
const rpcVersion = 1

// subscribeOutputs asks for output events, such as RecordStateChanged.
const subscribeOutputs = 1 << 6

// closeAuthenticationFailed is the close code OBS sends for a wrong password.
const closeAuthenticationFailed = 4009

// readLimit bounds one message; scene and input lists are small.
const readLimit = 1 << 20

// Status codes OBS answers a request with.
const (
	CodeOutputRunning    = 500
	CodeOutputNotRunning = 501
	CodeResourceNotFound = 600
)

// ErrAuthentication means OBS refused the password.
var ErrAuthentication = errors.New("obs refused the password")

// ErrClosed means the connection is gone.
var ErrClosed = errors.New("obs connection closed")

// RequestError is a request OBS answered with a failure.
type RequestError struct {
	Request string
	Code    int
	Comment string
}

func (e *RequestError) Error() string {
	if e.Comment == "" {
		return fmt.Sprintf("%s: status %d", e.Request, e.Code)
	}
	return fmt.Sprintf("%s: %s", e.Request, e.Comment)
}

// HasCode reports whether err is a request failure with the given status code.
func HasCode(err error, code int) bool {
	var failure *RequestError
	return errors.As(err, &failure) && failure.Code == code
}

// Event is something OBS reports without being asked.
type Event struct {
	Type string          `json:"eventType"`
	Data json.RawMessage `json:"eventData"`
}

type envelope struct {
	Op   int             `json:"op"`
	Data json.RawMessage `json:"d"`
}

type requestStatus struct {
	Result  bool   `json:"result"`
	Code    int    `json:"code"`
	Comment string `json:"comment"`
}

type response struct {
	Type   string          `json:"requestType"`
	ID     string          `json:"requestId"`
	Status requestStatus   `json:"requestStatus"`
	Data   json.RawMessage `json:"responseData"`
}

// Client is one identified connection to OBS.
type Client struct {
	conn *websocket.Conn
	// LocalIP is this computer's address as OBS reached it, which is where OBS
	// finds the FMS pages it shows.
	LocalIP string
	// Version is the OBS WebSocket server's version.
	Version string

	events chan Event
	done   chan struct{}

	mu      sync.Mutex
	nextID  int
	pending map[string]chan response
	err     error
}

// Dial connects to OBS at host:port and identifies, with the password when OBS
// asks for one.
func Dial(ctx context.Context, host string, port int, password string) (*Client, error) {
	var localIP string
	var localMu sync.Mutex
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, address)
			if err == nil {
				if tcp, ok := conn.LocalAddr().(*net.TCPAddr); ok {
					localMu.Lock()
					localIP = tcp.IP.String()
					localMu.Unlock()
				}
			}
			return conn, err
		},
	}
	url := "ws://" + net.JoinHostPort(host, strconv.Itoa(port))
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPClient:   &http.Client{Transport: transport},
		Subprotocols: []string{"obswebsocket.json"},
	})
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(readLimit)
	localMu.Lock()
	client := &Client{
		conn:    conn,
		LocalIP: localIP,
		events:  make(chan Event, 32),
		done:    make(chan struct{}),
		pending: map[string]chan response{},
	}
	localMu.Unlock()
	if err := client.identify(ctx, password); err != nil {
		conn.CloseNow()
		return nil, err
	}
	go client.read()
	return client, nil
}

func (c *Client) identify(ctx context.Context, password string) error {
	var hello struct {
		Version        string `json:"obsWebSocketVersion"`
		Authentication *struct {
			Challenge string `json:"challenge"`
			Salt      string `json:"salt"`
		} `json:"authentication"`
	}
	if err := c.expect(ctx, opHello, &hello); err != nil {
		return err
	}
	c.Version = hello.Version
	identify := map[string]any{"rpcVersion": rpcVersion, "eventSubscriptions": subscribeOutputs}
	if hello.Authentication != nil {
		identify["authentication"] = authentication(password, hello.Authentication.Salt, hello.Authentication.Challenge)
	}
	if err := wsjson.Write(ctx, c.conn, map[string]any{"op": opIdentify, "d": identify}); err != nil {
		return err
	}
	return c.expect(ctx, opIdentified, nil)
}

// authentication is the protocol's answer to a password challenge.
func authentication(password, salt, challenge string) string {
	secret := sha256.Sum256([]byte(password + salt))
	answer := sha256.Sum256([]byte(base64.StdEncoding.EncodeToString(secret[:]) + challenge))
	return base64.StdEncoding.EncodeToString(answer[:])
}

func (c *Client) expect(ctx context.Context, op int, into any) error {
	var message envelope
	if err := wsjson.Read(ctx, c.conn, &message); err != nil {
		if websocket.CloseStatus(err) == closeAuthenticationFailed {
			return ErrAuthentication
		}
		return err
	}
	if message.Op != op {
		return fmt.Errorf("obs sent op %d, expected %d", message.Op, op)
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(message.Data, into)
}

func (c *Client) read() {
	var failure error
	for {
		var message envelope
		if err := wsjson.Read(context.Background(), c.conn, &message); err != nil {
			failure = err
			break
		}
		switch message.Op {
		case opRequestResponse:
			var answer response
			if json.Unmarshal(message.Data, &answer) != nil {
				continue
			}
			c.mu.Lock()
			waiting := c.pending[answer.ID]
			delete(c.pending, answer.ID)
			c.mu.Unlock()
			if waiting != nil {
				waiting <- answer
			}
		case opEvent:
			var event Event
			if json.Unmarshal(message.Data, &event) != nil {
				continue
			}
			select {
			case c.events <- event:
			default:
				// A slow reader misses events rather than stalling replies.
			}
		}
	}
	c.mu.Lock()
	c.err = fmt.Errorf("%w: %v", ErrClosed, failure)
	for id, waiting := range c.pending {
		close(waiting)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	close(c.done)
}

// Events delivers what OBS reports. It is never closed; watch Done instead.
func (c *Client) Events() <-chan Event { return c.events }

// Done is closed when the connection ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close ends the connection.
func (c *Client) Close() {
	c.conn.Close(websocket.StatusNormalClosure, "")
}

// Call sends a request and decodes the reply into out, which may be nil.
func (c *Client) Call(ctx context.Context, request string, data any, out any) error {
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return err
	}
	c.nextID++
	id := strconv.Itoa(c.nextID)
	reply := make(chan response, 1)
	c.pending[id] = reply
	c.mu.Unlock()

	body := map[string]any{"requestType": request, "requestId": id}
	if data != nil {
		body["requestData"] = data
	}
	if err := wsjson.Write(ctx, c.conn, map[string]any{"op": opRequest, "d": body}); err != nil {
		c.forget(id)
		return err
	}
	select {
	case <-ctx.Done():
		c.forget(id)
		return ctx.Err()
	case answer, ok := <-reply:
		if !ok {
			return ErrClosed
		}
		if !answer.Status.Result {
			return &RequestError{Request: request, Code: answer.Status.Code, Comment: answer.Status.Comment}
		}
		if out == nil || len(answer.Data) == 0 {
			return nil
		}
		return json.Unmarshal(answer.Data, out)
	}
}

func (c *Client) forget(id string) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}
