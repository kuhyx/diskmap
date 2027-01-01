package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kuhyx/diskmap/pc"
)

func TestPC(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, _ := newServer(t)
	hdr := map[string]string{"X-Token": tok}
	if res := do(s, "GET", "/api/pc/live", "", nil); res.Code != http.StatusForbidden {
		t.Errorf("no token: %d", res.Code)
	}
	var out struct {
		Now   pc.Sample
		Facts pc.Facts
	}
	res := do(s, "GET", "/api/pc/live?procs=1", "", hdr)
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil || len(out.Now.Procs) == 0 || out.Facts.Cores == 0 {
		t.Errorf("live: %v %+v", err, out.Facts)
	}
	for url, want := range map[string]int{
		"/api/pc/history?from=1000&to=5000&points=10": 200,
		"/api/pc/history?from=5000&to=1000":           400,
		"/api/pc/history?from=0&to=99999999999":       400,
	} {
		if res := do(s, "GET", url, "", hdr); res.Code != want {
			t.Errorf("%s: %d %s", url, res.Code, res.Body)
		}
	}
	if res := do(s, "GET", "/pc.html", "", nil); !strings.Contains(res.Body.String(), tok) {
		t.Error("no token in pc.html")
	}
}
