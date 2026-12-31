package main

import (
	hyperbaseclient "bmkgearthquakecollector/hyperbase"
	"errors"
	"log"
	"net/url"
	"time"
)

type syncer struct {
	login    func() error
	insert   func(map[string]any) error
	loggedIn bool

	// stored holds the datetime, the unique field of the collection, of every
	// earthquake known to be in Hyperbase. BMKG repeats the same earthquakes on
	// each request, and sending them again only causes duplicate errors.
	stored map[time.Time]struct{}
}

// save sends the earthquakes that are not in Hyperbase yet. Anything that fails
// is not marked as stored, so it is sent again on the next run.
func (s *syncer) save(records []map[string]any) {
	if !s.loggedIn && !s.authenticate() {
		return
	}

	retried := false
	for _, record := range records {
		datetime := record["datetime"].(time.Time).UTC()
		if _, ok := s.stored[datetime]; ok {
			continue
		}

		err := s.insert(record)
		if err != nil && !errors.Is(err, hyperbaseclient.ErrDuplicate) && !retried {
			// The token may have expired: log in again and retry, once per run.
			retried = true
			if !s.authenticate() {
				return
			}
			err = s.insert(record)
		}

		switch {
		case err == nil:
			log.Println("Successfully save gempa data", "datetime:", datetime, "coordinates:", record["coordinates"])
		case errors.Is(err, hyperbaseclient.ErrDuplicate):
			log.Println("Already stored gempa data", "datetime:", datetime, "coordinates:", record["coordinates"])
		default:
			log.Println("Failed to save gempa data", "datetime:", datetime, "error:", err)
			var connErr *url.Error
			if errors.As(err, &connErr) {
				return // Hyperbase is unreachable, the other records would fail too
			}
			continue
		}
		s.stored[datetime] = struct{}{}
	}
}

func (s *syncer) authenticate() bool {
	err := s.login()
	if err != nil {
		log.Println("Failed to log in to Hyperbase:", err)
	}
	s.loggedIn = err == nil
	return s.loggedIn
}
