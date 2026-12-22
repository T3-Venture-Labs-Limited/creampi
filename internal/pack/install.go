package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// PiVersion is the Pi this creampi was tested with and runs on.
const PiVersion = "1.10.0"

// piReleases are the release archives of that version and their SHA-256, by platform.
var piReleases = map[string]struct{ asset, sum string }{
	"linux/amd64":  {"pi-linux-x64.tar.gz", "9d3ab63c88f9974b74526b206592f50b2ef6e5858a5016d174a0234b28a6bd82"},
	"linux/arm64":  {"pi-linux-arm64.tar.gz", "8a481b3a167f8442813e2263b1f6025a99480ac39b1d02f841b4627a8b2aaaba"},
	"darwin/amd64": {"pi-darwin-x64.tar.gz", "ef00212bb6347f81c9c0ab1fde4d07ba958ffb26078e07e6c6202ab1907fe4e6"},
	"darwin/arm64": {"pi-darwin-arm64.tar.gz", "f62b267c3f5a47b5cf2c560f883b599f530be1729e5a33b4df4769e9b32b1f8f"},
}

const piReleaseURL = "https://github.com/earendil-works/pi/releases/download/v" + PiVersion + "/"

const (
	maxArchive  = 400 << 20 // no archive of the set is near this
	maxUnpacked = 1 << 30
	parallel    = 8
)

// Getter fetches a URL. Tests replace it.
type Getter func(ctx context.Context, url string) (io.ReadCloser, error)

// HTTPGet is the real Getter.
func HTTPGet(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	return resp.Body, nil
}

// Install downloads what is missing of the set and of Pi. say is told how far it is; it may be nil. Everything is checked
// against the checksums creampi carries before it is used, no package's install script runs, and a folder is put in its
// place only when it is whole, so an interrupted install is simply started again.
func (s Store) Install(ctx context.Context, get Getter, say func(string)) error {
	if say == nil {
		say = func(string) {}
	}
	if !s.hasPi() {
		say("downloading Pi " + PiVersion)
		if err := s.installPi(ctx, get); err != nil {
			return fmt.Errorf("Pi %s: %w", PiVersion, err)
		}
	}
	if !s.hasExtensions() {
		if err := s.installExtensions(ctx, get, say); err != nil {
			return fmt.Errorf("extensions: %w", err)
		}
	}
	s.Prune()
	return nil
}

func (s Store) installPi(ctx context.Context, get Getter) error {
	rel, ok := piReleases[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return fmt.Errorf("there is no build for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return s.whole(filepath.Join(s.Dir, "pi", PiVersion), func(tmp string) error {
		raw, err := fetch(ctx, get, piReleaseURL+rel.asset, func(b []byte) error {
			if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != rel.sum {
				return errors.New("the download does not match its checksum")
			}
			return nil
		})
		if err != nil {
			return err
		}
		if err := untar(raw, tmp, false); err != nil {
			return err
		}
		if !exists(filepath.Join(tmp, "pi", "pi")) {
			return errors.New("the archive holds no pi program")
		}
		return nil
	})
}

func (s Store) installExtensions(ctx context.Context, get Getter, say func(string)) error {
	pkgs, err := forPlatform(runtime.GOOS, runtime.GOARCH, isMusl())
	if err != nil {
		return err
	}
	return s.whole(s.ExtDir(), func(tmp string) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		var (
			mu    sync.Mutex
			done  int
			first error
			wg    sync.WaitGroup
			jobs  = make(chan lockPkg)
		)
		say(fmt.Sprintf("downloading extensions 0/%d", len(pkgs)))
		for range parallel {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for p := range jobs {
					err := installPackage(ctx, get, p, filepath.Join(tmp, filepath.FromSlash(p.path)))
					mu.Lock()
					if err != nil && first == nil {
						first = fmt.Errorf("%s %s: %w", strings.TrimPrefix(p.path, "node_modules/"), p.Version, err)
						cancel()
					}
					done++
					if first == nil {
						say(fmt.Sprintf("downloading extensions %d/%d", done, len(pkgs)))
					}
					mu.Unlock()
				}
			}()
		}
	feed:
		for _, p := range pkgs {
			select {
			case jobs <- p:
			case <-ctx.Done():
				break feed
			}
		}
		close(jobs)
		wg.Wait()
		if first != nil {
			return first
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return s.writeOwn(tmp)
	})
}

