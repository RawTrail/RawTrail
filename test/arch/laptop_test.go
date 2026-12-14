// laptop_test holds the laptop install (issue #1435) to what it promises a person running RawTrail on their own Mac: a stack nothing
// else on the network can reach, sized for a laptop, and an installer that pins the agent to the server it made and never repoints
// or removes an agent that reports somewhere else. The compose checks read the shipped profile; the installer checks run the real
// script against stubbed system tools, with its system paths under a scratch directory.
package arch_test

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

const (
	laptopCompose   = "../../docker-compose.laptop.yml"
	laptopInstaller = "../../scripts/laptop/rawtrail-laptop"
	laptopURL       = "https://localhost:8443"
	// setupLink is the one-time admin setup link the stub server prints in its log, in the server's banner format.
	setupLink = laptopURL + "/admin/break-glass/setup?token=Zm9vYmFy_setup-token"
)

type laptopDoc struct {
	Services map[string]laptopService `json:"services"`
}

type laptopService struct {
	Ports       []string          `json:"ports"`
	Environment map[string]string `json:"environment"`
	MemLimit    string            `json:"mem_limit"`
	Volumes     []string          `json:"volumes"`
	Command     []string          `json:"command"`
	Labels      map[string]string `json:"labels"`
}

func readLaptopCompose(t *testing.T) laptopDoc {
	t.Helper()
	raw, err := os.ReadFile(laptopCompose)
	require.NoError(t, err)
	var doc laptopDoc
	require.NoError(t, yaml.Unmarshal(raw, &doc))
	require.Contains(t, doc.Services, "server")
	require.Contains(t, doc.Services, "clickhouse")
	return doc
}

// spec:release-packaging/the-laptop-stack-is-reachable-from-its-own-mac-only/only-the-server-is-published-on-the-loopback-interface
func TestLaptopStackPublishesOnlyTheServerOnLoopback(t *testing.T) {
	t.Parallel()
	for name, svc := range readLaptopCompose(t).Services {
		if name != "server" {
			assert.Empty(t, svc.Ports, "%s publishes a host port", name)
			continue
		}
		require.Len(t, svc.Ports, 1)
		assert.True(t, strings.HasPrefix(svc.Ports[0], "127.0.0.1:"), "the server is published as %q, not on 127.0.0.1", svc.Ports[0])
	}
}

// spec:release-packaging/the-laptop-stack-is-reachable-from-its-own-mac-only/the-laptop-server-exports-no-telemetry
func TestLaptopServerExportsNoTelemetryAndServesItsOwnTLS(t *testing.T) {
	t.Parallel()
	env := readLaptopCompose(t).Services["server"].Environment
	assert.NotContains(t, env, "OTEL_EXPORTER_OTLP_ENDPOINT")
	assert.NotEmpty(t, env["EDR_TLS_CERT_FILE"])
	assert.NotEmpty(t, env["EDR_TLS_KEY_FILE"])
	assert.NotContains(t, env, "EDR_TLS_TERMINATED_BY_PROXY")
}

// spec:release-packaging/the-laptop-stack-is-sized-for-a-laptop/clickhouse-refuses-a-query-before-the-kernel-kills-it
func TestLaptopClickHouseCapsItselfBelowItsContainer(t *testing.T) {
	t.Parallel()
	clickhouse := readLaptopCompose(t).Services["clickhouse"]
	var config struct {
		MaxServerMemoryUsage int64 `xml:"max_server_memory_usage"`
	}
	require.NoError(t, xml.Unmarshal([]byte(laptopClickHouseConfig(t)), &config))
	// At 1 GB a session page's parallel reads on a host with 6 million events went past the cap and the session's summary failed.
	assert.GreaterOrEqual(t, config.MaxServerMemoryUsage, int64(1_500_000_000))
	assert.LessOrEqual(t, config.MaxServerMemoryUsage, int64(1_600_000_000))
	assert.Less(t, config.MaxServerMemoryUsage, megabytes(t, clickhouse.MemLimit),
		"the container limit must sit above ClickHouse's own cap, or the kernel kills it first")
}

