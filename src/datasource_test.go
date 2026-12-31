package beholder

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNetworkDataSourceRetriesBrokenCache(t *testing.T) {
	const valid = "<compendium><item><name>Ring</name></item></compendium>"
	for _, cached := range []string{"", "<compendium>"} {
		path := filepath.Join(t.TempDir(), "data.xml")
		if err := os.WriteFile(path, []byte(cached), 0600); err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, valid)
		}))
		source := &networkDataSource{URL: server.URL, localPath: path, parse: ParseXML}
		entities, err := source.GetEntities()
		server.Close()
		if err != nil || len(entities) != 1 {
			t.Fatalf("cache %q: got %d entities, err %v", cached, len(entities), err)
		}
		// A valid cache must still work offline.
		if entities, err := source.GetEntities(); err != nil || len(entities) != 1 {
			t.Fatalf("offline: got %d entities, err %v", len(entities), err)
		}
	}
}

func TestNetworkDataSourceRejectsBadDownloads(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		length string
		body   string
	}{
		{"HTTP error", 503, "", "<compendium/>"},
		{"short response", 200, "100", "<compendium/>"},
		{"empty", 200, "", ""},
		{"incomplete XML", 200, "", "<compendium>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.length != "" {
					w.Header().Set("Content-Length", tc.length)
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			dir := t.TempDir()
			path := filepath.Join(dir, "data.xml")
			source := &networkDataSource{URL: server.URL, localPath: path, parse: ParseXML}
			if _, err := source.GetEntities(); err == nil {
				t.Fatal("expected a download or parse error")
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatalf("expected no cache or temporary files, got %v, err %v", files, err)
			}
		})
	}
}

func TestNetworkDataSourceKeepsCacheOnFailedRefresh(t *testing.T) {
	const cached = "{"
	path := filepath.Join(t.TempDir(), "srd.json")
	if err := os.WriteFile(path, []byte(cached), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"content":["abc"`)
	}))
	defer server.Close()
	source := &networkDataSource{URL: server.URL, localPath: path, parse: parseRulesJSON}
	if _, err := source.GetEntities(); err == nil || !strings.Contains(err.Error(), server.URL) || !strings.Contains(err.Error(), path) {
		t.Fatalf("expected errors for both the cache and the download, got %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != cached {
		t.Fatalf("expected original cache, got %q, err %v", data, err)
	}
}
