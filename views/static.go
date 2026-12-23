package views

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Static serves the static files. Mount it on the prefix:
//
//	mux.Handle("GET /static/", v.Static())
//
// A URL made by the asset function is cached for a year, because its hash
// changes with the file. Any other URL, including one with an outdated hash,
// is checked with the server on each use. Directories are not listed.
func (v *Views) Static() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, v.options.StaticPrefix)
		if !ok {
			http.NotFound(w, r)
			return
		}
		hash, err := v.hash(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		content, err := v.open(name)
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		defer content.Close()

		cache := "no-cache"
		if r.URL.Query().Get("v") == hash {
			cache = "public, max-age=31536000, immutable"
		}
		w.Header().Set("Cache-Control", cache)
		w.Header().Set("ETag", `"`+hash+`"`)
		http.ServeContent(w, r, name, time.Time{}, content)
	})
}

// asset returns the URL of a static file, with its content hash. An unknown
// file is an error, so a typo cannot reach visitors as a broken link.
func (v *Views) asset(name string) (string, error) {
	hash, err := v.hash(name)
	if err != nil {
		return "", err
	}
	u := url.URL{Path: v.options.StaticPrefix + name, RawQuery: "v=" + hash}
	return u.String(), nil
}

func (v *Views) hash(name string) (string, error) {
	if v.options.Reload && v.options.Static != nil {
		return hashFile(v.options.Static, name)
	}
	hash, ok := v.hashes[name]
	if !ok {
		return "", fmt.Errorf("static file %q: %w", name, fs.ErrNotExist)
	}
	return hash, nil
}

type readSeekCloser struct {
	io.ReadSeeker
	io.Closer
}

// open returns a file that can seek, as http.ServeContent needs. Files from
// embed.FS and os.DirFS can; others are read into memory.
func (v *Views) open(name string) (io.ReadSeekCloser, error) {
	f, err := v.options.Static.Open(name)
	if err != nil {
		return nil, err
	}
	if s, ok := f.(io.ReadSeeker); ok {
		return readSeekCloser{s, f}, nil
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return readSeekCloser{bytes.NewReader(data), f}, nil
}

func hashFiles(fsys fs.FS) (map[string]string, error) {
	hashes := map[string]string{}
	if fsys == nil {
		return hashes, nil
	}
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		hashes[path], err = hashFile(fsys, path)
		return err
	})
	return hashes, err
}

func hashFile(fsys fs.FS, name string) (string, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)[:12]), nil
}
