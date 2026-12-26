package setup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// PlatformIO's registry entry for the standalone Python it uses itself.
	pythonRegistryURL = "https://api.registry.platformio.org/v3/packages/platformio/tool/python-portable"
	// The registry's download server rejects clients that do not look like
	// PlatformIO Core, so downloads identify as PlatformIO.
	pioDownloadUA = "PlatformIO/6.2.0"
	apiUserAgent  = "py32studio/0.1"

	// Used when the registry API cannot be reached. This is the archive
	// PlatformIO Core's own installer downloads on Windows x64
	// (python-portable 1.31107.0 = CPython 3.11.7).
	fallbackPythonURL  = "https://dl.registry.piolabs.com/download/platformio/tool/python-portable/1.31107.0/python-portable-windows_amd64-1.31107.0.tar.gz"
	fallbackPythonName = "python-portable-windows_amd64-1.31107.0.tar.gz"
	fallbackPythonSize = 13759701
	fallbackPythonSHA  = "f3bfa6adff27db34f9b25dfa6ea62a70d2d7ddbb69ca12c141cc56eef0724fde"
)

// pythonSource describes one python-portable archive to download.
type pythonSource struct {
	Name   string
	URL    string
	SHA256 string
	Size   int64
	// Fallback is true when the pinned archive was chosen because the
	// registry API could not be queried.
	Fallback bool
}

type registryPackage struct {
	Versions []struct {
		Name  string `json:"name"`
		Files []struct {
			Name        string   `json:"name"`
			Size        int64    `json:"size"`
			System      []string `json:"system"`
			DownloadURL string   `json:"download_url"`
			Checksum    struct {
				SHA256 string `json:"sha256"`
			} `json:"checksum"`
		} `json:"files"`
	} `json:"versions"`
}

// selectPythonSource picks the newest python-portable archive that lists
// windows_amd64 among its systems. Exposed separately from the HTTP call so
// it can be tested without the network.
func selectPythonSource(pkg registryPackage) (pythonSource, bool) {
	var bestName string
	for _, v := range pkg.Versions {
		has := false
		for _, f := range v.Files {
			for _, sys := range f.System {
				if sys == "windows_amd64" {
					has = true
				}
			}
		}
		if !has {
			continue
		}
		if bestName == "" || compareVersions(v.Name, bestName) > 0 {
			bestName = v.Name
		}
	}
	if bestName == "" {
		return pythonSource{}, false
	}
	for _, v := range pkg.Versions {
		if v.Name != bestName {
			continue
		}
		for _, f := range v.Files {
			ok := false
			for _, sys := range f.System {
				if sys == "windows_amd64" {
					ok = true
				}
			}
			if ok && f.DownloadURL != "" {
				return pythonSource{
					Name:   f.Name,
					URL:    f.DownloadURL,
					SHA256: strings.ToLower(f.Checksum.SHA256),
					Size:   f.Size,
				}, true
			}
		}
	}
	return pythonSource{}, false
}

// compareVersions compares dot-separated numeric versions ("1.31107.0").
// Missing components count as zero; non-numeric parts are ignored.
func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

var netDialer = &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}

func newHTTPClient() *http.Client {
	// No overall timeout: a slow ~500 MB toolchain download must be allowed
	// to finish. Stalled transfers still end because ctx bounds the whole
	// setup and the transport enforces response-header and dial timeouts.
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           netDialer.DialContext,
			TLSHandshakeTimeout:   20 * time.Second,
			ResponseHeaderTimeout: 60 * time.Second,
			IdleConnTimeout:       90 * time.Second,
		},
	}
}

