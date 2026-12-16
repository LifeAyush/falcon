package parsing

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const okBackend = "[[proxy.routes.backends]]\nurl = \"http://127.0.0.1:3001\"\n"

func load(t *testing.T, toml string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	c := new(Config)
	if err := decodeFile(path, c); err != nil {
		return nil, err
	}
	return c, c.Validate()
}

func route(body string) string { return "[[proxy.routes]]\n" + body + "\n" }

func TestDefaults(t *testing.T) {
	c, err := load(t, route(`endpoint = "/"`)+okBackend)
	if err != nil {
		t.Fatal(err)
	}
	if c.Core.ApiHost != "127.0.0.1" {
		t.Errorf("management API host = %q, must default to loopback", c.Core.ApiHost)
	}
	if c.Core.ReadHeaderTimeout == 0 || c.Core.IdleTimeout == 0 || c.Core.ResponseHeaderTimeout == 0 {
		t.Errorf("timeouts must have defaults: %+v", c.Core)
	}
	if c.Core.ReadTimeout != 0 || c.Core.WriteTimeout != 0 {
		t.Errorf("whole-body timeouts must stay off by default: %+v", c.Core)
	}
}

func TestBadConfigIsRejected(t *testing.T) {
	good := route(`endpoint = "/"`) + okBackend
	cases := []struct{ name, toml, want string }{
		{"no routes", "[core]\nlisten = 8000\n", "at least one route"},
		{"unknown setting", "[core]\nlisen = 8000\n" + good, "core.lisen"},
		{"same port twice", "[core]\nlisten = 9900\n" + good, "both 9900"},
		{"port out of range", "[core]\nlisten = 70000\n" + good, "not a valid port"},
		{"negative timeout", "[core]\nreadTimeout = -1\n" + good, "core.readTimeout"},
		{"limiter without numbers", "[limitReq]\nenable = true\n" + good, "limitReq"},
		{"bad match", route("endpoint = \"/\"\nmatch = 9") + okBackend, "match 9"},
		{"bad balancer", route("endpoint = \"/\"\nbalancer = 9") + okBackend, "balancer 9"},
		{"empty endpoint", route(`match = 1`) + okBackend, "endpoint is empty"},
		{"endpoint without slash", route(`endpoint = "api"`) + okBackend, "must start with /"},
		{"no backends", route(`endpoint = "/"`), "no backends"},
		{"url without scheme", route(`endpoint = "/"`) + "[[proxy.routes.backends]]\nurl = \"localhost:3001\"\n", "invalid backend url"},
		{"healthPath without slash", good + "healthPath = \"health\"\n", "healthPath"},
		{"duplicate varName", good + "varName = \"a\"\n" + okBackend + "varName = \"a\"\n", "more than one backend"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := load(t, c.toml)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got error %v, want one containing %q", err, c.want)
			}
		})
	}
}

// The config files shipped in the repo must load.
func TestShippedConfigsAreValid(t *testing.T) {
	for _, p := range []string{"bin/config/config.toml", "demo/config.toml", "bench/falcon.toml"} {
		c := new(Config)
		if err := decodeFile(filepath.Join("..", "..", p), c); err != nil {
			t.Errorf("%s: %v", p, err)
		} else if err := c.Validate(); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}
