package main

// Identity is hardcoded, never configured. Only secrets and paths a Dockerfile
// sets come from the environment.
const (
	baseURL = "https://browser.bythewood.me"

	// Must match the first hostname label, like every other source label.
	selfSource = "browser"

	// KasmVNC serves its viewer and its websocket from Brave's container, on a
	// network only this page and the agent's container are on.
	vncURL = "http://orchard-browser-vnc:8000"

	authVerifyURL = "http://orchard-auth:8000/verify"
)
