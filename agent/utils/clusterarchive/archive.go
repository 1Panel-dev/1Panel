package clusterarchive

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	ArchiveFormat   = "tar.gz"
	maxManifestSize = 16 << 10
	encryptedHeader = "Salted__"
)

type Error string

func (e Error) Error() string { return string(e) }

const (
	ErrPassphraseRequired Error = "ErrClusterArchivePassphraseRequired"
	ErrFormat             Error = "ErrClusterArchiveFormat"
	ErrTruncated          Error = "ErrClusterArchiveTruncated"
	ErrAuthentication     Error = "ErrClusterArchiveAuthentication"
	ErrEncryption         Error = "ErrClusterArchiveEncryption"
	ErrTrailingData       Error = "ErrClusterArchiveTrailingData"
	ErrManifest           Error = "ErrClusterArchiveManifest"
	ErrManifestTooLarge   Error = "ErrClusterArchiveManifestTooLarge"
	ErrInvalid            Error = "ErrClusterArchiveInvalid"
	ErrPayload            Error = "ErrClusterArchivePayload"
	ErrChecksum           Error = "ErrClusterArchiveChecksum"
)

type Manifest struct {
	Schema        int       `json:"schema"`
	App           string    `json:"app"`
	Template      string    `json:"template"`
	EngineVersion string    `json:"engineVersion"`
	Format        string    `json:"format"`
	CreatedAt     time.Time `json:"createdAt"`
	Size          int64     `json:"size"`
	Digest        string    `json:"sha256"`
}

func (m Manifest) validate() error {
	formats := map[string]string{"mysql-cluster": "sql", "postgresql-cluster": "basebackup", "redis-cluster": "rdb"}
	digest, err := hex.DecodeString(m.Digest)
	if m.Schema != 1 || formats[m.App] != m.Format || m.Format == "" || !strings.HasSuffix(m.Template, "-master") ||
		m.EngineVersion == "" || m.CreatedAt.IsZero() || m.Size <= 0 || err != nil || len(digest) != sha256.Size {
		return ErrManifest
	}
	return nil
}

func Pack(ctx context.Context, dst io.Writer, payload string, manifest Manifest, password string) (Manifest, error) {
	file, err := os.Open(payload)
	if err != nil {
		return Manifest{}, err
	}
	defer file.Close()
	sum := sha256.New()
	size, err := io.Copy(sum, archiveReader{ctx, file})
	if err != nil {
		return Manifest{}, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return Manifest{}, err
	}
	manifest.Schema, manifest.Size, manifest.Digest = 1, size, hex.EncodeToString(sum.Sum(nil))
	if err := manifest.validate(); err != nil {
		return Manifest{}, err
	}
	meta, err := json.Marshal(manifest)
	if err != nil {
		return Manifest{}, err
	}
	if len(meta) > maxManifestSize {
		return Manifest{}, ErrManifestTooLarge
	}
	if password == "" {
		if err := writeTarGzip(dst, archiveReader{ctx, file}, meta, size); err != nil {
			return Manifest{}, err
		}
		return manifest, nil
	}

	command := opensslArchiveCommand(ctx, password)
	command.Stdout = dst
	stdin, err := command.StdinPipe()
	if err != nil {
		return Manifest{}, err
	}
	if err := command.Start(); err != nil {
		_ = stdin.Close()
		return Manifest{}, errors.Join(ErrEncryption, err)
	}
	writeErr := writeTarGzip(stdin, archiveReader{ctx, file}, meta, size)
	closeErr := stdin.Close()
	waitErr := command.Wait()
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	if waitErr != nil {
		return Manifest{}, errors.Join(ErrEncryption, waitErr)
	}
	if err := errors.Join(writeErr, closeErr); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func writeTarGzip(dst io.Writer, payload io.Reader, meta []byte, size int64) error {
	zip := gzip.NewWriter(dst)
	tr := tar.NewWriter(zip)
	if err := tr.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0600, Size: int64(len(meta))}); err != nil {
		return err
	}
	if _, err := tr.Write(meta); err != nil {
		return err
	}
	if err := tr.WriteHeader(&tar.Header{Name: "payload", Mode: 0600, Size: size}); err != nil {
		return err
	}
	if _, err := io.Copy(tr, payload); err != nil {
		return err
	}
	if err := tr.Close(); err != nil {
		return err
	}
	return zip.Close()
}

