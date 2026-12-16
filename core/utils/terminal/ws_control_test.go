package terminal

import (
	"bytes"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1Panel-dev/1Panel/core/global"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
)

type blockedWriteListener struct {
	net.Listener
	armed   atomic.Bool
	blocked chan struct{}
	release chan struct{}
}

func (l *blockedWriteListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &blockedWriteConn{Conn: c, listener: l}, nil
}

type blockedWriteConn struct {
	net.Conn
	listener *blockedWriteListener
}

func (c *blockedWriteConn) Write(p []byte) (int, error) {
	if c.listener.armed.Swap(false) {
		close(c.listener.blocked)
		<-c.listener.release
	}
	return c.Conn.Write(p)
}

func controlTestWebSockets(t *testing.T) (client, peer *websocket.Conn, gate *blockedWriteListener) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		accepted <- conn
	}))
	gate = &blockedWriteListener{Listener: server.Listener, blocked: make(chan struct{}), release: make(chan struct{})}
	server.Listener = gate
	server.Start()
	t.Cleanup(server.Close)
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	select {
	case peer = <-accepted:
		t.Cleanup(func() { _ = peer.Close() })
	case <-time.After(5 * time.Second):
		t.Fatal("WebSocket upgrade did not finish")
	}
	return
}

type recordedStdin struct{ bytes.Buffer }

func (p *recordedStdin) Close() error { return nil }

func startControlTestReader(t *testing.T, session *LogicSshWsSession) <-chan bool {
	t.Helper()
	old := global.LOG
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	global.LOG = logger
	quit := make(chan bool, 1)
	finished := make(chan struct{})
	go func() { defer close(finished); session.receiveWsMsg(quit) }()
	t.Cleanup(func() {
		_ = session.wsConn.Close()
		<-finished
		global.LOG = old
	})
	return quit
}

func TestSshSessionDiscardsMalformedInput(t *testing.T) {
	const broken = "bHM=!!!"
	if data, err := base64.StdEncoding.DecodeString(broken); len(data) == 0 || err == nil {
		t.Fatal("fixture must decode to a partial command and an error")
	}
	client, peer, _ := controlTestWebSockets(t)
	stdin := new(recordedStdin)
	quit := startControlTestReader(t, &LogicSshWsSession{stdinPipe: stdin, wsConn: peer})
	for _, frame := range []string{
		`{"type":"cmd","data":"` + broken + `"}`,
		`{"type":"cmd","data":"YmFk","rows":"not an integer"}`,
	} {
		if err := client.WriteMessage(websocket.TextMessage, []byte(frame)); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.WriteControl(websocket.CloseMessage, nil, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-quit:
		if stdin.Len() != 0 {
			t.Fatalf("invalid frames wrote %q to stdin", stdin.Bytes())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reader did not process the close frame")
	}
}

func TestSshSessionControlDeadlineWithBlockedDataWrite(t *testing.T) {
	client, peer, gate := controlTestWebSockets(t)
	session := &LogicSshWsSession{wsConn: peer}
	quit := startControlTestReader(t, session)
	gate.armed.Store(true)
	dataDone := make(chan struct{})
	go func() { defer close(dataDone); _ = session.writeMessage([]byte("output")) }()
	defer func() { close(gate.release); <-dataDone }()
	select {
	case <-gate.blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("data frame did not reach the blocked network write")
	}
	if err := client.WriteControl(websocket.PingMessage, []byte("ping"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	closeResult := make(chan error, 1)
	go func() { closeResult <- session.WriteClose() }()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	select {
	case err := <-closeResult:
		if e, ok := err.(net.Error); !ok || !e.Timeout() {
			t.Fatalf("close error = %v; want deadline exceeded", err)
		}
	case <-deadline.C:
		t.Fatal("close deadline was blocked behind the data writer")
	}
	select {
	case <-quit:
	case <-deadline.C:
		t.Fatal("Ping handler did not return after its Pong deadline")
	}
}
