// Package dbtest gives tests a real, throwaway PostgreSQL: one instance per
// test binary under the temp dir, started by the first Pool call, and one
// freshly migrated database per test. Import it only from _test.go files so
// it never reaches the server binary.
package dbtest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5/pgxpool"

	dbfs "project/db"
	"project/internal/platform/database"
)

const (
	runPrefix  = "dbtest-"
	templateDB = "migrated"
	version    = embeddedpostgres.V18
)

var (
	inMain    bool
	startOnce sync.Once
	startErr  error
	clones    atomic.Int64

	// Set by start, released by stop
	root    string
	runLock *os.File
	pgCtl   string
	port    uint32
	running bool
	admin   *pgxpool.Pool
)

// Main is the whole body of a package's TestMain: it runs the tests, then
// stops PostgreSQL if a test started it and deletes its files.
func Main(m *testing.M) {
	inMain = true
	code := m.Run()
	if err := stop(); err != nil {
		fmt.Fprintln(os.Stderr, "dbtest:", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// Pool returns a pool on a new database cloned from the migrated template, so
// every test starts from exactly the migrations' state, seed rows included.
func Pool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	if !inMain {
		t.Fatal("dbtest: call dbtest.Main from TestMain")
	}
	startOnce.Do(func() { startErr = start() })
	if startErr != nil {
		t.Fatalf("dbtest: %v", startErr)
	}
	name := fmt.Sprintf("test_%d", clones.Add(1))
	if _, err := admin.Exec(t.Context(), "CREATE DATABASE "+name+" TEMPLATE "+templateDB); err != nil {
		t.Fatalf("dbtest: creating database: %v", err)
	}
	pool, err := pgxpool.New(context.Background(), connURL(port, name))
	if err != nil {
		t.Fatalf("dbtest: connecting: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// A partial start leaves state behind for stop to clean up
func start() error {
	binaries, snapshot, err := cachePaths()
	if err != nil {
		return err
	}
	pgCtl = filepath.Join(binaries, "bin", "pg_ctl")
	sweepOrphans()

	if root, err = os.MkdirTemp("", runPrefix); err != nil {
		return err
	}
	if runLock, err = lock(root); err != nil {
		return err
	}
	data := filepath.Join(root, "data")
	if err := copySnapshot(binaries, snapshot, data); err != nil {
		return err
	}
	if port, err = freePort(); err != nil {
		return err
	}

	// The data is thrown away, so durability only costs time. TCP only: a
	// socket path under a long temp dir can exceed the OS limit.
	opts := fmt.Sprintf("-p %d -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c unix_socket_directories=''", port)
	logFile := filepath.Join(root, "postgres.log")
	if out, err := exec.Command(pgCtl, "start", "-w", "-D", data, "-l", logFile, "-o", opts).CombinedOutput(); err != nil {
		serverLog, _ := os.ReadFile(logFile)
		return fmt.Errorf("starting postgres: %w\n%s%s", err, out, serverLog)
	}
	running = true

	admin, err = pgxpool.New(context.Background(), connURL(port, "postgres"))
	return err
}

func stop() error {
	if admin != nil {
		admin.Close()
	}
	var err error
	if running {
		if out, stopErr := exec.Command(pgCtl, "stop", "-m", "immediate", "-w", "-D", filepath.Join(root, "data")).CombinedOutput(); stopErr != nil {
			err = fmt.Errorf("stopping postgres: %w\n%s", stopErr, out)
		}
	}
	if runLock != nil {
		runLock.Close()
	}
	if root != "" {
		if rmErr := os.RemoveAll(root); rmErr != nil && err == nil {
			err = rmErr
		}
	}
	return err
}

// Binaries and snapshots sit next to the library's download cache. The
// snapshot is keyed by the migrations' content, so changing one rebuilds it.
func cachePaths() (binaries, snapshot string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	binaries = filepath.Join(home, ".embedded-postgres-go", "dbtest-"+runtime.GOOS+"-"+runtime.GOARCH+"-"+string(version))

	h := sha256.New()
	err = fs.WalkDir(dbfs.Migrations, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := fs.ReadFile(dbfs.Migrations, path)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s %d\n", path, len(content))
		h.Write(content)
		return nil
	})
	return binaries, fmt.Sprintf("%s-data-%x", binaries, h.Sum(nil)[:6]), err
}

// Copies hold the cache lock shared and builds hold it exclusive, so a build
// never deletes a snapshot another run is copying.
func copySnapshot(binaries, snapshot, dst string) error {
	if err := os.MkdirAll(filepath.Dir(binaries), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(binaries+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH); err != nil {
		return err
	}
	if !exists(snapshot) {
		// Upgrading drops the shared lock first, so two upgrading runs cannot
		// deadlock, and the winner may already have built it
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
			return err
		}
		if !exists(snapshot) {
			if err := buildSnapshot(binaries, snapshot); err != nil {
				return err
			}
		}
	}

	if err := os.CopyFS(dst, os.DirFS(snapshot)); err != nil {
		return err
	}
	// CopyFS drops initdb's 0700, and postgres refuses a world-readable data dir
	return os.Chmod(dst, 0o700)
}

// Runs on the first run and whenever migrations change, under the exclusive
// lock. The library downloads and extracts the binaries when needed and runs
// initdb; it leaks one small log file into os.TempDir per build.
func buildSnapshot(binaries, snapshot string) error {
	cache := filepath.Dir(binaries)
	// No build runs concurrently, so these are leftovers: builds that died
	// midway, and snapshots of older migrations
	builds, _ := filepath.Glob(filepath.Join(cache, "dbtest-build-*"))
	snapshots, _ := filepath.Glob(binaries + "-data-*")
	for _, path := range append(builds, snapshots...) {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	// The library extracts file by file and skips extraction once bin/pg_ctl exists
	ready := filepath.Join(binaries, ".ready")
	if !exists(ready) {
		if err := os.RemoveAll(binaries); err != nil {
			return err
		}
	}

	build, err := os.MkdirTemp(cache, "dbtest-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(build)
	buildPort, err := freePort()
	if err != nil {
		return err
	}

	// Durable settings here: the snapshot outlives this process
	var logs bytes.Buffer
	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(version).
		Port(buildPort).
		Database(templateDB).
		RuntimePath(filepath.Join(build, "pg")).
		DataPath(filepath.Join(build, "data")).
		BinariesPath(binaries).
		Logger(&logs))
	if err := pg.Start(); err != nil {
		return fmt.Errorf("building snapshot: %w\n%s", err, logs.String())
	}
	if err := os.WriteFile(ready, nil, 0o600); err != nil {
		pg.Stop()
		return err
	}

	migrateErr := migrate(buildPort)
	if err := pg.Stop(); err != nil {
		return fmt.Errorf("building snapshot: stopping postgres: %w\n%s", err, logs.String())
	}
	if migrateErr != nil {
		return migrateErr
	}
	return os.Rename(filepath.Join(build, "data"), snapshot)
}

func migrate(port uint32) error {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, connURL(port, templateDB))
	if err != nil {
		return err
	}
	defer pool.Close()

	migrations, err := fs.Sub(dbfs.Migrations, "migrations")
	if err != nil {
		return err
	}
	return database.Migrate(ctx, pool, migrations)
}

func connURL(port uint32, name string) string {
	return fmt.Sprintf("postgres://postgres:postgres@localhost:%d/%s", port, name)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func freePort() (uint32, error) {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return uint32(l.Addr().(*net.TCPAddr).Port), nil
}

// Held for the life of the process; the kernel drops it when the process dies.
// Published under its final name only once locked, so a sweep never mistakes
// a run that is still starting for a dead one.
func lock(root string) (*os.File, error) {
	tmp := filepath.Join(root, "lock.tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	if err := os.Rename(tmp, filepath.Join(root, "lock")); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// A test binary killed mid-run (go test -timeout, SIGKILL) never stops its
// postgres, and pg_ctl detaches it, so it outlives the binary. A lock we can
// take belongs to such a dead run: stop its server and delete its files.
func sweepOrphans() {
	locks, _ := filepath.Glob(filepath.Join(os.TempDir(), runPrefix+"*", "lock"))
	for _, path := range locks {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			dir := filepath.Dir(path)
			_ = exec.Command(pgCtl, "stop", "-m", "immediate", "-D", filepath.Join(dir, "data")).Run()
			_ = os.RemoveAll(dir)
		}
		f.Close()
	}
}
