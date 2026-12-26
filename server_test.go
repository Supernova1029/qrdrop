package main

import (
	"archive/zip"
	"bytes"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func start(t *testing.T, s *server) string {
	t.Helper()
	s.token = "secret"
	s.log = t.Logf
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	return ts.URL
}

func get(t *testing.T, url string) (*http.Response, []byte) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, body
}

func share(t *testing.T, paths ...string) string {
	t.Helper()
	items, err := newItems(paths)
	if err != nil {
		t.Fatal(err)
	}
	return start(t, &server{items: items})
}

func TestSendFile(t *testing.T) {
	name := "foto liburan é #1.txt"
	base := share(t, write(t, filepath.Join(t.TempDir(), name), "hello phone"))

	if _, page := get(t, base+"/secret/"); !bytes.Contains(page, []byte("foto liburan é #1.txt")) {
		t.Error("the page does not list the file")
	}
	res, body := get(t, base+"/secret/get/0")
	if string(body) != "hello phone" {
		t.Errorf("got %q", body)
	}
	_, params, err := mime.ParseMediaType(res.Header.Get("Content-Disposition"))
	if err != nil || params["filename"] != name {
		t.Errorf("file name is %q, %v", params["filename"], err)
	}

	req, _ := http.NewRequest("GET", base+"/secret/get/0", nil)
	req.Header.Set("Range", "bytes=6-")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if part, _ := io.ReadAll(res.Body); res.StatusCode != 206 || string(part) != "phone" {
		t.Errorf("resuming gave %d %q", res.StatusCode, part)
	}
}

func TestNotFound(t *testing.T) {
	base := share(t, write(t, filepath.Join(t.TempDir(), "a.txt"), "a"))
	for _, p := range []string{"/", "/wrong/", "/wrong/get/0", "/secret/get/1", "/secret/get/-1", "/secret/get/x", "/secret/all", "/secret/../a.txt"} {
		if res, _ := get(t, base+p); res.StatusCode != 404 {
			t.Errorf("%s gave %d, want 404", p, res.StatusCode)
		}
	}
	res, err := http.Post(base+"/secret/upload?name=x", "", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Errorf("uploading while sending gave %d, want 404", res.StatusCode)
	}
}

func unzip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(b)
	}
	return files
}

func TestSendFolderAndAll(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "trip", "one.txt"), "1")
	write(t, filepath.Join(dir, "trip", "deep", "two.txt"), "2")
	os.Mkdir(filepath.Join(dir, "trip", "empty"), 0o755)
	a := write(t, filepath.Join(dir, "x", "same.txt"), "first")
	b := write(t, filepath.Join(dir, "y", "same.txt"), "second")
	base := share(t, filepath.Join(dir, "trip"), a, b)

	_, body := get(t, base+"/secret/get/0")
	files := unzip(t, body)
	if files["trip/one.txt"] != "1" || files["trip/deep/two.txt"] != "2" {
		t.Errorf("folder zip has %v", files)
	}
	if _, ok := files["trip/empty/"]; !ok {
		t.Error("the empty folder is missing")
	}

	_, body = get(t, base+"/secret/all")
	files = unzip(t, body)
	if files["same.txt"] != "first" || files["same (1).txt"] != "second" || files["trip/one.txt"] != "1" {
		t.Errorf("zip of everything has %v", files)
	}
}

func TestReceive(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "in")
	write(t, filepath.Join(dir, "a.txt"), "already here")
	base := start(t, &server{dir: dir})

	send := func(name, content string) {
		t.Helper()
		res, err := http.Post(base+"/secret/upload?name="+url.QueryEscape(name), "application/octet-stream", strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 204 {
			t.Fatalf("%s gave %d", name, res.StatusCode)
		}
	}
	send("a.txt", "new")
	send("../escape.txt", "up")
	send(`..\..\escape2.txt`, "up")
	send("empty", "")

	want := map[string]string{"a.txt": "already here", "a (1).txt": "new", "escape.txt": "up", "escape2.txt": "up", "empty": ""}
	entries, _ := os.ReadDir(dir)
	if len(entries) != len(want) {
		t.Errorf("folder has %v", entries)
	}
	for name, content := range want {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != content {
			t.Errorf("%s has %q, %v", name, got, err)
		}
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 1 {
		t.Errorf("something was written outside the folder: %v", entries)
	}
}

func TestBrokenUploadLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	s := &server{dir: dir}
	base := start(t, s)
	conn, err := net.Dial("tcp", strings.TrimPrefix(base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(conn, "POST /secret/upload?name=big.bin HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\nonly this")

	count := func() int { entries, _ := os.ReadDir(dir); return len(entries) }
	waitFor := func(n int) {
		t.Helper()
		for i := 0; count() != n; i++ {
			if i == 200 {
				t.Fatalf("folder has %d files, want %d", count(), n)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitFor(1) // the .part file
	conn.Close()
	waitFor(0)
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"photo.jpg":           "photo.jpg",
		"foto é 日本.png":       "foto é 日本.png",
		"../../etc/passwd":    "passwd",
		`C:\Windows\evil.exe`: "evil.exe",
		"file.txt:stream":     "file.txt_stream",
		".bashrc":             "bashrc",
		"..":                  "file",
		"":                    "file",
		"a\x1b[31m\n.txt":     "a[31m.txt",
		"nul.txt":             "_nul.txt",
		"COM1":                "_COM1",
		"common.txt":          "common.txt",
		"trailing. . ":        "trailing",
	} {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
	long := safeName(strings.Repeat("日", 300) + ".jpg")
	if len(long) > maxNameBytes || !strings.HasSuffix(long, "日.jpg") {
		t.Errorf("long name became %d bytes: %q", len(long), long)
	}
}

func TestRank(t *testing.T) {
	wifi := address{net.IPv4(192, 168, 1, 5), "Wi-Fi"}
	vpn := address{net.IPv4(10, 8, 0, 2), "Tailscale"}
	if rank(wifi, vpn.ip) >= rank(vpn, vpn.ip) {
		t.Error("Wi-Fi should win from a VPN that has the default route")
	}
}
