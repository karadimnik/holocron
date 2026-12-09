package web

import (
	"fmt"
	"sync"
	"time"
)

// signInsFileName holds when each account last signed in. It is a file of its own so that a
// sign-in never rewrites users.json, which `holocron user` changes from another process.
const signInsFileName = "signins.json"

type signInsDoc struct {
	Version int                  `json:"version"`
	Last    map[string]time.Time `json:"last"` // by user id
}

// signInStore is signins.json in the auth folder: written by the web app, read also by
// `holocron user list`.
type signInStore struct {
	file *privateJSON

	mu   sync.Mutex
	last map[string]time.Time
}

func newSignInStore(dir string) *signInStore {
	return &signInStore{file: newPrivateJSON(dir, signInsFileName), last: map[string]time.Time{}}
}

func (s *signInStore) loadLocked() error {
	var doc signInsDoc
	changed, err := s.file.readIfChanged(&doc)
	if err != nil {
		return fmt.Errorf("%s: %w", signInsFileName, err)
	}
	if !changed {
		return nil
	}
	s.last = map[string]time.Time{}
	if doc.Version == authFileVersion && doc.Last != nil {
		s.last = doc.Last
	}
	return nil
}

// record notes a successful sign-in of userID. A file that cannot be read is started afresh.
func (s *signInStore) record(userID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		s.last = map[string]time.Time{}
		s.file.forget()
	}
	s.last[userID] = at.UTC()
	return s.file.write(signInsDoc{Version: authFileVersion, Last: s.last})
}

// all is a copy of the last sign-in of every account that has one, by user id.
func (s *signInStore) all() (map[string]time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return nil, err
	}
	out := make(map[string]time.Time, len(s.last))
	for id, at := range s.last {
		out[id] = at
	}
	return out, nil
}