// spec:release-packaging/the-laptop-clickhouse-is-sized-for-one-mac-s-inserts/the-config-keeps-clickhouse-s-background-work-small
func TestLaptopClickHouseKeepsItsBackgroundWorkSmall(t *testing.T) {
	t.Parallel()
	var config struct {
		BackgroundPoolSize int    `xml:"background_pool_size"`
		LogLevel           string `xml:"logger>level"`
		TextLog            struct {
			Remove string `xml:"remove,attr"`
		} `xml:"text_log"`
		QueryLog struct {
			Remove string `xml:"remove,attr"`
		} `xml:"query_log"`
	}
	require.NoError(t, xml.Unmarshal([]byte(laptopClickHouseConfig(t)), &config))
	// The server-sized default is 16 threads (64 merges at its concurrency ratio); one Mac inserts about once a second.
	assert.Positive(t, config.BackgroundPoolSize)
	assert.LessOrEqual(t, config.BackgroundPoolSize, 4)
	// The image logs at trace level, every line also kept in system.text_log.
	assert.Contains(t, []string{"warning", "error", "fatal", "none"}, config.LogLevel)
	assert.Equal(t, "1", config.TextLog.Remove, "the text log is kept")
	assert.Equal(t, "1", config.QueryLog.Remove, "the query log is kept")
}

// spec:release-packaging/the-laptop-clickhouse-is-sized-for-one-mac-s-inserts/clickhouse-s-allocator-keeps-one-arena
func TestLaptopClickHouseAllocatorKeepsOneArena(t *testing.T) {
	t.Parallel()
	// Without percpu_arena disabled, jemalloc keeps an arena a core and ignores narenas.
	options := strings.Split(readLaptopCompose(t).Services["clickhouse"].Environment["MALLOC_CONF"], ",")
	assert.Contains(t, options, "percpu_arena:disabled")
	assert.Contains(t, options, "narenas:1")
}

// spec:release-packaging/the-laptop-clickhouse-is-sized-for-one-mac-s-inserts/a-changed-config-recreates-clickhouse
func TestLaptopClickHouseIsRecreatedWhenItsConfigChanges(t *testing.T) {
	t.Parallel()
	// The service is labelled with what the installer passes, so compose recreates the container when the label's value changes.
	assert.Equal(t, "${RAWTRAIL_LAPTOP_CLICKHOUSE_CONFIG:-}",
		readLaptopCompose(t).Services["clickhouse"].Labels["io.rawtrail.laptop.clickhouse-config"])
	r := newLaptopRun(t)
	out, ok := r.run(t, []string{"NO_BANNER=1"}, "install", "--no-agent")
	require.True(t, ok, out)
	// The installer passes the config's digest on every compose call, so a start after the file changed sees a new label.
	digest := sha256.Sum256([]byte(laptopClickHouseConfig(t)))
	assert.Contains(t, r.callLog(t), "clickhouse config="+hex.EncodeToString(digest[:])[:16]+"\n")
}

// laptopClickHouseConfig is the ClickHouse config file the laptop compose profile mounts.
func laptopClickHouseConfig(t *testing.T) string {
	t.Helper()
	for _, v := range readLaptopCompose(t).Services["clickhouse"].Volumes {
		if strings.Contains(v, "/etc/clickhouse-server/config.d/") {
			return readFile(t, filepath.Join("..", "..", strings.SplitN(v, ":", 2)[0]))
		}
	}
	require.FailNow(t, "ClickHouse mounts no config of its own")
	return ""
}

// megabytes reads a compose memory size such as 1280m as bytes.
func megabytes(t *testing.T, size string) int64 {
	t.Helper()
	require.True(t, strings.HasSuffix(size, "m"), "mem_limit %q is not in megabytes", size)
	n, err := strconv.ParseInt(strings.TrimSuffix(size, "m"), 10, 64)
	require.NoError(t, err)
	return n * 1024 * 1024
}

