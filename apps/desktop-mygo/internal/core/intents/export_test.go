package intents

import "dringgphone/desktop/internal/core/domain"

// MarkAnsweringForTest marks an answer for the call as in flight (the re-entry guard of Answer).
func (s *Store) MarkAnsweringForTest(id domain.CallID) {
	s.answeringMu.Lock()
	s.answering[id] = struct{}{}
	s.answeringMu.Unlock()
}

// FirstLine exposes firstLine to the tests.
var FirstLine = firstLine
