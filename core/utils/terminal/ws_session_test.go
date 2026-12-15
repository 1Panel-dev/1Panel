package terminal

import (
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const wsTestTimeout = 5 * time.Second

type gatedWSListener struct {
	net.Listener
	armed   atomic.Bool
	writing chan struct{}
	release chan struct{}
}

func (l *gatedWSListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &gatedWSConn{Conn: conn, listener: l}, nil
}

type gatedWSConn struct {
	net.Conn
	listener *gatedWSListener
}

func (c *gatedWSConn) Write(p []byte) (int, error) {
	if c.listener.armed.Swap(false) {
		close(c.listener.writing)
		<-c.listener.release
	}
	return c.Conn.Write(p)
}

func newTestWSPair(t *testing.T) (*websocket.Conn, *websocket.Conn, *gatedWSListener) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		accepted <- conn
	}))
	gate := &gatedWSListener{Listener: server.Listener, writing: make(chan struct{}), release: make(chan struct{})}
	server.Listener = gate
	server.Start()
	t.Cleanup(server.Close)
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	select {
	case peer := <-accepted:
		t.Cleanup(func() { _ = peer.Close() })
		return client, peer, gate
	case <-time.After(wsTestTimeout):
		t.Fatal("server WebSocket not ready")
		return nil, nil, nil
	}
}

func readTerminalOutput(conn *websocket.Conn) (string, error) {
	var msg WsMsg
	if err := conn.ReadJSON(&msg); err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(msg.Data)
	return string(data), err
}

func TestSshSessionKeepsOutputProducedDuringWebSocketWrite(t *testing.T) {
	client, peer, gate := newTestWSPair(t)
	unblock := true
	defer func() {
		if unblock {
			close(gate.release)
		}
	}()
	output := new(safeBuffer)
	session := &LogicSshWsSession{comboOutput: output, wsConn: peer, done: make(chan struct{})}
	quit := make(chan bool, 3)
	done := make(chan struct{})
	gate.armed.Store(true)
	_, _ = output.Write([]byte("first"))
	go func() {
		defer close(done)
		session.sendComboOutput(quit)
	}()
	t.Cleanup(func() {
		session.Close()
		select {
		case <-done:
		case <-time.After(wsTestTimeout):
			t.Error("output goroutine did not stop")
		}
	})

	select {
	case <-gate.writing:
	case <-time.After(wsTestTimeout):
		t.Fatal("first output frame never reached network write")
	}
	written := make(chan struct{})
	go func() {
		_, _ = output.Write([]byte("second"))
		close(written)
	}()
	select {
	case <-written:
	case <-time.After(wsTestTimeout):
		t.Fatal("buffer producer blocked behind the WebSocket write")
	}
	close(gate.release)
	unblock = false

	if err := client.SetReadDeadline(time.Now().Add(wsTestTimeout)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"first", "second"} {
		got, err := readTerminalOutput(client)
		if err != nil || got != want {
			t.Fatalf("read terminal output = %q, %v; want %q", got, err, want)
		}
	}
}

func TestSshSessionConcurrentOutput(t *testing.T) {
	client, peer, _ := newTestWSPair(t)
	output := new(safeBuffer)
	session := &LogicSshWsSession{comboOutput: output, wsConn: peer, done: make(chan struct{})}
	quit := make(chan bool, 3)
	done := make(chan struct{})
	go func() {
		defer close(done)
		session.sendComboOutput(quit)
	}()
	t.Cleanup(func() {
		session.Close()
		select {
		case <-done:
		case <-time.After(wsTestTimeout):
			t.Error("output goroutine did not stop")
		}
	})
	const chunks = 160
	producerDone := make(chan struct{})
	go func() {
		defer close(producerDone)
		for range chunks {
			_, _ = output.Write([]byte("x"))
			time.Sleep(time.Millisecond)
		}
	}()
	t.Cleanup(func() { <-producerDone })
	if err := client.SetReadDeadline(time.Now().Add(wsTestTimeout)); err != nil {
		t.Fatal(err)
	}
	var received strings.Builder
	for received.Len() < chunks {
		data, err := readTerminalOutput(client)
		if err != nil {
			t.Fatalf("received %d/%d bytes: %v", received.Len(), chunks, err)
		}
		received.WriteString(data)
	}
	if want := strings.Repeat("x", chunks); received.String() != want {
		t.Fatalf("received %q; want %q", received.String(), want)
	}
}

func TestSshSessionOutputHeartbeatPongAndClose(t *testing.T) {
	client, peer, gate := newTestWSPair(t)
	unblocked := false
	defer func() {
		if !unblocked {
			close(gate.release)
		}
	}()
	session := &LogicSshWsSession{comboOutput: new(safeBuffer), wsConn: peer, done: make(chan struct{})}
	quit := make(chan bool, 3)
	gate.armed.Store(true)
	_, _ = session.comboOutput.Write([]byte("output"))
	session.Start(quit)
	t.Cleanup(func() {
		session.Close()
		_ = peer.Close()
		for range 2 {
			select {
			case <-quit:
			case <-time.After(wsTestTimeout):
				t.Error("session goroutine did not stop")
				return
			}
		}
	})
	select {
	case <-gate.writing:
	case <-time.After(wsTestTimeout):
		t.Fatal("output frame never reached network write")
	}
	var pong string
	client.SetPongHandler(func(data string) error {
		pong = data
		return nil
	})
	deadline := time.Now().Add(wsTestTimeout)
	if err := client.SetReadDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	if err := client.WriteControl(websocket.PingMessage, []byte("ping"), deadline); err != nil {
		t.Fatal(err)
	}
	wantHeartbeat := WsMsg{Type: WsMsgHeartbeat, Timestamp: 42}
	if err := client.WriteJSON(wantHeartbeat); err != nil {
		t.Fatal(err)
	}
	close(gate.release)
	unblocked = true
	if got, err := readTerminalOutput(client); err != nil || got != "output" {
		t.Fatalf("read terminal output = %q, %v", got, err)
	}
	var heartbeat WsMsg
	if err := client.ReadJSON(&heartbeat); err != nil || heartbeat != wantHeartbeat || pong != "ping" {
		t.Fatalf("heartbeat = %+v, pong = %q, read error = %v", heartbeat, pong, err)
	}
	if err := session.WriteClose(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNoStatusReceived) {
		t.Fatalf("read after session close = %v; want WebSocket close frame", err)
	}
}