// spec:release-packaging/mysql-s-buffer-pool-is-sized-for-the-session-views/the-laptop-buffer-pool-fits-under-its-container-limit
//
// Under a load of concurrent temporary-table queries, mysqld with a 512 MB pool and the defaults was killed at its 1 GB limit; with
// these three settings it peaked under 600 MB (#1636).
func TestLaptopMySQLBufferPoolFitsUnderItsContainer(t *testing.T) {
	t.Parallel()
	mysql := readLaptopCompose(t).Services["mysql"]
	pool, ok := commandFlag(mysql.Command, "--innodb-buffer-pool-size")
	require.True(t, ok, "MySQL is started without a buffer pool size")
	assert.Equal(t, "256M", pool)
	temptable, ok := commandFlag(mysql.Command, "--temptable-max-ram")
	require.True(t, ok, "in-memory temporary tables are uncapped, and their default cap is the whole container limit")
	assert.Equal(t, "64M", temptable)
	assert.Equal(t, "2", mysql.Environment["MALLOC_ARENA_MAX"], "glibc keeps one malloc arena per core, which fragment")
	assert.GreaterOrEqual(t, megabytes(t, mysql.MemLimit)-256*1024*1024, int64(512*1024*1024),
		"the container limit must leave MySQL room for its own memory above the buffer pool")
}

// commandFlag returns the value of a --name=value entry in a container's command.
func commandFlag(command []string, name string) (string, bool) {
	for _, arg := range command {
		if value, ok := strings.CutPrefix(arg, name+"="); ok {
			return value, true
		}
	}
	return "", false
}

// spec:release-packaging/the-laptop-stack-is-sized-for-a-laptop/events-and-process-graphs-expire-together-after-a-week
func TestLaptopKeepsEventsAndGraphsAWeek(t *testing.T) {
	t.Parallel()
	env := readLaptopCompose(t).Services["server"].Environment
	assert.Equal(t, "7", env["EDR_EVENT_RETENTION_DAYS"])
	assert.Equal(t, "7", env["EDR_RETENTION_DAYS"])
}

// spec:server-configuration/the-deployment-profile-is-a-setting/the-laptop-stack-runs-the-laptop-profile
func TestLaptopStackRunsTheLaptopProfile(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "laptop", readLaptopCompose(t).Services["server"].Environment["EDR_PROFILE"])
}

// laptopRun is one sandbox the installer runs in: stubbed system tools first on PATH, a scratch home for its state, and a scratch
// root for /etc, /var and /Library. Every stub appends its command line to calls.
type laptopRun struct {
	dir, stubs, state, root, calls string
}

// laptopStubs are the system tools the installer calls, each recording how it was called. docker answers info as an engine
// that is running unless NO_ENGINE is set, records the image compose was given, and prints the server's setup banner for compose
// logs unless NO_BANNER is set; spctl rejects a package when NOT_NOTARIZED is set; installer fails when INSTALL_FAILS is set;
// security fails when TRUST_DECLINED is set; sudo runs its command as the test user, and fails its up-front check when SUDO_REFUSED
// is set.
var laptopStubs = map[string]string{
	"uname": `echo Darwin`,
	"docker": `case "$1 $2" in
  "info --format") [ "$3" = "{{.MemTotal}}" ] && echo "${ENGINE_MEMORY:-8000000000}" || echo "Docker Desktop" ;;
  "info ") [ -z "$NO_ENGINE" ] ;;
  "inspect -f") echo 2026-10-31T12:00:00Z ;;
  *)
    [ "$1" != compose ] || echo "image EDR_VERSION=$EDR_VERSION clickhouse config=$RAWTRAIL_LAPTOP_CLICKHOUSE_CONFIG" >> "$CALLS"
    case "$*" in
      *" ps -q "*) echo server-container ;;
      *" logs "*) [ -n "$NO_BANNER" ] || printf '  Email: admin@localhost\n  URL:   ` + setupLink + `\n  TTL:   1h0m0s\n' ;;
    esac ;;
esac`,
	"curl": `for a in "$@"; do
  case "$a" in -sfI) echo "location: https://github.com/RawTrail/RawTrail/releases/tag/v9.9.9"; exit 0 ;; esac
done
out=""; while [ $# -gt 0 ]; do [ "$1" = -o ] && out="$2"; shift; done
[ -z "$out" ] || [ "$out" = /dev/null ] && exit 0
# A dropped download leaves part of the file behind and fails, as curl does.
if [ -n "$DOWNLOAD_FAILS" ]; then echo pa > "$out"; exit 56; fi
echo pkg > "$out"`,
	"sudo":      `[ "$1" = -v ] && exit "${SUDO_REFUSED:-0}"; exec "$@"`,
	"spctl":     `[ -z "$NOT_NOTARIZED" ]`,
	"installer": `[ -z "$INSTALL_FAILS" ]`,
	"launchctl": `:`,
	"open":      `:`,
	"security":  `[ -z "$TRUST_DECLINED" ] || [ "$1" != add-trusted-cert ]`,
	"sleep":     `:`,
}

