package client

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"runtime/pprof"
	"sync/atomic"
	"testing"

	"github.com/minio/minio-go/v7"
)

func getObjectWorkers(t *testing.T) int {
	t.Helper()
	var stacks bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&stacks, 2); err != nil {
		t.Fatal(err)
	}
	return bytes.Count(stacks.Bytes(), []byte("github.com/minio/minio-go/v7.(*Client).GetObject.func1("))
}

func TestMinIOExistMissingBucket(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !r.URL.Query().Has("location") {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	sdk, err := minio.New(srv.Listener.Addr().String(), &minio.Options{Transport: srv.Client().Transport})
	if err != nil {
		t.Fatal(err)
	}
	m := minIoClient{bucket: "backups", client: sdk}
	exists, err := m.Exist("file")
	if exists || minio.ToErrorResponse(err).Code != minio.NoSuchBucket {
		t.Fatalf("Exist = %v, %v", exists, err)
	}
}

func TestMinIOMetadata(t *testing.T) {
	for _, tc := range []struct {
		name               string
		head, deleteStatus int
		version            string
	}{
		{"unversioned", 200, 204, ""},
		{"versioned", 200, 204, "v+1/abc="},
		{"null version", 200, 204, "null"},
		{"missing", 404, 0, ""},
		{"forbidden", 403, 0, ""},
		{"delete denied", 200, 403, "v2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var heads, deletes atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/backups/file" {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				switch r.Method {
				case http.MethodHead:
					heads.Add(1)
					if tc.head == 200 {
						w.Header().Set("Content-Length", "42")
						w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
						if tc.version != "" {
							w.Header().Set("X-Amz-Version-Id", tc.version)
						}
					}
					w.WriteHeader(tc.head)
				case http.MethodDelete:
					deletes.Add(1)
					q := r.URL.Query()
					if q.Has("versionId") != (tc.version != "") || q.Get("versionId") != tc.version {
						t.Errorf("unexpected version query: %q", r.URL.RawQuery)
					}
					if r.Header.Get("X-Amz-Bypass-Governance-Retention") != "true" {
						t.Error("missing governance bypass")
					}
					if tc.deleteStatus == 0 {
						t.Error("DELETE after failed HEAD")
						w.WriteHeader(400)
						return
					}
					w.WriteHeader(tc.deleteStatus)
				default:
					t.Errorf("unexpected method %s", r.Method)
					w.WriteHeader(400)
				}
			}))
			defer srv.Close()
			sdk, err := minio.New(srv.Listener.Addr().String(), &minio.Options{
				Region: "us-east-1", Transport: srv.Client().Transport,
			})
			if err != nil {
				t.Fatal(err)
			}
			m := minIoClient{bucket: "backups", client: sdk}
			before := getObjectWorkers(t)
			exists, err := m.Exist("file")
			if exists != (tc.head == 200) || (err != nil) != (tc.head == 403) {
				t.Errorf("Exist = %v, %v", exists, err)
			}
			size, err := m.Size("file")
			if (err != nil) != (tc.head != 200) || tc.head == 200 && size != 42 {
				t.Errorf("Size = %d, %v", size, err)
			}
			ok, err := m.Delete("file")
			if ok != (tc.deleteStatus == 204) || (err != nil) != (tc.deleteStatus != 204) {
				t.Errorf("Delete = %v, %v", ok, err)
			}
			var wantDeletes int32
			if tc.deleteStatus != 0 {
				wantDeletes = 1
			}
			if heads.Load() != 3 || deletes.Load() != wantDeletes {
				t.Errorf("HEAD=%d DELETE=%d", heads.Load(), deletes.Load())
			}
			if after := getObjectWorkers(t); after > before {
				t.Errorf("GetObject workers: %d -> %d", before, after)
			}
		})
	}
}
