package main

import (
	hyperbaseclient "bmkgearthquakecollector/hyperbase"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeHyperbase answers like Hyperbase: a duplicate datetime gives status 500.
type fakeHyperbase struct {
	stored               map[string]bool
	logins, posts, dupes int
	validToken           string
	loginFails, reject   bool
}

func (f *fakeHyperbase) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, message string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"status": "x", "message": message}})
	}
	if r.URL.Path == "/api/rest/auth/token-based" {
		f.logins++
		if f.loginFails {
			fail(500, "down")
			return
		}
		f.validToken = uuid.NewString()
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"token": f.validToken}})
		return
	}
	f.posts++
	if r.Header.Get("Authorization") != "Bearer "+f.validToken {
		fail(401, "401 Unauthorized")
		return
	}
	var body map[string]any
	json.NewDecoder(r.Body).Decode(&body)
	datetime := body["datetime"].(string)
	if f.stored[datetime] {
		f.dupes++
		fail(500, "Duplicate value in field 'datetime' violates unique constraint")
		return
	}
	if f.reject {
		fail(400, "bad record")
		return
	}
	f.stored[datetime] = true
	w.WriteHeader(201)
	w.Write([]byte(`{"data":{}}`))
}

func setup(t *testing.T) (*fakeHyperbase, *httptest.Server, func() *syncer) {
	f := &fakeHyperbase{stored: map[string]bool{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	return f, server, func() *syncer {
		h := hyperbaseclient.New(server.URL)
		return &syncer{
			login:  func() error { return h.Authenticate(uuid.New(), "t", uuid.New(), nil) },
			insert: h.SetProject(uuid.New()).SetCollection(uuid.New()).InsertOne,
			stored: map[time.Time]struct{}{},
		}
	}
}

func quakes(hours ...int) []map[string]any {
	var records []map[string]any
	for _, h := range hours {
		records = append(records, map[string]any{"datetime": time.Date(2026, 12, 31, h, 0, 0, 0, time.UTC), "coordinates": "0,0"})
	}
	return records
}

func expect(t *testing.T, name string, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %d, want %d", name, got, want)
	}
}

func TestSendsEachEarthquakeOnce(t *testing.T) {
	f, _, newSyncer := setup(t)
	s := newSyncer()
	s.save(quakes(1, 2, 2, 1))
	s.save(quakes(1, 2))
	s.save(quakes(3, 1, 2))
	expect(t, "posts", f.posts, 3)
	expect(t, "stored", len(f.stored), 3)
	expect(t, "duplicates", f.dupes, 0)
	expect(t, "logins", f.logins, 1)

	// After a restart, known earthquakes are sent once and then remembered.
	s = newSyncer()
	s.save(quakes(1, 2, 3))
	s.save(quakes(1, 2, 3))
	expect(t, "duplicates after restart", f.dupes, 3)
}

func TestExpiredTokenIsRenewed(t *testing.T) {
	f, _, newSyncer := setup(t)
	s := newSyncer()
	s.save(quakes(1))
	f.validToken = "expired"
	s.save(quakes(1, 2, 3))
	expect(t, "stored", len(f.stored), 3)
	expect(t, "logins", f.logins, 2)
}

func TestFailedLoginIsTriedAgain(t *testing.T) {
	f, _, newSyncer := setup(t)
	s := newSyncer()
	f.loginFails = true
	s.save(quakes(1))
	expect(t, "posts", f.posts, 0)
	f.loginFails = false
	s.save(quakes(1))
	expect(t, "stored", len(f.stored), 1)
}

func TestUnreachableHyperbaseIsTriedAgain(t *testing.T) {
	f, server, newSyncer := setup(t)
	s := newSyncer()
	s.save(quakes(1))
	insert := s.insert
	attempts := 0
	server.CloseClientConnections()
	dead := hyperbaseclient.New("http://127.0.0.1:1").SetProject(uuid.New()).SetCollection(uuid.New())
	s.insert = func(d map[string]any) error { attempts++; return dead.InsertOne(d) }
	s.save(quakes(1, 2, 3, 4))
	expect(t, "attempts", attempts, 2)
	s.insert = insert
	s.save(quakes(1, 2, 3, 4))
	expect(t, "stored", len(f.stored), 4)
}

func TestRejectedRecordDoesNotBlockOthers(t *testing.T) {
	f, _, newSyncer := setup(t)
	s := newSyncer()
	f.reject = true
	s.save(quakes(1, 2))
	expect(t, "posts", f.posts, 3)
	expect(t, "remembered", len(s.stored), 0)
	f.reject = false
	s.save(quakes(1, 2))
	expect(t, "stored", len(f.stored), 2)
}
