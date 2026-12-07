package controllers

// CreatePRRequest is the body of POST /api/v1/prs. RepoURL is the repository's
// git remote URL (the origin), which picks the SCM provider.
type CreatePRRequest struct {
	RepoURL string `json:"repoUrl" minLength:"1"`
	// Head is the source branch, which must already be pushed.
	Head  string `json:"head" minLength:"1"`
	Title string `json:"title" minLength:"1"`
	Body  string `json:"body,omitempty"`
	// Base is the destination branch; the repository's default branch when omitted.
	Base string `json:"base,omitempty"`
}

// CreatePRResponse is the body of POST /api/v1/prs (201).
type CreatePRResponse struct {
	PRNumber int    `json:"prNumber"`
	URL      string `json:"url"`
}