func newLaptopRun(t *testing.T) laptopRun {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the installer is a bash script")
	}
	dir := t.TempDir()
	run := laptopRun{dir: dir, stubs: filepath.Join(dir, "bin"), state: filepath.Join(dir, "state"), root: filepath.Join(dir, "root"),
		calls: filepath.Join(dir, "calls")}
	require.NoError(t, os.MkdirAll(run.stubs, 0o750))
	for name, body := range laptopStubs {
		script := fmt.Sprintf("#!/bin/bash\necho \"%s $*\" >> %q\n%s\n", name, run.calls, body)
		//nolint:gosec // G306: a stub must be executable.
		require.NoError(t, os.WriteFile(filepath.Join(run.stubs, name), []byte(script), 0o750))
	}
	uninstaller := filepath.Join(run.root, "Library", "Application Support", "io.rawtrail", "uninstall.sh")
	require.NoError(t, os.MkdirAll(filepath.Dir(uninstaller), 0o750))
	// Like the package's own, the stub removes itself when it finishes and stays for a retry when it cannot (UNINSTALL_STUCK).
	stub := fmt.Appendf(nil, "#!/bin/bash\necho \"uninstall.sh\" >> %q\n[ -n \"$UNINSTALL_STUCK\" ] || rm -f \"$0\"\n", run.calls)
	//nolint:gosec // G306: the stub uninstaller must be executable.
	require.NoError(t, os.WriteFile(uninstaller, stub, 0o750))
	return run
}

// run invokes the installer with args, the extra environment, and PATH limited to the stubs and the base system, so a developer's
// own docker or mkcert is never reached. It returns the combined output and whether it exited zero.
func (r laptopRun) run(t *testing.T, env []string, args ...string) (string, bool) {
	t.Helper()
	//nolint:gosec // G204: the installer path is this repository's and the arguments are the test's own.
	cmd := exec.CommandContext(t.Context(), "bash", append([]string{laptopInstaller}, args...)...)
	cmd.Env = append([]string{"PATH=" + r.stubs + ":/usr/bin:/bin", "HOME=" + r.dir, "RAWTRAIL_LAPTOP_HOME=" + r.state,
		"RAWTRAIL_LAPTOP_ROOT=" + r.root, "CALLS=" + r.calls}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

func (r laptopRun) callLog(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(r.calls)
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(raw)
}

func (r laptopRun) conf() string { return filepath.Join(r.root, "etc", "rawtrail.conf") }

func (r laptopRun) writeConf(t *testing.T, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(r.conf()), 0o750))
	require.NoError(t, os.WriteFile(r.conf(), []byte(content), 0o600))
}

func (r laptopRun) pkg(t *testing.T) string {
	t.Helper()
	pkg := filepath.Join(r.dir, "rawtrail-v9.9.9.pkg")
	require.NoError(t, os.WriteFile(pkg, []byte("pkg"), 0o600))
	return pkg
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	//nolint:gosec // G304: the path is under the test's own scratch directory or in this repository.
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(raw)
}

// certificateSHA256 is the hex SHA-256 of the certificate's DER bytes, read with Go's own parser rather than the openssl pipeline
// the installer uses, so the pin is checked against an independent reading of the certificate.
func certificateSHA256(t *testing.T, path string) string {
	t.Helper()
	block, _ := pem.Decode([]byte(readFile(t, path)))
	require.NotNil(t, block, "%s holds no PEM certificate", path)
	cert, err := x509.ParseCertificate(block.Bytes)
	require.NoError(t, err)
	assert.Contains(t, cert.DNSNames, "localhost")
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

// spec:release-packaging/one-command-installs-the-laptop-stack-and-the-agent/no-docker-engine-is-running
func TestLaptopInstallRefusesWithoutADockerEngine(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, []string{"NO_ENGINE=1"}, "install", "--pkg", r.pkg(t))
	require.False(t, ok)
	assert.Contains(t, out, "no Docker engine is running")
	assert.NotContains(t, r.callLog(t), "compose")
	assert.NoFileExists(t, r.conf())
}

