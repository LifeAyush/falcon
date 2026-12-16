// Package e2e builds the falcon binary and tests it over real connections.
package e2e

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	// Not used here. Importing them makes go test rerun these tests when
	// falcon's code changes instead of reporting a cached pass.
	_ "github.com/LifeAyush/falcon/apiserver"
	_ "github.com/LifeAyush/falcon/pkg/proxy"
)

var bin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "falcon-e2e")
	if err != nil {
		log.Fatal(err)
	}
	bin = filepath.Join(dir, "falcon")
	build := exec.Command("go", "build", "-o", bin, "..")
	if out, err := build.CombinedOutput(); err != nil {
		log.Fatalf("build: %v\n%s", err, out)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

var client = &http.Client{Timeout: 5 * time.Second}

type falcon struct {
	cmd        *exec.Cmd
	proxy, api string // host:port
}

// freeAddr returns a local address that was free a moment ago.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func port(addr string) string { return addr[strings.LastIndex(addr, ":")+1:] }

// start runs falcon with the given config; core holds extra [core] lines.
func start(t *testing.T, core, rest string) *falcon {
	t.Helper()
	f := &falcon{proxy: freeAddr(t), api: freeAddr(t)}
	cfg := filepath.Join(t.TempDir(), "falcon.toml")
	body := fmt.Sprintf("[core]\nlisten = %s\napiport = %s\n%s\n%s", port(f.proxy), port(f.api), core, rest)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	f.cmd = exec.Command(bin, "-config="+cfg)
	f.cmd.Stdout, f.cmd.Stderr = &out, &out
	if err := f.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		f.cmd.Process.Kill()
		f.cmd.Wait()
		if t.Failed() {
			t.Logf("falcon output:\n%s", out.String())
		}
	})
	for _, addr := range []string{f.proxy, f.api} {
		eventually(t, "falcon listening on "+addr, func() bool {
			c, err := net.Dial("tcp", addr)
			if err == nil {
				c.Close()
			}
			return err == nil
		})
	}
	return f
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for: %s", what)
}

// backend serves h on addr, answering 200 on /health.
func backend(t *testing.T, addr string, h http.HandlerFunc) *http.Server {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/", h)
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return srv
}

func say(s string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, s) }
}

// route sends every path to the backends, named b0, b1 and so on.
func route(balancer int, addrs ...string) string {
	s := fmt.Sprintf("[[proxy.routes]]\nendpoint = \"/\"\nmatch = 1\nbalancer = %d\n", balancer)
	for i, a := range addrs {
		s += fmt.Sprintf("[[proxy.routes.backends]]\nurl = \"http://%s\"\nvarName = \"b%d\"\nweight = %d\nhealthPath = \"/health\"\n", a, i, i+1)
	}
	return s
}

