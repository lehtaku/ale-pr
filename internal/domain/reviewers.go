package domain

// ReviewerChange returns the users of add who aren't in current and the users of remove who are, each once and in
// the order given. Users are compared by ID. A user in both add and remove, or the author in add, is a usage error;
// an author without an ID (a deleted account) matches nobody.
func ReviewerChange(current, add, remove []User, author User) (added, removed []User, err error) {
	requested := map[string]bool{}
	for _, u := range current {
		requested[u.ID] = true
	}
	removing := map[string]bool{}
	for _, u := range remove {
		removing[u.ID] = true
	}

	added, removed = []User{}, []User{}
	seen := map[string]bool{}
	for _, u := range add {
		switch {
		case removing[u.ID]:
			return nil, nil, Errorf(CodeUsage, "%s is given to both --add and --remove", u.DisplayName)
		case author.ID != "" && u.ID == author.ID:
			return nil, nil, Errorf(CodeUsage, "%s is the pull request's author and can't review it", u.DisplayName)
		case !requested[u.ID] && !seen[u.ID]:
			added = append(added, u)
		}
		seen[u.ID] = true
	}
	for _, u := range remove {
		if requested[u.ID] && !seen[u.ID] {
			removed = append(removed, u)
		}
		seen[u.ID] = true
	}
	return added, removed, nil
}
