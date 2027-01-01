package tools

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

var mentionPattern = regexp.MustCompile(`@([a-zA-Z0-9][a-zA-Z0-9._-]*)`)

// RoomMessage represents a threaded room message or direct handoff DM.
type RoomMessage struct {
	ID        string    `json:"id"`
	Room      string    `json:"room"`
	From      string    `json:"from"`
	To        string    `json:"to,omitempty"` // non-empty for direct handoff DMs
	ReplyTo   string    `json:"replyTo,omitempty"`
	Body      string    `json:"body"`
	Mentions  []string  `json:"mentions,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// ParseMentions extracts deduplicated lowercase @mention handles from text.
func ParseMentions(text string) []string {
	matches := mentionPattern.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	var out []string
	for _, m := range matches {
		handle := strings.ToLower(strings.TrimSpace(m[1]))
		if handle != "" && !slices.Contains(out, handle) {
			out = append(out, handle)
		}
	}
	return out
}

// RoomRouter manages threaded room messages, @mentions, and direct handoff DMs.
type RoomRouter struct {
	mu       sync.Mutex
	seq      int
	messages []RoomMessage
}

// NewRoomRouter constructs an empty RoomRouter.
func NewRoomRouter() *RoomRouter {
	return &RoomRouter{}
}

// Post appends a room message or direct DM and parses @mentions automatically.
func (r *RoomRouter) Post(room, from, to, replyTo, body string, now time.Time) (RoomMessage, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return RoomMessage{}, errors.New("message body is required")
	}
	room = strings.TrimSpace(room)
	if room == "" {
		room = "general"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	msg := RoomMessage{
		ID:        fmt.Sprintf("msg_%d", r.seq),
		Room:      room,
		From:      strings.TrimSpace(from),
		To:        strings.ToLower(strings.TrimSpace(to)),
		ReplyTo:   strings.TrimSpace(replyTo),
		Body:      body,
		Mentions:  ParseMentions(body),
		CreatedAt: now.UTC(),
	}
	r.messages = append(r.messages, msg)
	return msg, nil
}

// Thread returns the root message and all replies linked via ReplyTo.
func (r *RoomRouter) Thread(rootID string) []RoomMessage {
	rootID = strings.TrimSpace(rootID)
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []RoomMessage
	for _, m := range r.messages {
		if m.ID == rootID || m.ReplyTo == rootID {
			out = append(out, m)
		}
	}
	return out
}

// InboxFor returns all direct DMs sent to agent and room messages mentioning agent.
func (r *RoomRouter) InboxFor(agent string) []RoomMessage {
	target := strings.ToLower(strings.TrimSpace(agent))
	if target == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []RoomMessage
	for _, m := range r.messages {
		if m.To == target || slices.Contains(m.Mentions, target) {
			out = append(out, m)
		}
	}
	return out
}
