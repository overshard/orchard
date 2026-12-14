package main

// Identity is hardcoded and this site has no credentials at all, so it needs
// no .env.
const (
	baseURL     = "https://blog.bythewood.me"
	siteName    = "Isaac Bythewood's Blog"
	authorName  = "Isaac Bythewood"
	githubUser  = "overshard"
	analyticsID = "0d379e18-9ea7-4228-a8bf-82369c25ab84"
)

type FooterLink struct {
	Label string
	Href  string
}

var footerLinks = []FooterLink{
	{Label: "rss", Href: feedPath},
	{Label: "github", Href: "https://github.com/overshard"},
	{Label: "linkedin", Href: "https://www.linkedin.com/in/ibythewood/"},
	{Label: "analytics", Href: "https://analytics.bythewood.me/" + analyticsID},
	{Label: "status", Href: "https://status.bythewood.me/3b7aec61-6397-4d8f-b1b4-1a4649f149cd"},
}

const sourceURL = "https://github.com/" + githubUser + "/orchard/tree/main/sites/blog.bythewood.me"
