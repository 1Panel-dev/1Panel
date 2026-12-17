package client

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestWebDAVDownloadAtomicReplacement(t *testing.T) {
	const previous = "previous backup"
	const replacement = "new backup"
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"GET fails after stat", http.StatusNotFound, "", previous},
		{"GET body interrupted", http.StatusOK, "short", previous},
		{"successful replacement", http.StatusOK, replacement, replacement},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodOptions:
					w.WriteHeader(http.StatusNoContent)
				case "PROPFIND":
					w.Header().Set("Content-Type", "application/xml")
					w.WriteHeader(http.StatusMultiStatus)
					_, _ = io.WriteString(w, `<d:multistatus xmlns:d="DAV:"><d:response><d:href>/backup</d:href><d:propstat><d:prop><d:displayname>backup</d:displayname><d:getcontentlength>10</d:getcontentlength></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`)
				case http.MethodGet:
					if tc.status == http.StatusOK {
						w.Header().Set("Content-Length", "10")
					}
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.body)
				default:
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			}))
			defer server.Close()
			client, err := NewWebDAVClient(map[string]interface{}{
				"address": server.URL, "port": "", "username": "", "password": "", "bucket": "",
			})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			dst := filepath.Join(dir, "backup")
			if err := os.WriteFile(dst, []byte(previous), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(dst, 0640); err != nil {
				t.Fatal(err)
			}
			ok, err := client.Download("backup", dst)
			wantOK := tc.want == replacement
			if ok != wantOK || (err == nil) != wantOK {
				t.Errorf("Download = %v, %v; want success=%v", ok, err, wantOK)
			}
			got, err := os.ReadFile(dst)
			if err != nil || string(got) != tc.want {
				t.Errorf("destination = %q, %v; want %q", got, err, tc.want)
			}
			info, err := os.Stat(dst)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != 0640 {
				t.Errorf("destination mode = %o; want 640", got)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Name() != "backup" {
				t.Errorf("unexpected files after download: %v", entries)
			}
		})
	}
}
