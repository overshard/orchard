package main

// Identity is hardcoded, never configured. Only secrets and paths a Dockerfile
// sets come from the environment.
const (
	baseURL  = "https://work.bythewood.me"
	siteName = "work"
	siteDesc = "A pretend remote desktop where four AI agents work an office job. Every name and number on it is made up."

	// Must match the first hostname label, like every other source label.
	selfSource = "work"

	// The property id from analytics.bythewood.me, and empty until one is made
	// there. It is in the page source by design, so it is not a secret.
	analyticsID = ""
)

const sourceURL = "https://github.com/overshard/orchard/tree/main/sites/work.bythewood.me"
