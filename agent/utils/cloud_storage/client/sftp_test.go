package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime/pprof"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func sshLoopCounts(t *testing.T) (int, int) {
	t.Helper()
	var stacks bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&stacks, 2); err != nil {
		t.Fatal(err)
	}
	return bytes.Count(stacks.Bytes(), []byte("ssh.(*mux).loop(")),
		bytes.Count(stacks.Bytes(), []byte("ssh.(*handshakeTransport).readLoop("))
}

func startSFTPSession(t *testing.T, call func(sftpClient) error) (*ssh.ServerConn, ssh.NewChannel, <-chan error) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	server := &ssh.ServerConfig{NoClientAuth: true}
	server.AddHostKey(signer)
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	deadline := time.Now().Add(5 * time.Second)
	if err := ln.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	c := sftpClient{connInfo: ln.Addr().String(), config: &ssh.ClientConfig{
		User: "test", HostKeyCallback: ssh.FixedHostKey(signer.PublicKey()), Timeout: 5 * time.Second,
	}}
	result := make(chan error, 1)
	go func() { result <- call(c) }()
	conn, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	peer, channels, requests, err := ssh.NewServerConn(conn, server)
	if err != nil {
		t.Fatal(err)
	}
	go ssh.DiscardRequests(requests)
	ch, ok := <-channels
	if !ok || ch.ChannelType() != "session" {
		t.Fatal("expected a session channel")
	}
	return peer, ch, result
}

func TestSFTPSizeDoesNotWaitForChannelClose(t *testing.T) {
	name := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(name, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	var size int64
	_, ch, result := startSFTPSession(t, func(c sftpClient) error {
		var err error
		size, err = c.Size(name)
		return err
	})
	stream, requests, err := ch.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if req := <-requests; req == nil || req.Type != "subsystem" {
		t.Fatal("expected SFTP subsystem")
	} else if err := req.Reply(true, nil); err != nil {
		t.Fatal(err)
	}
	srv, err := sftp.NewServer(stream, sftp.ReadOnly())
	if err != nil {
		t.Fatal(err)
	}
	// Leave the channel open after EOF: Size must not depend on the peer closing it.
	if err := srv.Serve(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil || size != 4 {
			t.Fatalf("Size = %d, %v", size, err)
		}
	case <-time.After(time.Second):
		t.Fatal("Size blocked waiting for the server to close the channel")
	}
}

func TestSFTPSessionRejectionClosesSSH(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(sftpClient) error
	}{
		{"Download", func(c sftpClient) error { _, err := c.Download("file", ""); return err }},
		{"Exist", func(c sftpClient) error { _, err := c.Exist("file"); return err }},
		{"Size", func(c sftpClient) error { _, err := c.Size("file"); return err }},
		{"Delete", func(c sftpClient) error { _, err := c.Delete("file"); return err }},
		{"ListObjects", func(c sftpClient) error { _, err := c.ListObjects("/"); return err }},
		{"Upload", func(c sftpClient) error { _, err := c.Upload(context.Background(), "", "file"); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux, read := sshLoopCounts(t)
			peer, ch, result := startSFTPSession(t, tc.call)
			if err := ch.Reject(ssh.Prohibited, "disabled"); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-result:
				var rejected *ssh.OpenChannelError
				if !errors.As(err, &rejected) || rejected.Reason != ssh.Prohibited {
					t.Fatalf("expected session rejection, got %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("operation did not return")
			}
			if err := peer.Wait(); !errors.Is(err, io.EOF) {
				t.Fatalf("expected client to close SSH, got %v", err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				m, r := sshLoopCounts(t)
				if m <= mux && r <= read {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("SSH loops still running: mux %d -> %d, read %d -> %d", mux, m, read, r)
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}
