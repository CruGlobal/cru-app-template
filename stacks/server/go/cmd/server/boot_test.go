package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"__CRU_GO_MODULE__/internal/notify"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/testkit"
)

// TestBootThenRequest is the boot test: build the real binary, then run it
// as separate processes against an empty database, the way a deploy does:
// `server migrate`, then `server` (serve). It catches what handler tests
// cannot: wiring, settings, embedded files, startup order and shutdown. The
// health route answers a stranger, and SIGTERM ends the process cleanly.
// What a page answers a stranger depends on the sign-in gate, so
// gate_iap_test.go (Cloud Run) and gate_open_test.go (ECS) boot it again
// for that.
func TestBootThenRequest(t *testing.T) {
	bin := buildServer(t)
	d := testkit.NewEmptyDB(t)
	if out := runMigrate(t, bin, productionEnv(d)...); !strings.Contains(out, `"msg":"migrate done","applied":2`) {
		t.Fatalf("the first migrate must apply both migrations:\n%s", out)
	}
	if out := runMigrate(t, bin, productionEnv(d)...); !strings.Contains(out, `"msg":"migrate done","applied":0`) {
		t.Fatalf("a second migrate must apply nothing:\n%s", out)
	}
	p := boot(t, bin, productionEnv(d)...)
	logs := p.stop(t)
	for _, want := range []string{`"msg":"listening"`, `"env":"production"`, `"msg":"shutting down"`} {
		if !strings.Contains(logs, want) {
			t.Errorf("the logs lack %s:\n%s", want, logs)
		}
	}
}

// TestServeNeverMigrates: the web server starts on an empty database and
// leaves it empty. Migrations run only through `server migrate`.
func TestServeNeverMigrates(t *testing.T) {
	bin := buildServer(t)
	d := testkit.NewEmptyDB(t)
	p := boot(t, bin, productionEnv(d)...)
	p.stop(t)
	var tables int
	if err := d.Pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_tables WHERE schemaname = 'public'").Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Fatalf("serve created %d tables; only `server migrate` may", tables)
	}
}

// TestBootWorker: `server worker` takes a job the web side queued and runs
// it, answers /up while it does, and stops cleanly on SIGTERM.
func TestBootWorker(t *testing.T) {
	bin := buildServer(t)
	d := testkit.NewEmptyDB(t)
	runMigrate(t, bin, productionEnv(d)...)
	p := bootRole(t, bin, "worker", productionEnv(d)...)
	// What the web side does: finish a task, which queues the job.
	svc := tasks.New(d.Pool, notify.Log{Logger: testkit.Logger()})
	task, err := svc.Create(t.Context(), "Boot the worker")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Complete(t.Context(), task.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		var done int
		if err := d.Pool.QueryRow(t.Context(), "SELECT count(*) FROM jobs WHERE status = 'done'").Scan(&done); err != nil {
			t.Fatal(err)
		}
		if done == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the worker did not finish the job in time\n%s", p.logs.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	logs := p.stop(t)
	for _, want := range []string{`"msg":"worker started"`, `"msg":"task completed"`, `"title":"Boot the worker"`, `"msg":"worker stopped"`} {
		if !strings.Contains(logs, want) {
			t.Errorf("the logs lack %s:\n%s", want, logs)
		}
	}
}

// TestBootFailsWithoutTheDatabase: a database that does not answer stops
// the start, before the port opens.
func TestBootFailsWithoutTheDatabase(t *testing.T) {
	bin := buildServer(t)
	cmd := exec.CommandContext(t.Context(), bin)
	cmd.Env = append([]string{
		"APP_ENV=production",
		"DATABASE_URL=postgres://nobody@127.0.0.1:1/nothing?connect_timeout=2",
		"SESSION_SECRET=boot-test-secret-boot-test-secret-0000",
		"PORT=" + freePort(t),
	}, gateEnv()...)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "server serve: db: ping:") {
		t.Fatalf("want a failed start that names the ping, got %v:\n%s", err, out)
	}
}

// buildServer builds the binary into a temporary folder.
func buildServer(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "server")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

// runMigrate runs `server migrate` with exactly the environment given,
// requires a clean exit and returns its output.
func runMigrate(t *testing.T, bin string, env ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, "migrate")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("server migrate: %v\n%s", err, out)
	}
	return string(out)
}

// productionEnv is what the platform gives the container (the image sets
// APP_ENV itself), on the test database d, plus the runtime's sign-in
// settings (gateEnv, in gate_iap_test.go or gate_open_test.go).
func productionEnv(d *testkit.DB) []string {
	return append([]string{
		"APP_ENV=production",
		"DATABASE_URL=" + d.URL,
		"SESSION_SECRET=boot-test-secret-boot-test-secret-0000",
	}, gateEnv()...)
}

// proc is one running server process.
type proc struct {
	cmd    *exec.Cmd
	base   string
	logs   *syncBuffer
	exited chan error
	done   bool
}

// boot starts the server (serve, the default role) with exactly the
// environment given (plus PORT), and waits until /up answers 200 with no
// sign-in.
func boot(t *testing.T, bin string, env ...string) *proc {
	t.Helper()
	return bootRole(t, bin, "", env...)
}

// bootRole is boot for one role ("" is no argument, which serves).
func bootRole(t *testing.T, bin, role string, env ...string) *proc {
	t.Helper()
	port := freePort(t)
	p := &proc{base: "http://127.0.0.1:" + port, logs: &syncBuffer{}, exited: make(chan error, 1)}
	var args []string
	if role != "" {
		args = []string{role}
	}
	p.cmd = exec.CommandContext(t.Context(), bin, args...)
	p.cmd.Env = append(env, "PORT="+port)
	p.cmd.Stdout, p.cmd.Stderr = p.logs, p.logs
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { p.exited <- p.cmd.Wait() }()
	t.Cleanup(func() {
		if !p.done {
			_ = p.cmd.Process.Kill()
			if err := <-p.exited; err != nil {
				t.Logf("the server was killed: %v", err)
			}
		}
	})

	deadline := time.Now().Add(20 * time.Second)
	for {
		status, body, err := httpGet(t.Context(), p.base+"/up")
		if err == nil && status == http.StatusOK {
			if body != `{"status":"ok"}` {
				t.Fatalf("/up body: %s", body)
			}
			return p
		}
		select {
		case err := <-p.exited:
			p.done = true
			t.Fatalf("the server exited before it answered: %v\n%s", err, p.logs.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server did not answer /up in time (last: %d %v)\n%s", status, err, p.logs.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// stop sends SIGTERM, requires a clean exit and returns the logs.
func (p *proc) stop(t *testing.T) string {
	t.Helper()
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-p.exited:
		p.done = true
		if err != nil {
			t.Fatalf("the process did not exit cleanly on SIGTERM: %v\n%s", err, p.logs.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("the process did not exit within 15s of SIGTERM\n%s", p.logs.String())
	}
	return p.logs.String()
}

// syncBuffer is a bytes.Buffer the process writes while the test reads.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// freePort asks the kernel for a free TCP port and gives it back.
func freePort(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address is %T", ln.Addr())
	}
	return strconv.Itoa(addr.Port)
}

func httpGet(ctx context.Context, url string) (int, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "", errors.Join(errors.New("read body"), err)
	}
	return resp.StatusCode, string(body), nil
}
