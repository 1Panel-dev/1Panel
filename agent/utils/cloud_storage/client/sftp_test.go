package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"runtime/pprof"
	"testing"
	"time"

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

func TestSFTPSessionRejectionClosesSSH(t *testing.T) {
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
			ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			deadline := time.Now().Add(5 * time.Second)
			if err := ln.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}
			c := sftpClient{connInfo: ln.Addr().String(), config: &ssh.ClientConfig{
				User: "test", HostKeyCallback: ssh.FixedHostKey(signer.PublicKey()), Timeout: 5 * time.Second,
			}}
			result := make(chan error, 1)
			go func() { result <- tc.call(c) }()
			conn, err := ln.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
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