func Unpack(ctx context.Context, src io.Reader, dst io.Writer, password string) (Manifest, bool, error) {
	raw := bufio.NewReader(archiveReader{ctx, src})
	prefix, err := raw.Peek(len(encryptedHeader))
	if err != nil {
		if err := ctx.Err(); err != nil {
			return Manifest{}, false, err
		}
		return Manifest{}, false, archiveReadError(err, ErrFormat)
	}
	if prefix[0] == 0x1f && prefix[1] == 0x8b {
		manifest, err := readTarGzip(raw, dst)
		return manifest, false, err
	}
	if string(prefix) != encryptedHeader {
		return Manifest{}, false, ErrFormat
	}
	if password == "" {
		return Manifest{}, true, ErrPassphraseRequired
	}

	command := opensslArchiveCommand(ctx, password, "-d")
	command.Stdin = raw
	stdout, err := command.StdoutPipe()
	if err != nil {
		return Manifest{}, true, err
	}
	if err := command.Start(); err != nil {
		_ = stdout.Close()
		return Manifest{}, true, errors.Join(ErrEncryption, err)
	}
	manifest, readErr := readTarGzip(bufio.NewReader(stdout), dst)
	if readErr != nil {
		// Drain to let OpenSSL check the last encrypted block and exit.
		_, _ = io.Copy(io.Discard, stdout)
	}
	waitErr := command.Wait()
	if err := ctx.Err(); err != nil {
		return Manifest{}, true, err
	}
	if waitErr != nil || errors.Is(readErr, ErrFormat) {
		return Manifest{}, true, ErrAuthentication
	}
	return manifest, true, readErr
}

func opensslArchiveCommand(ctx context.Context, password string, options ...string) *exec.Cmd {
	const secretEnv = "ONEPANEL_CLUSTER_BACKUP_PASSWORD"
	args := []string{"enc", "-aes-256-cbc", "-salt", "-pbkdf2", "-iter", "100000", "-md", "sha256", "-pass", "env:" + secretEnv}
	command := exec.CommandContext(ctx, "openssl", append(args, options...)...)
	command.Env = append(os.Environ(), secretEnv+"="+password)
	return command
}

type archiveReader struct {
	ctx context.Context
	src io.Reader
}

func (r archiveReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

func readTarGzip(raw *bufio.Reader, dst io.Writer) (Manifest, error) {
	zip, err := gzip.NewReader(raw)
	if err != nil {
		return Manifest{}, archiveReadError(err, ErrFormat)
	}
	defer zip.Close()
	zip.Multistream(false)
	tr := tar.NewReader(zip)
	header, err := tr.Next()
	if err != nil || header.Typeflag != tar.TypeReg || header.Name != "manifest.json" || header.Size <= 0 || header.Size > maxManifestSize {
		return Manifest{}, archiveReadError(err, ErrInvalid)
	}
	manifestData, err := io.ReadAll(tr)
	if err != nil {
		return Manifest{}, archiveReadError(err, ErrManifest)
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return Manifest{}, ErrManifest
	}
	if err := manifest.validate(); err != nil {
		return Manifest{}, err
	}
	header, err = tr.Next()
	if err != nil || header.Typeflag != tar.TypeReg || header.Name != "payload" || header.Size != manifest.Size {
		return Manifest{}, archiveReadError(err, ErrPayload)
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, sum), tr)
	if err != nil {
		return Manifest{}, err
	}
	if n != manifest.Size || hex.EncodeToString(sum.Sum(nil)) != manifest.Digest {
		return Manifest{}, ErrChecksum
	}
	if _, err := tr.Next(); err != io.EOF {
		return Manifest{}, archiveReadError(err, ErrInvalid)
	}
	if n, err := io.Copy(io.Discard, zip); n != 0 || err != nil {
		return Manifest{}, archiveReadError(err, ErrInvalid)
	}
	if _, err := raw.ReadByte(); err != io.EOF {
		return Manifest{}, archiveReadError(err, ErrTrailingData)
	}
	return manifest, nil
}

func archiveReadError(err error, fallback Error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrTruncated
	}
	var archiveErr Error
	if errors.As(err, &archiveErr) {
		return err
	}
	return fallback
}