// spec:release-packaging/one-command-installs-the-laptop-stack-and-the-agent/the-agent-config-pins-the-server-certificate
func TestLaptopInstallPinsTheAgentToItsServer(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, nil, "install", "--pkg", r.pkg(t))
	require.True(t, ok, out)

	want := fmt.Sprintf("EDR_SERVER_URL=%s\nEDR_ENROLL_SECRET=%s\nEDR_SERVER_FINGERPRINT=%s\n", laptopURL,
		readFile(t, filepath.Join(r.state, "secrets", "enroll_secret")), certificateSHA256(t, filepath.Join(r.state, "tls", "server.crt")))
	assert.Equal(t, want, readFile(t, r.conf()))
	info, err := os.Stat(r.conf())
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	// The server loads the pair with Go's TLS stack, which refuses keys some openssl builds write.
	_, err = tls.LoadX509KeyPair(filepath.Join(r.state, "tls", "server.crt"), filepath.Join(r.state, "tls", "server.key"))
	require.NoError(t, err)

	calls := r.callLog(t)
	// The installer runs on a root-owned copy of the given package, the same copy Gatekeeper checked.
	assert.Contains(t, calls, "cp "+filepath.Join(r.dir, "rawtrail-v9.9.9.pkg")+" ")
	staged := regexp.MustCompile(`sudo spctl --assess --type install (\S+)/agent\.pkg\n(?s:.*)installer -pkg (\S+)/agent\.pkg -target /`).
		FindStringSubmatch(calls)
	require.Len(t, staged, 3, calls)
	assert.Equal(t, staged[1], staged[2], "Gatekeeper and the installer must see the same staged copy")
	assert.Contains(t, calls, "open "+setupLink+"\n")
	// The setup page asks only for a password and a passkey, so the installer names the email the admin signs in with later.
	assert.Contains(t, out, "Your admin account is "+seededAdminEmail(t)+": sign in with it later")
	// Without mkcert the certificate is self-signed and trusted in the login keychain, for the passkey page's secure context.
	assert.Contains(t, calls, "security add-trusted-cert -r trustRoot -p ssl")
	// The config is in place before the package's postinstall starts the agent.
	assert.Less(t, strings.Index(calls, "sh -c"), strings.Index(calls, "installer -pkg"))
}

// spec:release-packaging/one-command-installs-the-laptop-stack-and-the-agent/a-rerun-keeps-the-secrets
func TestLaptopInstallRerunKeepsSecrets(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, nil, "install", "--no-agent")
	require.True(t, ok, out)
	kept := []string{
		"secrets/mysql_root", "secrets/secret_key", "secrets/enroll_secret", "secrets/edr_dsn", "tls/server.crt", "tls/server.key",
	}
	before := map[string]string{}
	for _, f := range kept {
		before[f] = readFile(t, filepath.Join(r.state, f))
		assert.NotEmpty(t, before[f], f)
	}
	assert.Contains(t, before["secrets/edr_dsn"], "root:"+before["secrets/mysql_root"]+"@tcp(mysql:3306)/edr")

	out, ok = r.run(t, nil, "install", "--no-agent")
	require.True(t, ok, out)
	for _, f := range kept {
		assert.Equal(t, before[f], readFile(t, filepath.Join(r.state, f)), "%s changed on a rerun", f)
	}
}

// spec:release-packaging/one-command-installs-the-laptop-stack-and-the-agent/a-package-that-is-not-notarized-is-not-installed
func TestLaptopInstallRefusesAPackageThatIsNotNotarized(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, []string{"NOT_NOTARIZED=1"}, "install", "--pkg", r.pkg(t))
	require.False(t, ok)
	assert.Contains(t, out, "is not notarized")
	assert.NotContains(t, r.callLog(t), "installer -pkg")
}

const otherServerConf = "EDR_SERVER_URL=https://edr.example.com\nEDR_ENROLL_SECRET=theirs\n"

// spec:release-packaging/the-laptop-install-leaves-another-server-s-agent-alone/an-agent-reporting-elsewhere-is-not-repointed-unasked
func TestLaptopInstallDoesNotRepointAnotherServersAgentUnasked(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	r.writeConf(t, otherServerConf)
	out, ok := r.run(t, nil, "install", "--pkg", r.pkg(t))
	require.False(t, ok)
	assert.Contains(t, out, "https://edr.example.com")
	assert.Contains(t, out, "--replace-config")
	assert.Equal(t, otherServerConf, readFile(t, r.conf()))
	assert.NotContains(t, r.callLog(t), "installer -pkg")
}

