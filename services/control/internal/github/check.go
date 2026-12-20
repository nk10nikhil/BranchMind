package github

// Current comes from the trusted provider at dispatch, not delivery ordering.
// Recheck both immutable revisions before publishing any conclusion.
type Current struct {
	Installation, Repository int64
	Number                   int32
	Base, Head               string
	Open, VerifiedPreviews   bool
}
type Check struct {
	Name       string `json:"name"`
	Head       string `json:"head_sha"`
	External   string `json:"external_id"`
	Conclusion string `json:"conclusion"`
}

func (d Delivery) Result(current Current, verdict string) (Check, error) {
	if !current.Open || d.Action == "closed" || current.Installation != d.Installation || current.Repository != d.Repository || current.Number != d.Number || current.Base != d.Base || current.Head != d.Head {
		return Check{}, ErrDenied
	}
	conclusion := "action_required"
	if current.VerifiedPreviews {
		switch verdict {
		case "blocking":
			conclusion = "failure"
		case "pass":
			conclusion = "success"
		case "cancelled":
			conclusion = "cancelled"
		}
	}
	return Check{"BranchMind", d.Head, d.ID, conclusion}, nil
}
