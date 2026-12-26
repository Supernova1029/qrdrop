package main

import (
	"archive/zip"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed page.html
var pageHTML string

var pageTemplate = template.Must(template.New("page").Parse(pageHTML))

// item is one file or folder being shared.
type item struct {
	Name  string // what the other device sees
	Path  string
	Size  int64
	IsDir bool
}

func (it item) SizeText() string {
	if it.IsDir {
		return "folder, as a zip"
	}
	return formatSize(it.Size)
}

// server shares items, or if dir is set, saves uploads into it. Every URL
// starts with a random token, which only the QR code gives away.
type server struct {
	token string
	items []item
	dir   string
	log   func(format string, args ...any)

	saveMu sync.Mutex     // held while picking a free name and taking it
	active sync.WaitGroup // uploads that still have a .part file to clean up
}

func newToken() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func newItems(paths []string) ([]item, error) {
	var items []item
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(abs)
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s does not exist", p)
		} else if err != nil {
			return nil, err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a file or a folder", p)
		}
		name := filepath.Base(abs)
		if info.IsDir() {
			name = safeName(name) // the root of a drive has no usable name
		}
		items = append(items, item{Name: name, Path: abs, Size: info.Size(), IsDir: info.IsDir()})
	}
	return items, nil
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, rest, slash := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) != 1 {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")

	isGet := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case !slash && isGet:
		http.Redirect(w, r, "/"+s.token+"/", http.StatusFound)
	case rest == "" && isGet:
		h.Set("Content-Type", "text/html; charset=utf-8")
		pageTemplate.Execute(w, map[string]any{"Receive": s.dir != "", "Items": s.items})
	case rest == "upload" && r.Method == http.MethodPost && s.dir != "":
		s.upload(w, r)
	case rest == "all" && isGet && len(s.items) > 1:
		s.sendZip(w, r, "lempar.zip", s.items)
	case strings.HasPrefix(rest, "get/") && isGet:
		i, err := strconv.Atoi(strings.TrimPrefix(rest, "get/"))
		if err != nil || i < 0 || i >= len(s.items) {
			http.NotFound(w, r)
			return
		}
		if it := s.items[i]; it.IsDir {
			s.sendZip(w, r, it.Name+".zip", []item{it})
		} else {
			s.sendFile(w, r, it)
		}
	default:
		http.NotFound(w, r)
	}
}

func setDownload(h http.Header, name string) {
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
}

func (s *server) sendFile(w http.ResponseWriter, r *http.Request, it item) {
	f, err := os.Open(it.Path)
	if err != nil {
		s.log("Could not open %s: %v", it.Name, err)
		http.Error(w, "This file can't be opened any more.", http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, "This file can't be read.", http.StatusInternalServerError)
		return
	}
	setDownload(w.Header(), it.Name)
	cw := &countingWriter{ResponseWriter: w}
	start := time.Now()
	// ServeContent handles ranges, so an interrupted download can resume.
	http.ServeContent(cw, r, it.Name, info.ModTime(), f)
	if r.Method == http.MethodGet {
		s.logSent(it.Name, r, cw, start, nil)
	}
}

// sendZip zips items while sending them. Files are stored uncompressed: on a
// local network that is faster, and photos and videos don't compress anyway.
func (s *server) sendZip(w http.ResponseWriter, r *http.Request, name string, items []item) {
	w.Header().Set("Content-Type", "application/zip")
	setDownload(w.Header(), name)
	if r.Method == http.MethodHead {
		return
	}
	cw := &countingWriter{ResponseWriter: w}
	start := time.Now()
	zw := zip.NewWriter(cw)
	used := map[string]bool{}
	var err error
	for _, it := range items {
		root := it.Name
		for i := 1; used[strings.ToLower(root)]; i++ {
			ext := filepath.Ext(it.Name)
			root = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(it.Name, ext), i, ext)
		}
		used[strings.ToLower(root)] = true
		if err = addToZip(zw, it.Path, root); err != nil {
			break
		}
	}
	if err == nil {
		err = zw.Close()
	}
	s.logSent(name, r, cw, start, err)
	if err != nil {
		// Drop the connection, or the browser would take the broken zip
		// for a finished download.
		panic(http.ErrAbortHandler)
	}
}

func addToZip(zw *zip.Writer, src, root string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		name := path.Join(root, filepath.ToSlash(rel))
		if d.IsDir() {
			_, err := zw.Create(name + "/") // keeps empty folders
			return err
		}
		// Links inside a folder may point outside it, so they are left out.
		if p != src && !d.Type().IsRegular() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		out, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: info.ModTime()})
		if err != nil {
			return err
		}
		_, err = io.Copy(out, f)
		return err
	})
}

func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	s.active.Add(1)
	defer s.active.Done()

	name := safeName(r.URL.Query().Get("name"))
	start := time.Now()
	final, n, err := s.save(name, r.Body)
	if err != nil {
		s.log("Failed    %s from %s: %v", name, clientIP(r), err)
		http.Error(w, "The computer could not save this file.", http.StatusInternalServerError)
		return
	}
	s.log("Received  %s (%s) from %s in %s", filepath.Base(final), formatSize(n), clientIP(r), took(start))
	w.WriteHeader(http.StatusNoContent)
}

// save writes body to a .part file and renames it once it is complete, so a
// broken upload never looks like a finished one.
func (s *server) save(name string, body io.Reader) (final string, n int64, err error) {
	f, err := os.CreateTemp(s.dir, "lempar-*.part")
	if err != nil {
		return "", 0, err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if n, err = io.Copy(f, body); err != nil {
		return "", 0, err
	}
	if err = f.Close(); err != nil {
		return "", 0, err
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	if final, err = freePath(s.dir, name); err != nil {
		return "", 0, err
	}
	return final, n, os.Rename(f.Name(), final)
}

func (s *server) logSent(name string, r *http.Request, cw *countingWriter, start time.Time, err error) {
	if err == nil {
		err = cw.err
	}
	switch {
	case cw.err != nil:
		s.log("Stopped   %s to %s after %s", name, clientIP(r), formatSize(cw.n))
	case err != nil:
		s.log("Failed    %s to %s: %v", name, clientIP(r), err)
	case cw.n > 0:
		s.log("Sent      %s (%s) to %s in %s", name, formatSize(cw.n), clientIP(r), took(start))
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func took(start time.Time) string {
	return fmt.Sprintf("%.1f s", time.Since(start).Seconds())
}

// countingWriter remembers how much was sent and whether sending failed.
type countingWriter struct {
	http.ResponseWriter
	n   int64
	err error
}

func (w *countingWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	w.n += int64(n)
	if err != nil {
		w.err = err
	}
	return n, err
}