// spec:release-packaging/the-laptop-install-leaves-another-server-s-agent-alone/a-replaced-config-is-restored-on-uninstall
func TestLaptopInstallRestoresAReplacedConfigOnUninstall(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	r.writeConf(t, otherServerConf)
	enrolled := filepath.Join(r.root, "var", "db", "rawtrail", "enrolled.plist")
	require.NoError(t, os.MkdirAll(filepath.Dir(enrolled), 0o750))
	require.NoError(t, os.WriteFile(enrolled, []byte("token"), 0o600))

	out, ok := r.run(t, nil, "install", "--pkg", r.pkg(t), "--replace-config")
	require.True(t, ok, out)
	assert.Contains(t, readFile(t, r.conf()), "EDR_SERVER_URL="+laptopURL+"\n")
	assert.NoFileExists(t, enrolled, "a token bound to the other server's URL must go, so the agent enrolls with this one")

	out, ok = r.run(t, nil, "uninstall")
	require.True(t, ok, out)
	assert.Equal(t, otherServerConf, readFile(t, r.conf()))
}

// spec:release-packaging/the-laptop-install-leaves-another-server-s-agent-alone/uninstall-leaves-another-server-s-agent-installed
func TestLaptopUninstallLeavesAnotherServersAgent(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, nil, "install", "--no-agent")
	require.True(t, ok, out)
	r.writeConf(t, otherServerConf)

	out, ok = r.run(t, nil, "uninstall")
	require.True(t, ok, out)
	assert.NotContains(t, r.callLog(t), "uninstall.sh")
	assert.Equal(t, otherServerConf, readFile(t, r.conf()))
}

// A sudo that cannot run must stop the uninstall, not read as a Mac with no agent config and leave the agent behind.
func TestLaptopUninstallStopsWhenSudoCannotRun(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, nil, "install", "--pkg", r.pkg(t))
	require.True(t, ok, out)

	out, ok = r.run(t, []string{"SUDO_REFUSED=1"}, "uninstall")
	require.False(t, ok)
	assert.Contains(t, out, "need sudo")
	assert.NotContains(t, r.callLog(t), "down -v")
	assert.FileExists(t, r.conf())
}

// With no agent config on the Mac there is nothing of root's to read, so a server-only install uninstalls without sudo.
func TestLaptopUninstallNeedsNoSudoWithoutAnAgentConfig(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, nil, "install", "--no-agent")
	require.True(t, ok, out)

	out, ok = r.run(t, []string{"SUDO_REFUSED=1"}, "uninstall")
	require.True(t, ok, out)
	assert.Contains(t, r.callLog(t), "down -v")
	assert.NoDirExists(t, r.state)
}

// spec:release-packaging/uninstall-removes-what-the-laptop-install-added/uninstall-removes-the-agent-the-stack-and-the-state
func TestLaptopUninstallRemovesWhatTheInstallAdded(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, nil, "install", "--pkg", r.pkg(t))
	require.True(t, ok, out)

	out, ok = r.run(t, nil, "uninstall")
	require.True(t, ok, out)
	calls := r.callLog(t)
	assert.Contains(t, calls, "uninstall.sh\n")
	assert.Contains(t, calls, "down -v --remove-orphans")
	assert.Contains(t, calls, "security remove-trusted-cert")
	assert.NoFileExists(t, r.conf())
	assert.NoDirExists(t, r.state)
}

// spec:release-packaging/one-command-installs-the-laptop-stack-and-the-agent/an-existing-config-is-rewritten-private
func TestLaptopInstallRewritesAnExistingConfigPrivate(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	r.writeConf(t, "EDR_SERVER_URL="+laptopURL+"\n")
	require.NoError(t, os.Chmod(r.conf(), 0o644)) //nolint:gosec // G302: the world-readable config this test starts from.
	out, ok := r.run(t, nil, "install", "--pkg", r.pkg(t))
	require.True(t, ok, out)
	info, err := os.Stat(r.conf())
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	assert.Contains(t, readFile(t, r.conf()), "EDR_ENROLL_SECRET=")
}

