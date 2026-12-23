package policy

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"homelab-agent/internal/safeops"
)

func TestRescuePageFollowsBrowserLanguage(t *testing.T) {
	type page struct {
		Alive, Error bool
		Change       safeops.Pending
		Ctl          View
	}
	han := regexp.MustCompile(`\p{Han}`)
	for _, tc := range []struct {
		accept  string
		english bool
	}{{"", false}, {"zh-CN,zh;q=0.9,en;q=0.8", false}, {"zh-TW", false}, {"*", false}, {"en-US,en;q=0.9,zh;q=0.5", true}, {"de", true},
		{"en;q=0, zh-CN;q=1", false}, {"zh-CN;q=0.2, en;q=1", true}, {"en;q=0.5, *;q=0.1", true}, {"*, en;q=0.5", false}, {"zh;q=0, *", true}, {"en;q=x", true}, {"fr ; q=0.3 , zh-TW ; q=0.8", false}, {"fr, zh;q=0.8, en;q=0", false}, {"zh-Hans, en;q=0.8, zh;q=0", false}, {"en-GB, zh;q=0.8, en;q=0", true}} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Language", tc.accept)
		if got := prefersEnglish(r); got != tc.english {
			t.Fatalf("%q english = %v", tc.accept, got)
		}
	}
	for _, change := range []safeops.Pending{{}, {ID: "a", Name: "sqm"}, {ID: "a", Name: "sqm", Ready: true}, {ID: "a", Manual: true}, {ID: "a", Name: "sqm", Restoring: true}} {
		for _, broken := range []bool{false, true} {
			for _, ctl := range []View{{}, {Limits: 2, Note: UnsavedLift}, {Unknown: true}} {
				var en, zh strings.Builder
				data := page{Error: broken, Change: change, Ctl: ctl}
				if err := rescuePages[true].Execute(&en, data); err != nil {
					t.Fatal(err)
				}
				if err := rescuePages[false].Execute(&zh, data); err != nil {
					t.Fatal(err)
				}
				if han.MatchString(en.String()) || !strings.Contains(en.String(), `lang="en"`) {
					t.Fatalf("Chinese left on the English page:\n%s", en.String())
				}
				if !strings.Contains(zh.String(), "HomeLab 恢复") {
					t.Fatal("Chinese page changed")
				}
			}
		}
	}
	for zh, en := range rescueNotes {
		if !han.MatchString(zh) || han.MatchString(en) {
			t.Fatalf("bad note %q: %q", zh, en)
		}
	}
}
