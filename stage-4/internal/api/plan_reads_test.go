package api_test

import (
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"exposure/internal/api"
	"exposure/internal/planner"
)

// held is a service whose plans stop until told to go on.
type held struct {
	*service
	entered chan struct{} // a plan has started to be worked out
	release chan struct{} // closed to let it finish
	plans   atomic.Int64
}

func holdingPlans(t *testing.T) *held {
	s := &held{service: exposed(t), entered: make(chan struct{}, 8), release: make(chan struct{})}
	s.http.Close()
	s.http = httptest.NewServer(api.New(s.store, func(in planner.Input) []planner.Upgrade {
		s.plans.Add(1)
		s.entered <- struct{}{}
		<-s.release
		return planner.Plan(in)
	}))
	return s
}

// send makes a request in the background and returns where its answer arrives.
func (s *held) send(method, path, token, key, body string) <-chan string {
	done := make(chan string, 1)
	go func() {
		_, answer := s.call(method, path, token, key, body)
		done <- answer
	}()
	return done
}

func within(t *testing.T, what string, answer <-chan string) string {
	t.Helper()
	select {
	case got := <-answer:
		return got
	case <-time.After(10 * time.Second):
		t.Fatalf("%s got no answer", what)
		return ""
	}
}

func waits(t *testing.T, what string, answer <-chan string) {
	t.Helper()
	select {
	case got := <-answer:
		t.Fatalf("%s answered %s while a plan was being worked out", what, got)
	case <-time.After(100 * time.Millisecond):
	}
}

const planBody = `{"day":7,"slots":5}`

func TestReadsGoOnWhileAPlanIsWorkedOut(t *testing.T) {
	s := holdingPlans(t)
	reads := []string{"/summary", "/exposures", "/summary?as_of=4", "/deployments/d1", "/_test/export"}
	before := map[string]string{}
	for _, path := range reads {
		before[path] = s.get(200, path, "ops")
	}
	first := s.send("POST", "/plans", "ops", "the-plan", planBody)
	<-s.entered

	// Writers queue up behind the plan, the same request among them.
	copied := s.send("POST", "/plans", "ops", "the-plan", planBody)
	another := s.send("POST", "/releases", "feed", "late", `{"package":"libz","version":"3.0.0","day":7}`)
	waits(t, "the copy of the plan", copied)
	waits(t, "a release", another)
	// None of them keeps a reader waiting, and nothing has changed yet.
	for _, path := range reads {
		if got := within(t, path, s.send("GET", path, "ops", "", "")); got != before[path] {
			t.Errorf("%s during a plan: got %s, want %s", path, got, before[path])
		}
	}

	close(s.release)
	plan := within(t, "the plan", first)
	if got := within(t, "the copy of the plan", copied); got != plan {
		t.Errorf("the copy got %s, the first %s", got, plan)
	}
	within(t, "the release", another)
	if n := s.plans.Load(); n != 1 {
		t.Errorf("%d plans were worked out, want 1", n)
	}
	s.restart()
	s.refused(409, "already_planned", "POST", "/plans", "ops", "again", planBody)
	if got := s.expect(201, "POST", "/plans", "ops", "the-plan", planBody); got != plan {
		t.Errorf("after a restart the plan is %s, first %s", got, plan)
	}
}

// An import replaces the state a plan is worked out from, so it takes its turn.
func TestImportWaitsForAPlan(t *testing.T) {
	s := holdingPlans(t)
	exported := s.get(200, "/_test/export", "")
	planned := s.send("POST", "/plans", "ops", "the-plan", planBody)
	<-s.entered
	imported := s.send("POST", "/_test/import", "", "", exported)
	waits(t, "the import", imported)

	close(s.release)
	within(t, "the plan", planned)
	within(t, "the import", imported)
	// The import came after the plan, so no day is planned, now or later.
	if got := s.get(200, "/_test/export", ""); got != exported {
		t.Errorf("after the import the state is %s, want %s", got, exported)
	}
	s.restart()
	if got := s.get(200, "/_test/export", ""); got != exported {
		t.Errorf("after a restart the state is %s, want %s", got, exported)
	}
}