// spec:release-packaging/one-command-installs-the-laptop-stack-and-the-agent/a-declined-certificate-trust-is-asked-again
func TestLaptopInstallAsksAgainForADeclinedTrust(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, []string{"TRUST_DECLINED=1"}, "install", "--no-agent")
	require.False(t, ok)
	assert.Contains(t, out, "was not trusted")
	cert := readFile(t, filepath.Join(r.state, "tls", "server.crt"))

	out, ok = r.run(t, nil, "install", "--no-agent")
	require.True(t, ok, out)
	assert.Equal(t, 2, strings.Count(r.callLog(t), "security add-trusted-cert"))
	assert.Equal(t, cert, readFile(t, filepath.Join(r.state, "tls", "server.crt")), "the retry must trust the same certificate")
	assert.FileExists(t, filepath.Join(r.state, "tls", "trusted-in-keychain"))
}

// spec:release-packaging/one-command-installs-the-laptop-stack-and-the-agent/a-server-whose-admin-is-set-up-opens-the-sign-in-page
func TestLaptopOpensTheSignInPageWhenNoSetupLinkWasPrinted(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, []string{"NO_BANNER=1"}, "install", "--no-agent")
	require.True(t, ok, out)
	calls := r.callLog(t)
	assert.Contains(t, calls, "open "+laptopURL+"\n")
	assert.NotContains(t, calls, "open "+setupLink)
	// Setup asked only for a password and a passkey, so the sign-in page's email is named.
	assert.Contains(t, out, "Sign in as "+seededAdminEmail(t)+" with your password and passkey.")
	// The link is read from the running server's current start only.
	assert.Contains(t, calls, "logs --no-log-prefix --since 2026-10-31T12:00:00Z server")
}

// spec:release-packaging/one-command-installs-the-laptop-stack-and-the-agent/login-keeps-the-installed-server-image
func TestLaptopLoginKeepsTheInstalledImage(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, nil, "install", "--no-agent", "--version", "v1.2.3")
	require.True(t, ok, out)
	require.NoError(t, os.Remove(r.calls))

	out, ok = r.run(t, nil, "login")
	require.True(t, ok, out)
	calls := r.callLog(t)
	assert.Contains(t, calls, "restart server")
	assert.NotContains(t, calls, " up ")
	assert.Contains(t, calls, "image EDR_VERSION=v1.2.3 ")
	assert.NotContains(t, calls, "image EDR_VERSION=latest")
}

// spec:release-packaging/the-laptop-install-leaves-another-server-s-agent-alone/a-failed-package-install-leaves-the-agent-as-it-was
func TestLaptopFailedPackageLeavesTheAgentAsItWas(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		env  string
	}{
		{"package rejected by Gatekeeper", "NOT_NOTARIZED=1"},
		{"package fails to install", "INSTALL_FAILS=1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newLaptopRun(t)
			r.writeConf(t, otherServerConf)
			enrolled := filepath.Join(r.root, "var", "db", "rawtrail", "enrolled.plist")
			require.NoError(t, os.MkdirAll(filepath.Dir(enrolled), 0o750))
			require.NoError(t, os.WriteFile(enrolled, []byte("token"), 0o600))

			out, ok := r.run(t, []string{tc.env}, "install", "--pkg", r.pkg(t), "--replace-config")
			require.False(t, ok, out)
			assert.Equal(t, otherServerConf, readFile(t, r.conf()))
			assert.FileExists(t, enrolled)
		})
	}
}

// spec:release-packaging/the-laptop-install-leaves-another-server-s-agent-alone/the-agent-config-is-read-as-the-agent-reads-it
func TestLaptopReadsTheAgentConfigAsTheAgentDoes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		conf    string
		removed bool
	}{
		{"spaces around the equals sign", "# laptop\n  EDR_SERVER_URL = " + laptopURL + "  \n", true},
		{"lowercase key", "edr_server_url=" + laptopURL + "\n", true},
		{"quoted value", "EDR_SERVER_URL='" + laptopURL + "'\n", true},
		{"a later entry for another server wins", "EDR_SERVER_URL=" + laptopURL + "\nEDR_SERVER_URL=https://edr.example.com\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newLaptopRun(t)
			out, ok := r.run(t, nil, "install", "--no-agent")
			require.True(t, ok, out)
			r.writeConf(t, tc.conf)

			out, ok = r.run(t, nil, "uninstall")
			require.True(t, ok, out)
			if tc.removed {
				assert.Contains(t, r.callLog(t), "uninstall.sh\n")
				assert.NoFileExists(t, r.conf())
			} else {
				assert.NotContains(t, r.callLog(t), "uninstall.sh")
				assert.Equal(t, tc.conf, readFile(t, r.conf()))
			}
		})
	}
}

