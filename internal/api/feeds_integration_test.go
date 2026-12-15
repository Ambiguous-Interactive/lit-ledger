package api_test

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

type atomFeedResponse struct {
	Link struct {
		Href string `xml:"href,attr"`
	} `xml:"link"`
	Entries []struct {
		Link struct {
			Href string `xml:"href,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

func TestRecentFeedUsesAbsoluteLinks(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	bookRepo := db.NewBookRepository(database)
	if _, err := bookRepo.Create(context.Background(), &models.Book{Title: "Feed Book", Description: "Desc"}); err != nil {
		t.Fatalf("BookRepository.Create() returned unexpected error: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "http://library.example/api/feeds/recent.xml", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/feeds/recent.xml expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var feed atomFeedResponse
	if err := xml.Unmarshal(rec.Body.Bytes(), &feed); err != nil {
		t.Fatalf("xml.Unmarshal() returned unexpected error: %v", err)
	}

	if feed.Link.Href != "http://library.example/api/feeds/recent.xml" {
		t.Fatalf("feed self link = %q, want %q", feed.Link.Href, "http://library.example/api/feeds/recent.xml")
	}
	if len(feed.Entries) == 0 {
		t.Fatal("feed entries length = 0, want at least 1")
	}
	if !strings.HasPrefix(feed.Entries[0].Link.Href, "http://library.example/books/") {
		t.Fatalf("entry link = %q, want prefix %q", feed.Entries[0].Link.Href, "http://library.example/books/")
	}
}
