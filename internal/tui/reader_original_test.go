package tui

import (
	"archive/zip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/KabosuNeko/Futon/internal/api"
)

type rewriteHost struct{ url string }

// RoundTrip sends every request to the test server, keeping its path.
func (r rewriteHost) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = "http", strings.TrimPrefix(r.url, "http://")
	return new(http.Transport).RoundTrip(req)
}

func TestSavedAndExportedPagesAreTheOriginals(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const magic = "\xff\xd8\xff"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/at-home/"):
			io.WriteString(w, `{"baseUrl":"http://node","chapter":{"hash":"h","data":["1","2"],"dataSaver":["1","2"]}}`)
		case strings.HasPrefix(r.URL.Path, "/data/"):
			io.WriteString(w, magic+"original"+r.URL.Path)
		default:
			io.WriteString(w, magic+"reduced")
		}
	}))
	defer srv.Close()
	old := http.DefaultTransport
	http.DefaultTransport = rewriteHost{srv.URL}
	defer func() { http.DefaultTransport = old }()

	p, reduced := api.NewMangaDexProvider(), [][]byte{[]byte(magic + "reduced"), []byte(magic + "reduced")}
	saved := saveImageCmd(p, "c", reduced[1], "T", "1", 1)().(imageSavedMsg)
	if saved.err != nil {
		t.Fatal(saved.err)
	}
	if data, _ := os.ReadFile(saved.path); string(data) != magic+"original/data/h/2" || !strings.Contains(saved.path, "_Pg2.") {
		t.Errorf("%s = %q, want original page 2", saved.path, data)
	}

	exported := exportReaderCBZCmd(p, "c", "T", "1", reduced, []string{"a", "b"})().(cbzExportedMsg)
	if exported.err != nil {
		t.Fatal(exported.err)
	}
	zr, err := zip.OpenReader(exported.path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	f, err := zr.Open("001.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := io.ReadAll(f); string(data) != magic+"original/data/h/1" {
		t.Errorf("CBZ page 1 = %q, want the original", data)
	}
}

func TestReaderKeepsRefreshedLinks(t *testing.T) {
	m := newReadingModel(2)
	m.urls = []string{"old1", "old2"}
	m, _ = m.update(downloadProgressMsg{index: 0, chapterID: "c1", data: []byte{1}, urls: []string{"new1", "new2"}})
	if m.urls[1] != "new2" {
		t.Errorf("urls = %v, want the new links for the next pages", m.urls)
	}
}
