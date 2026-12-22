package terminal

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
)

type recordingAttachmentBackend struct {
	sessionBackend
	stdin bytes.Buffer
}

func (b *recordingAttachmentBackend) Write(data []byte) (int, error) {
	return b.stdin.Write(data)
}

func TestAttachmentDiscardsMalformedCommandFrames(t *testing.T) {
	oldLogger := global.LOG
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	global.LOG = logger
	t.Cleanup(func() { global.LOG = oldLogger })

	backend := new(recordingAttachmentBackend)
	finished := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		upgrader := websocket.Upgrader{}
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		a := &attachment{sess: &Session{backend: backend}, ws: ws, done: make(chan struct{})}
		a.Run()
	}))
	defer server.Close()

	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = client.Close()
		<-finished
	}()
	deadline := time.Now().Add(5 * time.Second)
	if err := client.SetWriteDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	for _, frame := range []string{
		`{"type":"cmd","data":"QUJD","rows":"not an integer"}`,
		`{"type":"cmd","data":"QUJD!!!"}`,
	} {
		if err := client.WriteMessage(websocket.TextMessage, []byte(frame)); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.WriteControl(websocket.CloseMessage, nil, deadline); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("attachment did not finish reading")
	}
	if got := backend.stdin.String(); got != "" {
		t.Fatalf("malformed frames wrote %q to terminal stdin; want no bytes", got)
	}
}
