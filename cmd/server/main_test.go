package main

import (
	"net/http/httptest"
	"testing"

	"git.sr.ht/~ethanmdavidson/when2water/internal/database"
	"git.sr.ht/~ethanmdavidson/when2water/internal/observe"
	"github.com/gofiber/fiber/v2"
	"github.com/rs/zerolog"
)

const etag = "testEtag"

func TestIndex(t *testing.T) {
	observer := observe.NewObserver(true, "")
	dbBus := database.NewSQLiteBus(":memory:", "", observer)
	handler := newHandler(dbBus, observer, etag)
	app := handler.createApp()

	req := httptest.NewRequest("GET", "/", nil)

	resp, err := app.Test(req)
	if err != nil {
		t.Error(err)
	}
	if resp.StatusCode != 200 {
		t.Errorf("Expected statusCode 200, got %d", resp.StatusCode)
	}
	respEtag := resp.Header.Get(fiber.HeaderETag)
	if respEtag != etag {
		t.Errorf("Response didn't include correct etag header, expected %s, got %s", etag, respEtag)
	}
}

func TestIndexCached(t *testing.T) {
	observer := observe.NewObserver(true, "")
	dbBus := database.NewSQLiteBus(":memory:", "", observer)
	handler := newHandler(dbBus, observer, etag)
	app := handler.createApp()

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set(fiber.HeaderIfNoneMatch, etag)

	resp, err := app.Test(req)
	if err != nil {
		t.Error(err)
	}
	if resp.StatusCode != 304 {
		t.Errorf("Expected statusCode 304, got %d", resp.StatusCode)
	}
}

/*
	These benchmarks aren't very useful, since it has to go through

the whole code in app.Test() which starts the server, constructs
the context, etc. Also, rate limiter keeps getting in the way.
A better way to do it would be to create the
fiber.Ctx for a request and pass that directly to the handler.
*/
func BenchmarkIndex(b *testing.B) {
	zerolog.SetGlobalLevel(zerolog.Disabled)
	observer := observe.NewObserver(false, "")
	dbBus := database.NewSQLiteBus(":memory:", "", observer)
	handler := newHandler(dbBus, observer, etag)
	app := handler.createApp()
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "127.0.0.1"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp, err := app.Test(req)
		if err != nil {
			b.Error(err)
		}
		if resp.StatusCode != 200 {
			b.Errorf("Status code wasn't 200, was %d", resp.StatusCode)
		}
	}
}

func BenchmarkStyles(b *testing.B) {
	zerolog.SetGlobalLevel(zerolog.Disabled)
	observer := observe.NewObserver(false, "")
	dbBus := database.NewSQLiteBus(":memory:", "", observer)
	handler := newHandler(dbBus, observer, etag)
	app := handler.createApp()
	req := httptest.NewRequest("GET", "/water.v2.1.1.min.css", nil)
	req.RemoteAddr = "127.0.0.1"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp, err := app.Test(req)
		if err != nil {
			b.Error(err)
		}
		if resp.StatusCode != 200 {
			b.Errorf("Status code wasn't 200, was %d", resp.StatusCode)
		}
	}
}
