package nginx

import (
	"strings"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/utils/nginx/components"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/parser"
)

func parseLocation(t *testing.T, content string) (*components.Config, *components.Location) {
	t.Helper()
	config, err := parser.NewStringParser(content).Parse()
	if err != nil {
		t.Fatal(err)
	}
	return config, config.Directives[0].(*components.Location)
}

func TestSubFilterQuotes(t *testing.T) {
	tests := []struct {
		name, replace, param, read string
	}{
		{"no quotes", `http://a.com`, `"http://a.com"`, `http://a.com`},
		{"quotes", `<a href="/a">`, `"<a href=\"/a\">"`, `<a href="/a">`},
		{"quote at the end", `href="/a"`, `"href=\"/a\""`, `href="/a"`},
		{"escaped quotes", `href=\"/a\"`, `"href=\"/a\""`, `href="/a"`},
		{"single quotes", `href='/a'`, `"href='/a'"`, `href='/a'`},
		{"backslash", `a\nb\.c`, `"a\nb\.c"`, `a\nb\.c`},
		{"empty", ``, `""`, ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, location := parseLocation(t, "location / {\n}\n")
			replaces := map[string]string{"old": tt.replace}
			// the panel writes the values it has read before on every change
			for range 2 {
				location.AddSubFilter(replaces)
				content := DumpConfig(config, IndentedStyle)
				if want := `sub_filter "old" ` + tt.param + ";"; !strings.Contains(content, want) {
					t.Fatalf("expected %s in:\n%s", want, content)
				}
				config, location = parseLocation(t, content)
				replaces = location.Replaces
				if got := replaces["old"]; got != tt.read {
					t.Fatalf("expected to read %s, got %s", tt.read, got)
				}
			}
		})
	}
}

func TestSubFilterSingleQuotedConfig(t *testing.T) {
	_, location := parseLocation(t, `location / {
    sub_filter 'href="/a"' 'href="/b"';
}`)
	if got := location.Replaces[`href="/a"`]; got != `href="/b"` {
		t.Fatalf("expected to read the value without the single quotes, got %q", location.Replaces)
	}
}
