package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/dxinli/claude-multi-session/internal/session"
)

const (
	// inputLimit is the maximum size of one client frame.
	inputLimit = 64 * 1024
	// frameMax is the largest output frame sent; chunks are coalesced to it.
	frameMax  = 256 * 1024
	pingEvery = 30 * time.Second
)

// clientMessage is a client → server frame.
type clientMessage struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// serverMessage is a server → client frame.
type serverMessage struct {
	Type     string `json:"type"`
	Data     string `json:"data,omitempty"`
	ExitCode int    `json:"exitCode,omitempty"`
}

// attachTarget is the small surface a Session or a Terminal exposes to an
// Attach WebSocket.
type attachTarget interface {
	Subscribe() (*session.Subscriber, []byte)
	Unsubscribe(*session.Subscriber)
	WriteInput([]byte) error
	Resize(cols, rows int) error
	Done() <-chan struct{}
	ExitCode() int
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("session")
	sess, ok := s.mgr.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	}
	s.serveAttach(w, r, sess)
}

// serveAttach runs one Attach WebSocket. Sessions and Terminals share the frame
// shape: scrollback replay first, then live output, input/resize from the
// client, and a final exit frame.
func (s *Server) serveAttach(w http.ResponseWriter, r *http.Request, target attachTarget) {
	// The Origin must name the request Host. coder/websocket's own check is
	// disabled below because this check covers the same rule explicitly.
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "跨域请求被拒绝")
		return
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

	sub, snapshot := target.Subscribe()
	defer target.Unsubscribe(sub)

	// websocket.Conn allows one writer at a time; the replay, the live stream,
	// and the exit frame all go through this lock.
	var writeMu sync.Mutex
	write := func(ctx context.Context, msg serverMessage) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return writeMsg(ctx, c, msg)
	}

	// Replay first, then the live stream, with no gap: Subscribe took the
	// snapshot under the same lock that registers the subscriber. Each frame
	// holds at most frameMax bytes, so a large snapshot is split.
	for len(snapshot) > 0 {
		n := len(snapshot)
		if n > frameMax {
			n = frameMax
		}
		if err := write(ctx, serverMessage{Type: "scrollback", Data: b64(snapshot[:n])}); err != nil {
			return
		}
		snapshot = snapshot[n:]
	}

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case chunk, ok := <-sub.Out:
				if !ok {
					return
				}
				for len(chunk) > 0 {
					n := len(chunk)
					if n > frameMax {
						n = frameMax
					}
					if err := write(ctx, serverMessage{Type: "output", Data: b64(chunk[:n])}); err != nil {
						return
					}
					chunk = chunk[n:]
				}
			}
		}
	}()

	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer cancel()
		s.readClient(ctx, c, target)
	}()

	select {
	case <-ctx.Done():
	case <-target.Done():
		ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
		_ = write(ctx2, serverMessage{Type: "exit", ExitCode: target.ExitCode()})
		cancel2()
	}

	cancel()
	<-writerDone
	<-readerDone
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// readClient handles input and resize frames until the client goes away.
func (s *Server) readClient(ctx context.Context, c *websocket.Conn, target attachTarget) {
	for {
		// A client that sends no frame for a while is liveness-checked with a
		// ping; a dead connection then closes instead of lingering.
		receiveCtx, stop := context.WithTimeout(ctx, pingEvery+15*time.Second)
		typ, data, err := c.Read(receiveCtx)
		stop()
		if err != nil {
			if ctx.Err() == nil && websocket.CloseStatus(err) == -1 {
				pingCtx, pingStop := context.WithTimeout(ctx, 5*time.Second)
				perr := c.Ping(pingCtx)
				pingStop()
				if perr == nil {
					continue
				}
			}
			return
		}
		if typ != websocket.MessageText || len(data) > inputLimit {
			continue
		}
		var msg clientMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "input":
			b, err := base64.StdEncoding.DecodeString(msg.Data)
			if err != nil {
				continue
			}
			if err := target.WriteInput(b); err != nil {
				return
			}
		case "resize":
			if err := target.Resize(msg.Cols, msg.Rows); err != nil {
				return
			}
		}
	}
}

func writeMsg(ctx context.Context, c *websocket.Conn, msg serverMessage) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return c.Write(ctx, websocket.MessageText, data)
}

func b64(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

// sameOrigin reports whether the Origin header names the request Host. Missing
// Origin (non-browser clients) is allowed; the token cookie is still required.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	host := r.Host
	return strings.HasSuffix(origin, "://"+host)
}
