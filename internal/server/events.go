package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/dxinli/claude-multi-session/internal/hooks"
	"github.com/dxinli/claude-multi-session/internal/session"
)

// eventBuffer is the number of hook frames buffered per page connection. A
// slow page drops frames; the 5-second Timeline poll reconciles.
const eventBuffer = 256

// hookFrame is one server → page event frame.
type hookFrame struct {
	Type      string           `json:"type"`
	SessionID string           `json:"sessionId"`
	Activity  session.Activity `json:"activity,omitempty"`
	Event     hooks.Event      `json:"event"`
}

// eventHub fans hook events out to the page's /api/events connections.
type eventHub struct {
	mu   sync.Mutex
	subs map[*eventSub]struct{}
}

type eventSub struct {
	ch chan []byte
	// session limits delivery to one Session; empty means every Session.
	session string
}

func newEventHub() *eventHub {
	return &eventHub{subs: make(map[*eventSub]struct{})}
}

func (h *eventHub) subscribe(filter string) *eventSub {
	sub := &eventSub{ch: make(chan []byte, eventBuffer), session: filter}
	h.mu.Lock()
	h.subs[sub] = struct{}{}
	h.mu.Unlock()
	return sub
}

func (h *eventHub) unsubscribe(sub *eventSub) {
	h.mu.Lock()
	delete(h.subs, sub)
	h.mu.Unlock()
}

// broadcast delivers data to matching subscribers without blocking. A page
// that cannot keep up loses frames instead of stalling the hook handler.
func (h *eventHub) broadcast(sessionID string, data []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.subs {
		if sub.session != "" && sub.session != sessionID {
			continue
		}
		select {
		case sub.ch <- data:
		default:
		}
	}
}

// handleEvents is the page's realtime event stream. It shares the cookie auth
// and Origin rule with the terminal WebSocket; ?session=<id> limits frames to
// one Session.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "跨域请求被拒绝")
		return
	}
	filter := r.URL.Query().Get("session")
	if filter != "" {
		if _, ok := s.mgr.Get(filter); !ok {
			writeError(w, http.StatusNotFound, session.ErrNotFound.Error())
			return
		}
	}

	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns:  []string{"*"},
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	defer c.CloseNow()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sub := s.hub.subscribe(filter)
	defer s.hub.unsubscribe(sub)

	// A reader is needed to notice the page going away; frames from the page
	// are ignored.
	go func() {
		defer cancel()
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(pingEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = c.Close(websocket.StatusNormalClosure, "")
			return
		case data := <-sub.ch:
			if err := c.Write(ctx, websocket.MessageText, data); err != nil {
				return
			}
		case <-ticker.C:
			pingCtx, stop := context.WithTimeout(ctx, 5*time.Second)
			err := c.Ping(pingCtx)
			stop()
			if err != nil {
				return
			}
		}
	}
}

// broadcastHook publishes a recorded event to the page. The payload is built
// once and shared read-only by every subscriber.
func (s *Server) broadcastHook(sessionID string, ev hooks.Event, activity session.Activity) {
	data, err := json.Marshal(hookFrame{
		Type:      "hook",
		SessionID: sessionID,
		Activity:  activity,
		Event:     ev,
	})
	if err != nil {
		s.log.Error("编码 hook 事件失败", "id", sessionID, "err", err)
		return
	}
	s.hub.broadcast(sessionID, data)
}