// get returns the status and body, or 0 and the error text.
func get(addr string) (int, string) {
	resp, err := client.Get("http://" + addr + "/")
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// tally sends n requests from 10 clients and counts the replies.
func tally(addr string, n int) map[string]int {
	counts := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for g := 0; g < 10; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < n/10; i++ {
				code, body := get(addr)
				mu.Lock()
				counts[fmt.Sprintf("%d %s", code, body)]++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return counts
}

func TestFailoverAndRecovery(t *testing.T) {
	for i, name := range []string{"round-robin", "random", "weighted"} {
		t.Run(name, func(t *testing.T) {
			addrA, addrB := freeAddr(t), freeAddr(t)
			backend(t, addrA, say("a"))
			// b is down when falcon starts and must get no traffic at all.
			f := start(t, "healthIntervalMs = 100\nhealthTimeoutMs = 1000", route(i, addrA, addrB))
			if got := tally(f.proxy, 200); got["200 a"] != 200 {
				t.Fatalf("with b down at startup got %v, want only a", got)
			}

			b := backend(t, addrB, say("b"))
			eventually(t, "b back in rotation", func() bool { _, body := get(f.proxy); return body == "b" })

			b.Close()
			eventually(t, "b marked down", func() bool { return tally(f.proxy, 20)["200 a"] == 20 })
			if got := tally(f.proxy, 200); got["200 a"] != 200 {
				t.Fatalf("after b went down got %v, want only a", got)
			}
		})
	}
}

func TestWeightedShare(t *testing.T) {
	a, b := freeAddr(t), freeAddr(t)
	backend(t, a, say("a"))
	backend(t, b, say("b"))
	f := start(t, "", route(2, a, b)) // weights 1 and 2
	if got := tally(f.proxy, 300); got["200 a"] != 100 || got["200 b"] != 200 {
		t.Fatalf("got %v, want a=100 b=200", got)
	}
}

func TestBackendSwapWithoutRestart(t *testing.T) {
	a, b := freeAddr(t), freeAddr(t)
	backend(t, a, say("a"))
	backend(t, b, say("b"))
	f := start(t, "", route(0, a))
	if _, body := get(f.proxy); body != "a" {
		t.Fatalf("before the swap got %q, want a", body)
	}
	resp, err := client.Post("http://"+f.api+"/apiStatus/backendChange", "application/json",
		strings.NewReader(fmt.Sprintf(`{"varName":"b0","url":"http://%s"}`, b)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("swap status %d", resp.StatusCode)
	}
	if _, body := get(f.proxy); body != "b" {
		t.Fatalf("after the swap got %q, want b", body)
	}
}

func TestRateLimit(t *testing.T) {
	a := freeAddr(t)
	backend(t, a, say("a"))
	const window = 2 * time.Second
	f := start(t, "", fmt.Sprintf("[limitReq]\nenable = true\ninterval = %d\nfrequency = 3\n", window.Milliseconds())+route(0, a))
	// The first request opens the window.
	for i := 1; i <= 4; i++ {
		want := http.StatusOK
		if i == 4 {
			want = http.StatusTooManyRequests
		}
		if code, _ := get(f.proxy); code != want {
			t.Fatalf("request %d: status %d, want %d", i, code, want)
		}
	}
	eventually(t, "the limit to reset", func() bool { code, _ := get(f.proxy); return code == http.StatusOK })
}

func TestShutdownFinishesOpenRequests(t *testing.T) {
	a := freeAddr(t)
	arrived := make(chan struct{})
	release := make(chan struct{})
	backend(t, a, func(w http.ResponseWriter, r *http.Request) {
		close(arrived)
		<-release
		io.WriteString(w, "done")
	})
	f := start(t, "", route(0, a))

	reply := make(chan string, 1)
	go func() {
		code, body := get(f.proxy)
		reply <- fmt.Sprintf("%d %s", code, body)
	}()
	<-arrived
	if err := f.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	eventually(t, "falcon to refuse new connections", func() bool {
		c, err := net.Dial("tcp", f.proxy)
		if err == nil {
			c.Close()
		}
		return err != nil
	})
	close(release)
	if got := <-reply; got != "200 done" {
		t.Fatalf("open request got %q, want it to finish", got)
	}
	if err := f.cmd.Wait(); err != nil {
		t.Fatalf("exit: %v", err)
	}
}

// Protocol upgrades, which WebSocket relies on, are passed through.
func TestUpgradePassesThrough(t *testing.T) {
	a := freeAddr(t)
	backend(t, a, func(w http.ResponseWriter, r *http.Request) {
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n", r.Header.Get("Upgrade"))
		line, _ := rw.ReadString('\n')
		io.WriteString(c, "echo "+line)
	})
	f := start(t, "", route(0, a))

	c, err := net.Dial("tcp", f.proxy)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, "GET / HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: test\r\n\r\n")
	r := bufio.NewReader(c)
	resp, err := http.ReadResponse(r, nil)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("response %v, error %v, want 101", resp, err)
	}
	io.WriteString(c, "hi\n")
	if got, err := r.ReadString('\n'); got != "echo hi\n" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestBadConfigStopsStartup(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "falcon.toml")
	if err := os.WriteFile(cfg, []byte(route(0, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "-config="+cfg).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "invalid backend url") {
		t.Fatalf("error %v, output %q; want a failed start naming the bad url", err, out)
	}
}