// portablePythonSource asks PlatformIO's registry for the python-portable
// archive matching this machine, falling back to the pinned release when
// the registry cannot be reached or answers with an unexpected shape.
func portablePythonSource(ctx context.Context, client *http.Client) (pythonSource, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, pythonRegistryURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", apiUserAgent)
		req.Header.Set("Accept", "application/json")
		var resp *http.Response
		resp, err = client.Do(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var pkg registryPackage
				if decErr := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&pkg); decErr == nil {
					if src, ok := selectPythonSource(pkg); ok {
						return src, nil
					}
					err = errors.New("registry response lists no windows_amd64 archive")
				} else {
					err = decErr
				}
			} else {
				err = fmt.Errorf("registry returned HTTP %s", resp.Status)
			}
		}
	}
	if ctx.Err() != nil {
		return pythonSource{}, ctx.Err()
	}
	return pythonSource{
		Name:     fallbackPythonName,
		URL:      fallbackPythonURL,
		SHA256:   fallbackPythonSHA,
		Size:     fallbackPythonSize,
		Fallback: true,
	}, nil
}

// downloadTo streams url into dst (via a .part file, renamed on success),
// calling onProgress with the byte counts as data arrives.
func downloadTo(ctx context.Context, client *http.Client, url, userAgent, dst string, onProgress func(done, total int64)) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("HTTP %s from %s", resp.Status, hostOf(url))
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, err
	}
	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(f, &progressReader{r: resp.Body, total: resp.ContentLength, fn: onProgress})
	closeErr := f.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		_ = os.Remove(part)
		return n, copyErr
	}
	if resp.ContentLength > 0 && n != resp.ContentLength {
		_ = os.Remove(part)
		return n, fmt.Errorf("download truncated at %d of %d bytes", n, resp.ContentLength)
	}
	if err := os.Rename(part, dst); err != nil {
		_ = os.Remove(part)
		return n, err
	}
	return n, nil
}

// fetchToFile downloads url to dst and logs 25/50/75 % milestones plus a
// final size/speed line.
func fetchToFile(ctx context.Context, client *http.Client, url, userAgent, dst string, log func(string)) (int64, error) {
	start := time.Now()
	next := 0
	var total int64
	n, err := downloadTo(ctx, client, url, userAgent, dst, func(done, all int64) {
		total = all
		if all <= 0 {
			return
		}
		for next < 75 && done*100/all >= int64(next+25) {
			next += 25
			log(fmt.Sprintf("  … %d%% (%s of %s)", next, humanBytes(done), humanBytes(all)))
		}
	})
	if err != nil {
		return n, err
	}
	secs := time.Since(start).Seconds()
	if secs < 0.05 {
		secs = 0.05
	}
	if total <= 0 {
		total = n
	}
	log(fmt.Sprintf("  Downloaded %s in %.1f s (%.1f MB/s)", humanBytes(n), secs, float64(n)/(1024*1024)/secs))
	return n, nil
}

type progressReader struct {
	r     io.Reader
	total int64
	done  int64
	last  time.Time
	fn    func(done, total int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.done += int64(n)
		if p.fn != nil && (p.last.IsZero() || time.Since(p.last) >= 100*time.Millisecond || p.done == p.total) {
			p.last = time.Now()
			p.fn(p.done, p.total)
		}
	}
	return n, err
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// extractTarGz unpacks a .tar.gz archive of regular files and directories
// into dst. Entries escaping dst are rejected. It returns the number of
// files written.
func extractTarGz(archive, dst string) (int, error) {
	f, err := os.Open(archive)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	files := 0
	cleanDst := filepath.Clean(dst)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return files, err
		}
		name := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if name == "." || name == "" {
			continue
		}
		if strings.HasPrefix(name, "/") || name == ".." || strings.HasPrefix(name, "../") {
			return files, fmt.Errorf("unsafe path in archive: %q", hdr.Name)
		}
		target := filepath.Join(cleanDst, filepath.FromSlash(name))
		if !strings.HasPrefix(target, cleanDst+string(filepath.Separator)) {
			return files, fmt.Errorf("unsafe path in archive: %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return files, err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return files, err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return files, err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return files, copyErr
			}
			if closeErr != nil {
				return files, closeErr
			}
			files++
		default:
			// Links and special files do not occur in PlatformIO's Windows
			// python archive; ignore them rather than failing.
		}
	}
	return files, nil
}

func hostOf(raw string) string {
	if i := strings.Index(raw, "://"); i >= 0 {
		raw = raw[i+3:]
	}
	if i := strings.IndexByte(raw, '/'); i >= 0 {
		raw = raw[:i]
	}
	return raw
}