func installPackage(ctx context.Context, get Getter, p lockPkg, dir string) error {
	want, ok := strings.CutPrefix(p.Integrity, "sha512-")
	if !ok || !strings.HasPrefix(p.Resolved, "https://") {
		return errors.New("the lock file gives no checksum or address")
	}
	raw, err := fetch(ctx, get, p.Resolved, func(b []byte) error {
		if sum := sha512.Sum512(b); base64.StdEncoding.EncodeToString(sum[:]) != want {
			return errors.New("the download does not match its checksum")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return untar(raw, dir, true)
}

// writeOwn writes the extensions creampi carries itself beside the downloaded ones.
func (s Store) writeOwn(root string) error {
	return fs.WalkDir(files, "files", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Dir(p) == "files" {
			return err
		}
		b, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(p, "files/")
		if rest, ok := strings.CutPrefix(name, "pi-sdk/"); ok { // where pi-subagents finds it
			name = "node_modules/@earendil-works/pi-coding-agent/" + rest
			b = bytes.ReplaceAll(b, []byte("PI_VERSION"), []byte(PiVersion))
		}
		to := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
}

// Companion writes creampi's companion extension and gives its path. Each text has a folder of its own, so windows of two
// versions of creampi that are open together each keep the one they were built with, also after a reload.
func (s Store) Companion(text []byte) (string, error) {
	file := filepath.Join(s.Dir, "companion", hash8(string(text)), "creampi-bridge.ts")
	if have, err := os.ReadFile(file); err == nil && bytes.Equal(have, text) {
		_ = os.Chtimes(filepath.Dir(file), time.Now(), time.Now()) // in use: Prune leaves it
		return file, nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".companion-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(text)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return file, os.Rename(tmp.Name(), file)
}

// whole fills a folder beside dir and moves it into place when it is complete. When another creampi was faster its folder
// is used.
func (s Store) whole(dir string, fill func(tmp string) error) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".partial-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	if err := fill(tmp); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, doneFile), nil, 0o644); err != nil {
		return err
	}
	if exists(filepath.Join(dir, doneFile)) {
		return nil
	}
	_ = os.RemoveAll(dir) // what an older creampi left half done
	if err := os.Rename(tmp, dir); err != nil && !exists(filepath.Join(dir, doneFile)) {
		return err
	}
	return nil
}

func fetch(ctx context.Context, get Getter, url string, check func([]byte) error) ([]byte, error) {
	var last error
	for try := range 3 {
		if try > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(try) * time.Second):
			}
		}
		b, err := func() ([]byte, error) {
			tctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			r, err := get(tctx, url)
			if err != nil {
				return nil, err
			}
			defer r.Close()
			b, err := io.ReadAll(io.LimitReader(r, maxArchive+1))
			if err == nil && len(b) > maxArchive {
				err = errors.New("the download is too large")
			}
			return b, err
		}()
		if err == nil {
			err = check(b)
		}
		if err == nil {
			return b, nil
		}
		last = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, last
}

// untar unpacks a .tar.gz into dir. strip leaves out the first folder of every name, which npm archives have. Only plain
// files and folders are written, and none outside dir.
func untar(raw []byte, dir string, strip bool) error {
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if slices.Contains(strings.Split(h.Name, "/"), "..") {
			return fmt.Errorf("the archive names a file outside itself: %q", h.Name)
		}
		name := path.Clean(strings.TrimPrefix(h.Name, "./"))
		if strip {
			_, rest, ok := strings.Cut(name, "/")
			if !ok {
				continue
			}
			name = rest
		}
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return fmt.Errorf("the archive names a file outside itself: %q", h.Name)
		}
		if total += h.Size; total > maxUnpacked {
			return errors.New("the archive is too large")
		}
		to := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if h.FileInfo().Mode()&0o111 != 0 {
			mode = 0o755
		}
		f, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
}

const (
	keepOld  = 14 * 24 * time.Hour // a set or a Pi of another version may still be running in an open window
	keepLens = 60 * 24 * time.Hour // what pi-lens knows about a project nobody opened since
)

// Prune removes what creampi itself left behind: sets and Pis of other versions, and pi-lens data of projects not opened
// for a long time. It only looks in creampi's own folders.
func (s Store) Prune() {
	old := func(dir string, keep string, age time.Duration) {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if e.Name() == keep || !e.IsDir() {
				continue
			}
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > age {
				_ = os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}
	old(filepath.Join(s.Dir, "pack"), filepath.Base(s.ExtDir()), keepOld)
	old(filepath.Join(s.Dir, "pi"), PiVersion, keepOld)
	old(filepath.Join(s.Dir, "companion"), "", keepOld)
	old(filepath.Join(s.Dir, "lens"), "", keepLens)
}

func hash8(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])[:8]
}
