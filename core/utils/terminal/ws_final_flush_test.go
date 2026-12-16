package terminal

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

// The test peer implements SSH session requests without executing any commands.
func immediateExitSSH(t *testing.T, status uint32) *ssh.Client {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			finished <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		server, channels, requests, err := ssh.NewServerConn(conn, cfg)
		if err != nil {
			finished <- err
			return
		}
		defer server.Close()
		go ssh.DiscardRequests(requests)
		ch, ok := <-channels
		if !ok || ch.ChannelType() != "session" {
			finished <- fmt.Errorf("expected a session channel")
			return
		}
		stream, requests, err := ch.Accept()
		if err != nil {
			finished <- err
			return
		}
		for req := range requests {
			switch req.Type {
			case "pty-req":
				if err := req.Reply(true, nil); err != nil {
					finished <- err
					return
				}
			case "shell":
				if err := req.Reply(true, nil); err != nil {
					finished <- err
					return
				}
				command, err := bufio.NewReader(stream).ReadString('\n')
				if err != nil || command != " clear &&test-script\n" {
					finished <- fmt.Errorf("unexpected shell stdin: %q, %v", command, err)
					return
				}
				if _, err := stream.Write([]byte("FINAL_LINE\n")); err != nil {
					finished <- err
					return
				}
				if _, err := stream.Stderr().Write([]byte("FINAL_STDERR\n")); err != nil {
					finished <- err
					return
				}
				if _, err := stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status})); err != nil {
					finished <- err
					return
				}
				if err := stream.Close(); err != nil {
					finished <- err
					return
				}
				finished <- server.Wait()
				return
			default:
				_ = req.Reply(false, nil)
				finished <- fmt.Errorf("unexpected SSH request: %s", req.Type)
				return
			}
		}
		finished <- fmt.Errorf("SSH session ended before shell startup")
	}()
	client, err := ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{
		User: "test", HostKeyCallback: ssh.FixedHostKey(signer.PublicKey()), Timeout: 3 * time.Second,
	})
	if err != nil {
		_ = listener.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = client.Close()
		_ = listener.Close()
		if err := <-finished; err != nil && !errors.Is(err, io.EOF) {
			t.Error(err)
		}
	})
	return client
}

func TestSshSessionFlushesOutputBeforeClose(t *testing.T) {
	for _, status := range []uint32{0, 1} {
		t.Run(fmt.Sprintf("exit_%d", status), func(t *testing.T) {
			sshClient := immediateExitSSH(t, status)
			finished := make(chan error, 1)
			handlerDone := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(handlerDone)
				upgrader := websocket.Upgrader{}
				peer, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					finished <- err
					return
				}
				defer peer.Close()
				session, err := NewLogicSshWsSession(80, 24, sshClient, peer, "test-script")
				if err != nil {
					finished <- err
					return
				}
				defer session.Close()
				quit := make(chan bool, 3)
				session.Start(quit)
				select {
				case <-quit:
					finished <- session.WriteClose()
				case <-r.Context().Done():
					finished <- r.Context().Err()
				case <-time.After(4 * time.Second):
					finished <- fmt.Errorf("SSH exit did not notify the WebSocket handler")
				}
			}))
			defer server.Close()
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()
			if err := ws.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			var output strings.Builder
			for {
				var msg WsMsg
				err := ws.ReadJSON(&msg)
				if websocket.IsCloseError(err, websocket.CloseNoStatusReceived, websocket.CloseNormalClosure) {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				data, err := base64.StdEncoding.DecodeString(msg.Data)
				if err != nil || msg.Type != WsMsgCmd {
					t.Fatalf("unexpected output frame %+v: %v", msg, err)
				}
				output.Write(data)
			}
			if got := output.String(); got != "FINAL_LINE\nFINAL_STDERR\n" && got != "FINAL_STDERR\nFINAL_LINE\n" {
				t.Fatalf("output before close = %q; want both complete lines", got)
			}
			if err := <-finished; err != nil {
				t.Fatal(err)
			}
			select {
			case <-handlerDone:
			case <-time.After(time.Second):
				t.Fatal("WebSocket handler did not finish after sending close")
			}
		})
	}
}
