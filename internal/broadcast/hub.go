// Package broadcast sends display updates by topic. A topic is repackaged only
// when its own data changes, and a new subscriber first receives the current
// value of every state topic it asks for, so a reconnect never misses anything.
package broadcast

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"sync"
)

// Topic names one kind of information.
type Topic string

// subscriberQueue is how many frames may wait for a slow subscriber.
const subscriberQueue = 64

// Frame is one message to a subscriber. Seq increases per topic.
type Frame struct {
	Type string          `json:"type"`
	Seq  uint64          `json:"seq"`
	Data json.RawMessage `json:"data"`
}

// channel is one topic. A state topic has a producer and keeps its last frame;
// an event topic has neither.
type channel struct {
	mu       sync.Mutex
	producer func(context.Context) (any, error)
	current  *Frame
	sequence uint64
}

// Hub holds the topics and their subscribers.
type Hub struct {
	mu            sync.Mutex
	channels      map[Topic]*channel
	subscriptions map[*Subscription]map[Topic]bool
}

// NewHub returns a Hub with no topics.
func NewHub() *Hub {
	return &Hub{channels: make(map[Topic]*channel), subscriptions: make(map[*Subscription]map[Topic]bool)}
}

// AddState registers a state topic and packages its first value.
func (h *Hub) AddState(topic Topic, producer func(context.Context) (any, error)) {
	h.mu.Lock()
	h.channels[topic] = &channel{producer: producer}
	h.mu.Unlock()
	h.Notify(topic)
}

// AddEvent registers an event topic, sent only to those subscribed at the time.
func (h *Hub) AddEvent(topic Topic) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.channels[topic] = &channel{}
}

func (h *Hub) lookup(topic Topic) *channel {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.channels[topic]
}

// Notify repackages a state topic and sends it when it changed. Producers run
// outside the hub lock, one at a time per topic, so a slow read delays only its
// own topic and an older value can never overwrite a newer one.
func (h *Hub) Notify(topic Topic) {
	channel := h.lookup(topic)
	if channel == nil || channel.producer == nil {
		return
	}
	channel.mu.Lock()
	defer channel.mu.Unlock()
	payload, err := channel.producer(context.Background())
	if err != nil {
		slog.Error("broadcast producer failed", "topic", topic, "error", err)
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		slog.Error("broadcast encoding failed", "topic", topic, "error", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if channel.current != nil && bytes.Equal(channel.current.Data, data) {
		return
	}
	channel.sequence++
	frame := Frame{Type: string(topic), Seq: channel.sequence, Data: data}
	channel.current = &frame
	h.sendLocked(topic, frame)
}

// Emit sends an event to the current subscribers of an event topic.
func (h *Hub) Emit(topic Topic, payload any) {
	channel := h.lookup(topic)
	if channel == nil || channel.producer != nil {
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		slog.Error("broadcast encoding failed", "topic", topic, "error", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	channel.sequence++
	h.sendLocked(topic, Frame{Type: string(topic), Seq: channel.sequence, Data: data})
}

// sendLocked never waits: a subscriber whose queue is full is closed, and its
// reconnect receives every current value again.
func (h *Hub) sendLocked(topic Topic, frame Frame) {
	for subscription, topics := range h.subscriptions {
		if !topics[topic] {
			continue
		}
		select {
		case subscription.messages <- frame:
		default:
			h.closeLocked(subscription)
		}
	}
}

// Subscription is one subscriber's queue.
type Subscription struct {
	hub      *Hub
	messages chan Frame
}

// Subscribe queues the current value of each state topic and registers the
// subscriber under one lock, so nothing is missed or sent twice in between.
func (h *Hub) Subscribe(topics []Topic) *Subscription {
	h.mu.Lock()
	defer h.mu.Unlock()
	subscription := &Subscription{hub: h, messages: make(chan Frame, max(subscriberQueue, len(topics)))}
	selected := make(map[Topic]bool)
	for _, topic := range topics {
		if selected[topic] {
			continue
		}
		selected[topic] = true
		if channel := h.channels[topic]; channel != nil && channel.current != nil {
			subscription.messages <- *channel.current
		}
	}
	h.subscriptions[subscription] = selected
	return subscription
}

// Messages delivers frames; it closes when the subscription ends.
func (s *Subscription) Messages() <-chan Frame { return s.messages }

// Close ends the subscription.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.closeLocked(s)
}

func (h *Hub) closeLocked(subscription *Subscription) {
	if _, exists := h.subscriptions[subscription]; exists {
		delete(h.subscriptions, subscription)
		close(subscription.messages)
	}
}
