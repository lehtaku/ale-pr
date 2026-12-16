package domain

import (
	"slices"
	"testing"
)

func TestCheckUnblock(t *testing.T) {
	yes, no := true, false
	thread := func(id, starter string, resolved *bool) Thread {
		return Thread{ID: id, Resolved: resolved, Comments: []Comment{{Author: User{ID: starter}}, {Author: User{ID: "me"}}}}
	}
	threads := []Thread{
		thread("1", "me", &no),
		thread("2", "me", &yes),
		thread("3", "me", nil),
		thread("4", "ann", &no),
		thread("5", "me", &no),
		{ID: "6", Resolved: &no, Comments: []Comment{}},
	}
	requestedAt := "2026-12-16T10:14:56Z"

	got := CheckUnblock(threads, "me", &requestedAt, true)
	if got.ThreadsResolved.Met || !slices.Equal(got.ThreadsResolved.UnresolvedThreadIDs, []string{"1", "5"}) ||
		!got.CommitsAfterRequest.Met || *got.CommitsAfterRequest.RequestedAt != requestedAt || got.Met() {
		t.Errorf("conditions %+v", got)
	}

	got = CheckUnblock(threads[1:4], "me", nil, true)
	if !got.ThreadsResolved.Met || got.ThreadsResolved.UnresolvedThreadIDs == nil || len(got.ThreadsResolved.UnresolvedThreadIDs) != 0 || !got.Met() {
		t.Errorf("conditions %+v", got)
	}

	if got = CheckUnblock(nil, "me", &requestedAt, false); !got.ThreadsResolved.Met || got.CommitsAfterRequest.Met || got.Met() {
		t.Errorf("conditions %+v", got)
	}
}
