package domain

// CheckUnblock evaluates rule B (spec §5.6) for the user with userID. A thread counts as the user's when its first
// comment is theirs, and as resolvable when its Resolved is set. pushed reports whether the author pushed since the
// user's latest change request, made at requestedAt.
func CheckUnblock(threads []Thread, userID string, requestedAt *string, pushed bool) UnblockConditions {
	unresolved := []string{}
	for _, t := range threads {
		if len(t.Comments) > 0 && t.Comments[0].Author.ID == userID && t.Resolved != nil && !*t.Resolved {
			unresolved = append(unresolved, t.ID)
		}
	}
	return UnblockConditions{
		ThreadsResolved:     ThreadsCondition{Met: len(unresolved) == 0, UnresolvedThreadIDs: unresolved},
		CommitsAfterRequest: CommitsCondition{Met: pushed, RequestedAt: requestedAt},
	}
}