// spec:release-packaging/uninstall-removes-what-the-laptop-install-added/uninstall-waits-for-the-agent-s-extensions-to-go
func TestLaptopUninstallWaitsForTheExtensionsToGo(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, nil, "install", "--pkg", r.pkg(t))
	require.True(t, ok, out)

	out, ok = r.run(t, []string{"UNINSTALL_STUCK=1"}, "uninstall")
	require.False(t, ok)
	assert.Contains(t, out, "run rawtrail-laptop uninstall again")
	assert.FileExists(t, r.conf())
	assert.NotContains(t, r.callLog(t), "down -v")
	assert.DirExists(t, r.state)
}

// spec:release-packaging/uninstall-removes-what-the-laptop-install-added/an-existing-directory-is-never-adopted
func TestLaptopInstallNeverAdoptsAnExistingDirectory(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	require.NoError(t, os.MkdirAll(r.state, 0o750))
	keep := filepath.Join(r.state, "notes.txt")
	require.NoError(t, os.WriteFile(keep, []byte("mine"), 0o600))

	out, ok := r.run(t, nil, "install", "--no-agent")
	require.False(t, ok)
	assert.Contains(t, out, "is not a laptop install's")
	assert.NoFileExists(t, filepath.Join(r.state, ".rawtrail-laptop"))
	assert.Equal(t, "mine", readFile(t, keep))
}

// A Docker engine with too little memory for the stack is named before anything starts.
func TestLaptopInstallWarnsAboutAnEngineShortOfMemory(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, []string{"ENGINE_MEMORY=2000000000"}, "install", "--no-agent")
	require.True(t, ok, out)
	assert.Contains(t, out, "the Docker engine has 2000 MB of memory")

	out, ok = r.run(t, nil, "install", "--no-agent")
	require.True(t, ok, out)
	assert.NotContains(t, out, "MB of memory")
}

// A dropped download is fetched again on the next run, rather than kept and refused as a package that is not notarized.
func TestLaptopInstallFetchesAnInterruptedDownloadAgain(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	out, ok := r.run(t, []string{"DOWNLOAD_FAILS=1"}, "install")
	require.False(t, ok)
	assert.Contains(t, out, "could not download the agent package for v9.9.9")
	downloads := filepath.Join(r.state, "downloads")
	entries, err := os.ReadDir(downloads)
	require.NoError(t, err)
	assert.Empty(t, entries, "a partial download must not be left where the next run would take it as complete")

	out, ok = r.run(t, nil, "install")
	require.True(t, ok, out)
	assert.Equal(t, "pkg\n", readFile(t, filepath.Join(downloads, "rawtrail-v9.9.9.pkg")))
}

// spec:release-packaging/uninstall-removes-what-the-laptop-install-added/uninstall-removes-nothing-from-a-directory-no-install-made
func TestLaptopUninstallNeedsTheInstallsStateDirectory(t *testing.T) {
	t.Parallel()
	r := newLaptopRun(t)
	r.writeConf(t, "EDR_SERVER_URL="+laptopURL+"\n")
	out, ok := r.run(t, nil, "uninstall")
	require.False(t, ok)
	assert.Contains(t, out, "is not a laptop install's state directory")
	calls := r.callLog(t)
	assert.NotContains(t, calls, "uninstall.sh")
	assert.NotContains(t, calls, "down -v")
	assert.FileExists(t, r.conf())
}

// seededAdminEmail is the first admin's email as the server seeds it, read from its source so the installer cannot name another.
func seededAdminEmail(t *testing.T) string {
	t.Helper()
	src := readFile(t, filepath.Join("..", "..", "server", "identity", "internal", "seed", "admin.go"))
	m := regexp.MustCompile(`const DefaultAdminEmail = "([^"]+)"`).FindStringSubmatch(src)
	require.Len(t, m, 2, "DefaultAdminEmail not found in the seed")
	return m[1]
}
