// Package useragent provides Traccia's default UserAgentParser: a small
// heuristic implementation with zero dependencies. It covers the common
// desktop/mobile browsers and OSes. Swap it for a fuller regex-database
// parser by implementing ports.UserAgentParser and wiring it in cmd/api.
package useragent

import (
	"strings"

	"github.com/antoniojosev/traccia/internal/domain"
)

type HeuristicParser struct{}

func NewHeuristicParser() *HeuristicParser {
	return &HeuristicParser{}
}

func (p *HeuristicParser) Parse(userAgent string) domain.DeviceInfo {
	ua := strings.ToLower(userAgent)
	if ua == "" {
		return domain.DeviceInfo{DeviceType: "unknown", Browser: "unknown", OS: "unknown"}
	}

	return domain.DeviceInfo{
		DeviceType: deviceType(ua),
		Browser:    browser(ua),
		OS:         os(ua),
	}
}

// automated lists fragments of user agents no person browses with: crawlers,
// headless browsers, auditing tools and HTTP libraries.
var automated = []string{
	"bot", "spider", "crawl", "slurp", "facebookexternalhit", "screenshot",
	"headless", "phantomjs", "puppeteer", "playwright", "selenium",
	"lighthouse", "pagespeed", "pingdom", "uptime",
	"curl", "wget", "postman", "python-", "go-http-client", "node-fetch", "axios", "scrapy", "java/",
}

func deviceType(ua string) string {
	switch {
	// Cubot is an Android phone brand.
	case containsAny(strings.ReplaceAll(ua, "cubot", ""), automated...):
		return "bot"
	case containsAny(ua, "ipad", "tablet") || (strings.Contains(ua, "android") && !strings.Contains(ua, "mobi")):
		return "tablet"
	case containsAny(ua, "mobi", "android", "iphone"):
		return "mobile"
	default:
		return "desktop"
	}
}

// browser checks the most specific names first: nearly every browser also
// claims to be Chrome and Safari.
func browser(ua string) string {
	switch {
	case containsAny(ua, "edg/", "edga/", "edgios/"):
		return "edge"
	case containsAny(ua, "opr/", "opera"):
		return "opera"
	case strings.Contains(ua, "samsungbrowser"):
		return "samsung"
	case containsAny(ua, "firefox", "fxios"):
		return "firefox"
	case containsAny(ua, "chrome", "crios"):
		return "chrome"
	case strings.Contains(ua, "safari"):
		return "safari"
	default:
		return "other"
	}
}

// os checks iOS before macOS because iPhones say "like Mac OS X", and
// Android before Linux because Android says both.
func os(ua string) string {
	switch {
	case strings.Contains(ua, "windows"):
		return "windows"
	case containsAny(ua, "iphone", "ipad", "ipod"):
		return "ios"
	case containsAny(ua, "mac os", "macos", "macintosh"):
		return "macos"
	case strings.Contains(ua, "android"):
		return "android"
	case strings.Contains(ua, "cros"):
		return "chromeos"
	case strings.Contains(ua, "linux"):
		return "linux"
	default:
		return "other"
	}
}

func containsAny(s string, substrs ...string) bool {
	for _, sub := range substrs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
