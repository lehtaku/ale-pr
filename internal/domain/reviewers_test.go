package domain

import (
	"errors"
	"slices"
	"testing"
)

func TestReviewerChange(t *testing.T) {
	ann, bob, cid, dee := User{ID: "1"}, User{ID: "2"}, User{ID: "3"}, User{ID: "4"}
	author := User{ID: "9"}
	tests := []struct {
		name                   string
		current, add, remove   []User
		wantAdded, wantRemoved []User
	}{
		{"add and remove", []User{ann, bob}, []User{cid, dee}, []User{bob}, []User{cid, dee}, []User{bob}},
		{"already requested", []User{ann}, []User{ann, cid}, nil, []User{cid}, []User{}},
		{"not requested", []User{ann}, nil, []User{bob, ann}, []User{}, []User{ann}},
		{"repeated", []User{ann}, []User{cid, cid}, []User{ann, ann}, []User{cid}, []User{ann}},
		{"nothing to change", []User{ann}, []User{ann}, []User{bob}, []User{}, []User{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			added, removed, err := ReviewerChange(tt.current, tt.add, tt.remove, author)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(added, tt.wantAdded) || !slices.Equal(removed, tt.wantRemoved) {
				t.Errorf("added %v, removed %v", added, removed)
			}
		})
	}
}

func TestReviewerChangeErrors(t *testing.T) {
	ann := User{ID: "1", DisplayName: "Ann"}
	author := User{ID: "9", DisplayName: "Author"}
	tests := []struct {
		name        string
		add, remove []User
		message     string
	}{
		{"add and remove", []User{ann}, []User{ann}, "Ann is given to both --add and --remove"},
		{"author", []User{author}, nil, "Author is the pull request's author and can't review it"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := ReviewerChange(nil, tt.add, tt.remove, author)
			var domainErr *Error
			if !errors.As(err, &domainErr) || domainErr.Code != CodeUsage || domainErr.Message != tt.message {
				t.Errorf("error %v", err)
			}
		})
	}
}

func TestReviewerChangeUnknownAuthor(t *testing.T) {
	ghost := User{DisplayName: "ghost"}
	added, _, err := ReviewerChange(nil, []User{{ID: "1"}}, nil, ghost)
	if err != nil || len(added) != 1 {
		t.Errorf("added %v, error %v", added, err)
	}
}
