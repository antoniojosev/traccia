package useragent

import (
	"testing"

	"github.com/antoniojosev/traccia/internal/domain"
)

func TestParse(t *testing.T) {
	cases := map[string]domain.DeviceInfo{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36":                                              {DeviceType: "desktop", Browser: "chrome", OS: "windows"},
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 Edg/140.0.0.0":                                {DeviceType: "desktop", Browser: "edge", OS: "windows"},
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15":                                        {DeviceType: "desktop", Browser: "safari", OS: "macos"},
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1":                      {DeviceType: "mobile", Browser: "safari", OS: "ios"},
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/140.0 Mobile/15E148 Safari/604.1":                       {DeviceType: "mobile", Browser: "chrome", OS: "ios"},
		"Mozilla/5.0 (Linux; Android 14; CUBOT P80) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Mobile Safari/537.36":                                      {DeviceType: "mobile", Browser: "chrome", OS: "android"},
		"Mozilla/5.0 (Linux; Android 14; SM-X200) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/28.0 Chrome/130.0.0.0 Safari/537.36":                           {DeviceType: "tablet", Browser: "samsung", OS: "android"},
		"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0":                                                                                       {DeviceType: "desktop", Browser: "firefox", OS: "linux"},
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/140.0.0.0 Safari/537.36":                                                {DeviceType: "bot", Browser: "chrome", OS: "linux"},
		"Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537.36 (compatible; Googlebot/2.1; +http://x)": {DeviceType: "bot", Browser: "chrome", OS: "android"},
		"curl/8.5.0": {DeviceType: "bot", Browser: "other", OS: "other"},
		"":           {DeviceType: "unknown", Browser: "unknown", OS: "unknown"},
	}
	for ua, want := range cases {
		if got := NewHeuristicParser().Parse(ua); got != want {
			t.Errorf("%s\n got %+v\nwant %+v", ua, got, want)
		}
	}
}
