// rawtrail-agent is the Go daemon that receives ESF and network events from system extensions over XPC, queues them in SQLite, and
// uploads them to the ingestion server. Configuration is loaded from environment variables; see agent/config for the full reference.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"

	"github.com/rawtrail/rawtrail/agent/agentsettings"
	"github.com/rawtrail/rawtrail/agent/appbundle"
	"github.com/rawtrail/rawtrail/agent/coalesce"
	"github.com/rawtrail/rawtrail/agent/codesign"
	"github.com/rawtrail/rawtrail/agent/commander"
	"github.com/rawtrail/rawtrail/agent/commandledger"
	"github.com/rawtrail/rawtrail/agent/config"
	"github.com/rawtrail/rawtrail/agent/containment"
	"github.com/rawtrail/rawtrail/agent/controlclient"
	"github.com/rawtrail/rawtrail/agent/enrich"
	"github.com/rawtrail/rawtrail/agent/enrollment"
	"github.com/rawtrail/rawtrail/agent/health"
	"github.com/rawtrail/rawtrail/agent/hostid"
	"github.com/rawtrail/rawtrail/agent/hostinfo"
	"github.com/rawtrail/rawtrail/agent/metrics"
	"github.com/rawtrail/rawtrail/agent/pkgsign"
	"github.com/rawtrail/rawtrail/agent/procgen"
	"github.com/rawtrail/rawtrail/agent/procpath"
	"github.com/rawtrail/rawtrail/agent/proctable"
	"github.com/rawtrail/rawtrail/agent/queue"
	"github.com/rawtrail/rawtrail/agent/receiver"
	"github.com/rawtrail/rawtrail/agent/reconcile"
	"github.com/rawtrail/rawtrail/agent/selfheal"
	"github.com/rawtrail/rawtrail/agent/sensorevent"
	"github.com/rawtrail/rawtrail/agent/uploader"
	"github.com/rawtrail/rawtrail/internal/control"
	"github.com/rawtrail/rawtrail/internal/logging"
	"github.com/rawtrail/rawtrail/internal/observability"
)

// Build info injected via -ldflags at build time.
var (
	version   = "dev"
	commit    = "unknown"
	buildTime = ""
)

const (
	serviceName = "rawtrail-agent"

	// launchdReadWait is the most the event loop waits for a launchctl exec's plist read (issue #1341). A plist the user's own tools
	// read in milliseconds; a read still running past this goes on without holding the telemetry behind it.
	launchdReadWait = 300 * time.Millisecond

	// uploaderMaxRetries is the per-batch retry cap before the uploader gives up
	// and falls through to the next drain tick.
	uploaderMaxRetries = 5

	// otelShutdownTimeout caps the OTel exporter flush so a dead collector cannot
	// stall agent shutdown.
	otelShutdownTimeout = 5 * time.Second

	// shutdownDrainTimeout is the window the uploader gets to flush pending
	// events after the SIGTERM/SIGINT trigger before the process exits.
	shutdownDrainTimeout = 5 * time.Second

	// agentHTTPTimeout is the per-request timeout shared by the uploader and
	// commander HTTP clients.
	agentHTTPTimeout = 30 * time.Second

	// commanderPollInterval is how often the commander polls the server for
	// pending commands. Mirrored as the package-level default in commander.New.
	commanderPollInterval = 5 * time.Second

	// h2ReadIdleTimeout / h2PingTimeout configure HTTP/2 keep-alive PINGs: if no frame arrives for h2ReadIdleTimeout, send a PING and
	// fail the connection if no ack lands within h2PingTimeout, so a half-open link (sleep, NAT rebind) is detected and re-established.
	h2ReadIdleTimeout = 15 * time.Second
	h2PingTimeout     = 10 * time.Second

	// receiverEventBuffer is the channel buffer between the XPC reader goroutine
	// and the agent's enqueue loop. 4 KiB events is one ring of slow-drain margin.
	receiverEventBuffer = 4096

	// xpcHeartbeatInterval is the cadence at which the agent sends a "hello" ping to the extension over XPC to detect a silently-dead
	// channel (issue #178). 10s + xpcHeartbeatPingTimeout = ≤15s detection window, safely under the issue's ≤30s acceptance bound.
	xpcHeartbeatInterval = 10 * time.Second
	// xpcHeartbeatPingTimeout is how long the agent waits for a "hello-ack" per heartbeat. 5s matches HELLO_ACK_TIMEOUT_NS in
	// xpc_bridge.c and is comfortably above the observed round-trip latency (1-3 ms on edr-dev).
	xpcHeartbeatPingTimeout = 5 * time.Second
)

func main() {
	if err := run(); err != nil {
		_, _ = os.Stderr.WriteString("fatal: " + err.Error() + "\n")
		os.Exit(2)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	shutdownOTel, err := observability.Init(ctx, observability.OptionsFromEnv(observability.Options{
		ServiceName:    serviceName,
		ServiceVersion: version,
	}))
	if err != nil {
		return err
	}
	// Defer shutdown as soon as Init succeeds so any later startup failure (logging.New,
	// queue.Open, etc.) still flushes buffered OTel telemetry on its way out.
	defer flushOTel(shutdownOTel)

	hostID := deriveHostID(ctx, cfg.HostIDOverride)
	logger, err := newAgentLogger(cfg, hostID)
	if err != nil {
		return err
	}
	slog.SetDefault(logger)
	receiver.SetLogger(logger)

	logAgentStart(ctx, logger, cfg)

	// Created before enrollment because every server connection, the token refresh included, dials through the containment manager:
	// a contained host reaches the server only through its lifeline. neDispatcher is the manager's route to the network extension,
	// published by that extension's receiver loop below.
	neDispatcher := receiver.NewDispatcher()
	containmentMgr, serverDial := newContainment(cfg, neDispatcher.SendNetworkContainment, baseServerDial(), logger,
		containment.ExtensionStatePath)

	tokenProvider, err := enrollment.Ensure(ctx, enrollmentOptions(cfg, serverDial, logger))
	if err != nil {
		logger.ErrorContext(ctx, "enrollment", "err", err)
		return err
	}
	// The TokenProvider owns the current host_id (enrolled value, not necessarily the same
	// as the pre-enroll derived value above). Keep hostID in sync for the commander.
	if tpID := tokenProvider.HostID(); tpID != "" {
		hostID = tpID
	}

	// Proactively refresh the host token before it expires so a live agent never lapses (self-validating tokens have a bounded TTL).
	// Optional capability: only the concrete provider implements Refresher; test doubles skip it.
	if refresher, ok := tokenProvider.(enrollment.Refresher); ok {
		go refresher.RunRefresh(ctx)
	}

	q, err := queue.Open(ctx, cfg.QueueDBPath, queue.Options{MaxBytes: config.DefaultQueueMaxBytes, Logger: logger})
	if err != nil {
		logger.ErrorContext(ctx, "open queue", "err", err)
		return err
	}
	defer func() { _ = q.Close() }()

	// commandLedger is the durable, cross-transport command dedup store (issue #558): both the poll path and the control client consult
	// it through the shared executor, so a command's side effect runs at most once across transports and across restarts. It lives next
	// to the event queue in the agent's state directory.
	commandLedger, err := commandledger.Open(ctx, filepath.Join(filepath.Dir(cfg.QueueDBPath), "commands.db"), commandledger.Options{Logger: logger})
	if err != nil {
		logger.ErrorContext(ctx, "open command ledger", "err", err)
		return err
	}
	defer func() { _ = commandLedger.Close() }()
	// The fleet's agent settings (issue #1426), kept beside the ledger. Opened before the sensors so the transcript reader starts on the
	// settings last applied rather than on the defaults.
	settings := agentsettings.Open(ctx, filepath.Dir(cfg.QueueDBPath), cfg.CapturePrompts, logger)
	// The Recorder is the single OTel write surface; the queue uses it for QueueDropped, the uploader uses it for
	// EventsDroppedTooLarge, and the queue-depth observable gauge reads q.Depth() on every collection cycle. metrics.New
	// returns a no-op-safe Recorder when OTEL_EXPORTER_OTLP_ENDPOINT is unset.
	rec := metrics.New(q)
	q.SetMetrics(rec)

	agentTransport, httpClient, err := newAgentHTTPClient(cfg, serverDial, logger)
	if err != nil {
		return err
	}

	up := uploader.New(q, uploader.Config{
		ServerURL:  cfg.ServerURL,
		TokenFn:    tokenProvider.Token,
		OnAuthFail: tokenProvider.OnUnauthorized,
		BatchSize:  config.DefaultBatchSize,
		Interval:   config.DefaultUploadInterval,
		MaxRetries: uploaderMaxRetries,
	}, httpClient, logger)
	up.SetMetrics(rec)

	// esfDispatcher bridges the commander (which wants a stable ExtensionSender across receiver reconnects) and the ESF
	// receiver loop (which builds a fresh *receiver.Receiver on every connect). The loop's OnConnected hook publishes into the
	// dispatcher; OnDisconnected clears it so commands issued during a reconnect window fail fast.
	esfDispatcher := receiver.NewDispatcher()

	// coalescer collapses repetitive network_connect / dns_query telemetry within a window before enqueue (issue #408). A zero
	// window disables it (Handle is a direct passthrough, Run just waits on ctx), so it can be wired unconditionally.
	coalescer := coalesce.New(config.DefaultNetworkCoalesceWindow, q.Enqueue, logger).WithBatchSink(q.EnqueueBatch)
	go coalescer.Run(ctx)

	// healthRegistry tracks each telemetry sensor's connectivity as an agent-health condition (issue #359); the poster below reports it.
	// pidTable is the in-memory process table the sensor loops update and the reconciler sweeps. Both are created here because they
	// outlive the sensor start (the poster and reconciler use them), then handed to the platform sensor seam.
	healthRegistry := health.NewRegistry()
	pidTable := proctable.New()

	// genRegistry accumulates the live pid -> pidversion map from the ESF exec/fork/exit stream so the command executor can pin a
	// kill_process to the operator-selected generation (issue #627). Install the receiver sink BEFORE the telemetry sensors start so the
	// map sees events from the first one; it is also handed to both command transports below. Per-replica cache, safe to lose (ADR-0010).
	genRegistry := procgen.NewRegistry()
	receiver.SetGenerationSink(genRegistry)

	// Start the platform's telemetry sensor(s): the macOS ESF + network-extension XPC loops, or the Windows ETW sensor. Each variant
	// registers its own health components before starting (so the first status check-in already reports a not-yet-active sensor, the
	// fresh-install gap issue #359 surfaces) and drives its loop(s) through the shared receiver.Loop machinery. See
	// sensors_notwindows.go / sensors_windows.go.
	waitSensors := startTelemetrySensors(ctx, telemetryDeps{
		logger:        logger,
		cfg:           cfg,
		enqueue:       coalescer.Handle,
		enqueueBatch:  coalescer.HandleBatch,
		pidTable:      pidTable,
		health:        healthRegistry,
		esfDispatcher: esfDispatcher,
		neDispatcher:  neDispatcher,
		containment:   containmentMgr,
		settings:      settings,
		hostID:        hostID,
		hostIDFn:      tokenProvider.HostID,
		metrics:       rec,
	})
	go runUploader(ctx, up, logger)

	// Report agent health to the server on startup, on each extension transition, and periodically (issue #359). Every post also
	// carries the host inventory block (issue #579), re-collected per post (a hostname syscall plus one small file read) so a hostname
	// rename or OS upgrade reaches the server within one check-in interval without an agent restart.
	go health.NewPoster(health.Options{
		Registry:     healthRegistry,
		Client:       httpClient,
		BaseURL:      cfg.ServerURL,
		Tokens:       tokenProvider,
		AgentVersion: version,
		InventoryFn: func() *health.Inventory {
			info := hostinfo.Collect()
			return &health.Inventory{
				Hostname:  info.Hostname,
				OSName:    info.OSName,
				OSVersion: info.OSVersion,
				OSBuild:   info.OSBuild,
			}
		},
		Logger: logger,
	}).Run(ctx)

	// streamConnected is the shared flag the control channel raises while its stream is up so the commander suspends polling. Per-replica
	// ephemeral state, lost on restart; the commander reads it, the control client sets it.
	var streamConnected atomic.Bool
	cmdDeps := commandDeps{
		tokenProvider: tokenProvider,
		// Each policy forwarded to the extension carries the enrollment it arrived under (issue #1596).
		extensionSender: commander.StampEnrollment(esfDispatcher, enrolledAt(tokenProvider)),
		streamConnected: &streamConnected,
		ledger:          commandLedger,
		generation:      genRegistry,
		// One tracker for both transports, which is the whole point: it is what stops the floor poll and the push path executing the
		// same command at once now that the poll no longer waits on the stream indefinitely (issue #711).
		inFlight:       commander.NewInFlight(),
		containmentMgr: containmentMgr,
		agentSettings:  settings,
		serverDial:     serverDial,
		logger:         logger,
	}
	if containmentMgr != nil {
		// Assigned only when present so the executor sees a nil interface, not a nil pointer, and reports the command unsupported.
		cmdDeps.containment = containmentMgr
		go containmentMgr.Run(ctx)
	}
	startCommander(ctx, hostID, cfg.ServerURL, agentTransport, cmdDeps)
	if err := startControlClient(ctx, cfg, hostID, cmdDeps); err != nil {
		// Cancel first so the goroutines started above (receiver loops, uploader, commander, coalescer) wind down before the
		// deferred queue close runs; otherwise the LIFO defers would close the queue while those goroutines still write to it. The
		// receiver loops then write what they gathered, and the coalescer what it buffered, as on a normal stop (issue #1584).
		cancel()
		waitWithin(waitSensors, sensorStopTimeout, logger)
		coalescer.Flush(context.WithoutCancel(ctx))
		return err
	}
	go pruneLoop(ctx, q, commandLedger, config.DefaultPruneAge, logger)
	startProcessReconciler(ctx, cfg, pidTable, q, tokenProvider, logger)

	<-ctx.Done()
	// Let the receiver loops write what they gathered before anything below flushes or closes the queue (issue #1584): a loop writes
	// its last batch as it stops, and a batch arriving after the queue closed would be lost on a clean stop.
	waitWithin(waitSensors, sensorStopTimeout, logger)
	// Drain buffered network/DNS representatives into the queue before the uploader drains the queue and the queue closes, so a
	// clean shutdown loses no coalesced telemetry. No-op when coalescing is disabled.
	coalescer.Flush(context.WithoutCancel(ctx))
	drainAndReport(up, q, logger)
	return nil
}

// flushOTel caps the OTel flush at otelShutdownTimeout so a dead collector
// doesn't stall the shutdown path.
func flushOTel(shutdown func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), otelShutdownTimeout)
	defer cancel()
	if err := shutdown(ctx); err != nil {
		slog.Default().WarnContext(ctx, "otel shutdown", "err", err)
	}
}

// deriveHostID returns the host identity the agent advertises. An operator override (EDR_HOST_ID) wins; otherwise we read
// IOPlatformUUID. Failures here are non-fatal: the enrollment step re-derives and fails loudly if needed.
func deriveHostID(ctx context.Context, override string) string {
	if override != "" {
		return override
	}
	if derived, err := hostid.Get(ctx); err == nil {
		return derived
	}
	return ""
}

// newAgentLogger builds the base slog.Logger, pre-stamping host_id onto every
// record so log search in SigNoz is routinely scoped to one endpoint.
func newAgentLogger(cfg *config.Config, hostID string) (*slog.Logger, error) {
	return logging.New(os.Stderr, logging.Options{
		Level:               cfg.LogLevel,
		Format:              cfg.LogFormat,
		InstrumentationName: serviceName,
		BaseAttrs:           []slog.Attr{slog.String("host_id", hostID)},
	})
}

// logAgentStart emits the startup banner + the insecure-HTTP warning when
// applicable. Factored out of run() so complexity stays under the linter cap.
func logAgentStart(ctx context.Context, logger *slog.Logger, cfg *config.Config) {
	logger.InfoContext(ctx, "rawtrail-agent starting",
		"version", version,
		"commit", commit,
		"build_time", buildTime,
		"server_url", cfg.ServerURL,
		"insecure", cfg.AllowInsecure,
	)
	if cfg.AllowInsecure {
		logger.WarnContext(ctx, "EDR_ALLOW_INSECURE=1 is set; use https:// in production")
	}
	// A proxy the agent cannot speak is not used at all, and saying so here is the only thing that distinguishes this from the
	// server simply being unreachable: without it an operator sees connection failures and nothing pointing at the line they
	// wrote (issue #1128). The value is deliberately not logged, because it carries the proxy credentials.
	for _, refused := range cfg.Proxy.Refused {
		logger.WarnContext(ctx, "proxy setting ignored: the agent does not speak this proxy scheme",
			"setting", refused.Setting, "scheme", refused.Scheme,
			"supported", strings.Join(config.ProxySchemesSupported(), ", "))
	}
	// Said separately, and only when it is true. The two variables are refused independently, so a host can have an unusable
	// HTTP_PROXY and a perfectly good HTTPS_PROXY still carrying all of its traffic; claiming a direct connection there would
	// describe the opposite of what the agent is doing.
	if len(cfg.Proxy.Refused) > 0 && !cfg.Proxy.Set() {
		logger.WarnContext(ctx, "no usable proxy is configured; connecting to the server directly")
	}
}

// newAgentHTTPClient wires one TLS config into every agent HTTP client so the
// self-signed / fingerprint-pinned policies that worked during enroll also
// apply to the uploader and commander. Without this, every post-enroll request
// would fail "certificate signed by unknown authority" because
// http.DefaultTransport uses the system trust store with no knowledge of
// EDR_ALLOW_INSECURE or EDR_SERVER_FINGERPRINT.
//
// We clone http.DefaultTransport (rather than &http.Transport{}) so the agent
// keeps keep-alive and the stdlib's hardened dial/idle timeouts. The clone's
// Proxy is then replaced: the inherited ProxyFromEnvironment reads the real
// process environment, which is not where an operator is told to configure the
// agent (issue #1117).
// enrollmentOptions is what the enrollment client is built from. Split out of the startup path so the wiring is assertable:
// every field here is a decision about how the agent reaches the server, and Proxy in particular has to be the agent's own
// rather than the transport's inherited environment lookup (issue #1117).
// enrolledAt reads the agent's current enrollment time from its token provider, or a zero time from one that does not keep it.
func enrolledAt(p enrollment.TokenProvider) func() time.Time {
	if c, ok := p.(enrollment.EnrollmentClock); ok {
		return c.EnrolledAt
	}
	return func() time.Time { return time.Time{} }
}

func enrollmentOptions(cfg *config.Config, dial dialFunc, logger *slog.Logger) enrollment.Options {
	return enrollment.Options{
		ServerURL:         cfg.ServerURL,
		EnrollSecret:      cfg.EnrollSecret,
		TokenFile:         cfg.TokenFile,
		ServerFingerprint: cfg.ServerFingerprint,
		AllowInsecure:     cfg.AllowInsecure,
		HostIDOverride:    cfg.HostIDOverride,
		AgentVersion:      version,
		DialContext:       dial,
		Proxy:             cfg.Proxy.ProxyFunc(),
		Logger:            logger,
	}
}

func newAgentHTTPClient(cfg *config.Config, dial dialFunc, logger *slog.Logger) (http.RoundTripper, *http.Client, error) {
	tlsCfg, err := enrollment.BuildTLSConfig(cfg.AllowInsecure, cfg.ServerFingerprint, logger)
	if err != nil {
		logger.ErrorContext(context.Background(), "build tls config", "err", err)
		return nil, nil, err
	}
	baseTransport := http.DefaultTransport.(*http.Transport).Clone()
	baseTransport.TLSClientConfig = tlsCfg
	baseTransport.DialContext = dial
	// Replaces the clone's inherited ProxyFromEnvironment, which reads the real process environment and so cannot see a proxy the
	// operator configured in the agent's conf file (issue #1117).
	baseTransport.Proxy = cfg.Proxy.ProxyFunc()
	// Enable HTTP/2 with keep-alive PINGs so the long-lived agent connection (shared by the uploader + commander) detects a half-open
	// link (laptop sleep, NAT rebind) and re-establishes it instead of hanging until the request timeout. h2 is negotiated over the
	// existing TLS config via ALPN, and HTTP/1.1 stays enabled for a server or proxy that does not offer h2.
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(true)
	baseTransport.Protocols = protocols
	baseTransport.HTTP2 = &http.HTTP2Config{SendPingTimeout: h2ReadIdleTimeout, PingTimeout: h2PingTimeout}
	agentTransport := otelhttp.NewTransport(baseTransport)
	return agentTransport, &http.Client{Transport: agentTransport, Timeout: agentHTTPTimeout}, nil
}

// runUploader owns the uploader goroutine; any non-shutdown-induced exit is logged as an error so SigNoz alerts fire if the uploader
// dies while the agent is otherwise healthy.
func runUploader(ctx context.Context, up *uploader.Uploader, logger *slog.Logger) {
	if err := up.Run(ctx); err != nil && ctx.Err() == nil {
		logger.ErrorContext(ctx, "uploader", "err", err)
	}
}

// sensorStopTimeout bounds how long shutdown waits for the receiver loops to stop and write what they gathered. A loop's last write
// is one batch to the local queue, so this is generous, and a loop stuck tearing down its connection cannot hold the stop open.
const sensorStopTimeout = 5 * time.Second

// waitWithin calls wait and returns once it does, or once d has passed, which it logs, so shutdown always proceeds.
func waitWithin(wait func(), d time.Duration, logger *slog.Logger) {
	done := make(chan struct{})
	go func() {
		wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(d):
		logger.WarnContext(context.Background(), "receiver loops did not stop in time; what they gathered may not be written", "after", d)
	}
}

// drainAndReport gives the uploader a shutdownDrainTimeout window to flush pending events after the shutdown signal, then logs the
// final queue depth so post-mortems can tell "clean drain" from "we hard-stopped with N events queued".
func drainAndReport(up *uploader.Uploader, q *queue.Queue, logger *slog.Logger) {
	shutdownCtx := context.Background()
	logger.InfoContext(shutdownCtx, "agent shutting down")

	drainCtx, drainCancel := context.WithTimeout(shutdownCtx, shutdownDrainTimeout)
	defer drainCancel()
	if err := up.Drain(drainCtx); err != nil {
		logger.WarnContext(drainCtx, "uploader drain", "err", err)
	}

	depth, _ := q.Depth(shutdownCtx)
	logger.InfoContext(shutdownCtx, "shutdown queue depth", "depth", depth)
}

func safePrefix(s string) string {
	if len(s) < 8 {
		return s
	}
	return s[:8]
}

// commandDeps bundles the plumbing both command transports share: the enrollment token source, the app-control sender the executor
// drives, the stream-connected flag the poll path consults, the durable command ledger, and the logger. Grouped so the two start
// functions stay under the positional-argument limit (SonarCloud go:S107).
type commandDeps struct {
	tokenProvider   enrollment.TokenProvider
	extensionSender commander.ExtensionSender
	streamConnected *atomic.Bool
	ledger          commander.Ledger
	// generation is the live pid -> pidversion registry (issue #627), fed by the ESF receive path and shared by both command transports so
	// a kill_process command is refused when its target PID has since been reused / re-exec'd.
	generation *procgen.Registry
	// inFlight is the process-wide executing-command set shared by both transports. It exists because the poll is a bounded floor
	// rather than suspended while the stream is believed up, so push and poll can deliver one command at the same time (issue #711).
	inFlight *commander.InFlight
	// containment applies set_network_containment on both transports; nil where the host cannot contain.
	containment commander.NetworkContainment
	// agentSettings applies set_agent_settings on both transports.
	agentSettings commander.AgentSettings
	// containmentMgr and serverDial route the control channel through the containment lifeline.
	containmentMgr *containment.Manager
	serverDial     dialFunc
	logger         *slog.Logger
}

// startCommander spins up the command-poll loop when we have a host_id. With no host_id the agent keeps running (events still upload)
// but cannot receive commands, so commander launch is skipped and logged.
func startCommander(ctx context.Context, hostID, serverURL string, transport http.RoundTripper, deps commandDeps) {
	if hostID == "" {
		deps.logger.WarnContext(ctx, "no host_id available; commander disabled")
		return
	}
	cmdr := commander.New(commander.Config{
		ServerURL:       serverURL,
		TokenFn:         deps.tokenProvider.Token,
		OnAuthFail:      deps.tokenProvider.OnUnauthorized,
		HostID:          hostID,
		Interval:        commanderPollInterval,
		ExtensionSender: deps.extensionSender,
		// Defer to the control channel while it is connected (the gateway pushes commands in real time), but only for a bounded
		// interval: an agent holding a stream the server has forgotten would otherwise never ask for work again (issue #711).
		StreamConnected: deps.streamConnected.Load,
		// Shared durable dedup so the poll path does not re-execute a command the control client already ran (issue #558).
		Ledger: deps.ledger,
		// Shared live generation map so a kill_process is pinned to the operator-selected process generation (issue #627).
		Generation: deps.generation,
		// Shared executing-command set so the floor poll and the push path cannot both run one command (issue #711).
		InFlight:      deps.inFlight,
		Containment:   deps.containment,
		AgentSettings: deps.agentSettings,
	}, &http.Client{Transport: transport, Timeout: 10 * time.Second}, deps.logger)
	go func() {
		if err := cmdr.Run(ctx); err != nil && ctx.Err() == nil {
			deps.logger.ErrorContext(ctx, "commander", "err", err)
		}
	}()
	deps.logger.InfoContext(ctx, "commander polling", "host_id_prefix", safePrefix(hostID))
}

// startControlClient opens the persistent control-channel stream to the server. The endpoint is derived from EDR_SERVER_URL (issue
// #477): the push channel shares the server's address and port with the REST path, so there is nothing extra to configure. It dials
// over the same pinned TLS the agent uses for HTTP, presents the host token at connect, and signals streamConnected so the commander
// suspends polling while the stream is up. If the stream can't connect or won't stay up, the commander's GET /api/commands short-poll
// remains the floor; the control channel is an always-on enhancement, not a separately-enabled feature.
func startControlClient(ctx context.Context, cfg *config.Config, hostID string, deps commandDeps) error {
	logger := deps.logger
	if hostID == "" {
		logger.WarnContext(ctx, "no host_id available; control channel disabled")
		return nil
	}
	//nolint:contextcheck // controlDialTarget only reaches enrollment.BuildTLSConfig, whose handshake callback intentionally uses
	// context.Background (the TLS handshake has no request context); see its own nolint inside controlDialTarget.
	target, creds, err := controlDialTarget(cfg, logger)
	if err != nil {
		return err
	}
	// The TLS policy an https proxy is spoken to under is the agent's own, the same one its uploads and polling apply to a proxy,
	// so a proxy certificate those accept is one the control channel accepts. Built even when the server URL is http, because the
	// proxy's scheme is independent of the server's.
	//
	//nolint:contextcheck // BuildTLSConfig takes no context; its handshake callback intentionally uses context.Background.
	proxyTLS, err := enrollment.BuildTLSConfig(cfg.AllowInsecure, cfg.ServerFingerprint, logger)
	if err != nil {
		return fmt.Errorf("build proxy TLS config: %w", err)
	}
	dialTarget, dialOpts := controlDialOptions(cfg, target, deps.containmentMgr, deps.serverDial, proxyTLS)
	conn, err := grpc.NewClient(dialTarget, append(dialOpts,
		grpc.WithTransportCredentials(creds),
		// Keep-alive PINGs detect a half-open link (laptop sleep, NAT rebind) on the long-lived stream, mirroring the HTTP/2 transport.
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                h2ReadIdleTimeout,
			Timeout:             h2PingTimeout,
			PermitWithoutStream: true,
		}),
	)...)
	if err != nil {
		logger.ErrorContext(ctx, "control channel dial", "addr", target, "err", err)
		return err
	}
	client := controlclient.New(controlclient.Config{
		Client:            control.NewControlChannelClient(conn),
		HostID:            hostID,
		TokenFn:           deps.tokenProvider.Token,
		OnAuthFail:        deps.tokenProvider.OnUnauthorized,
		ExtensionSender:   deps.extensionSender,
		Ledger:            deps.ledger,
		Generation:        deps.generation,
		InFlight:          deps.inFlight,
		Containment:       deps.containment,
		AgentSettings:     deps.agentSettings,
		OnConnectedChange: deps.streamConnected.Store,
		Logger:            logger,
	})
	go func() {
		if err := client.Run(ctx); err != nil && ctx.Err() == nil {
			logger.ErrorContext(ctx, "control channel", "err", err)
		}
		_ = conn.Close()
	}()
	logger.InfoContext(ctx, "control channel enabled", "addr", target, "host_id_prefix", safePrefix(hostID))
	return nil
}

// controlDialTarget derives the control-channel gRPC dial target and transport credentials from EDR_SERVER_URL, so the push channel
// shares the server's host and port with the REST path (issue #477): there is no separate control endpoint to configure. An https URL
// dials over the same pinned TLS the REST client uses; an http URL (dev, EDR_ALLOW_INSECURE) dials cleartext with insecure credentials,
// matching the server's TLS-terminated-by-proxy / plaintext posture. A missing port defaults to the scheme's standard port.
func controlDialTarget(cfg *config.Config, logger *slog.Logger) (string, credentials.TransportCredentials, error) {
	u, err := url.Parse(cfg.ServerURL)
	if err != nil {
		return "", nil, fmt.Errorf("parse EDR_SERVER_URL %q: %w", cfg.ServerURL, err)
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	target := net.JoinHostPort(u.Hostname(), port)
	if u.Scheme != "https" {
		return target, insecure.NewCredentials(), nil
	}
	//nolint:contextcheck // BuildTLSConfig takes no context; its TLS-handshake callback intentionally uses context.Background (the
	// handshake has no request context), the same call newAgentHTTPClient makes.
	tlsCfg, err := enrollment.BuildTLSConfig(cfg.AllowInsecure, cfg.ServerFingerprint, logger)
	if err != nil {
		return "", nil, err
	}
	return target, credentials.NewTLS(tlsCfg), nil
}

// startProcessReconciler runs the agent-side kill(pid,0) sweep that closes processes whose kernel exit notification went missing
// (issue #6 client half). Disabled when EDR_PROCESS_RECONCILE_INTERVAL=0.
func startProcessReconciler(
	ctx context.Context,
	cfg *config.Config,
	pt *proctable.Table,
	q *queue.Queue,
	tokenProvider enrollment.TokenProvider,
	logger *slog.Logger,
) {
	if cfg.ProcessReconcileInterval == 0 {
		logger.InfoContext(ctx, "process reconciliation disabled",
			"edr.reconcile.interval_seconds", 0)
		return
	}
	r := reconcile.New(pt, q, tokenProvider.HostID, reconcile.Options{
		Interval: cfg.ProcessReconcileInterval,
		Logger:   logger,
	})
	go r.Run(ctx)
}

// pruneLoop periodically prunes uploaded events older than pruneAge from the
// persistent queue.
func pruneLoop(ctx context.Context, q *queue.Queue, ledger *commandledger.Store, pruneAge time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pruned, err := q.Prune(ctx, pruneAge)
			switch {
			case err != nil:
				logger.WarnContext(ctx, "prune", "err", err)
			case pruned > 0:
				logger.InfoContext(ctx, "pruned old events", "count", pruned)
			}
			// Bound the command ledger on its own, longer retention: a command stays eligible for re-delivery until it leaves the
			// server's pending state, so its dedup row must outlive any realistic offline-then-reconnect window (not the 24h event age),
			// or a re-delivered kill_process could re-execute.
			if n, err := ledger.Prune(ctx, config.DefaultCommandLedgerRetention); err != nil {
				logger.WarnContext(ctx, "prune command ledger", "err", err)
			} else if n > 0 {
				logger.InfoContext(ctx, "pruned old command outcomes", "count", n)
			}
		}
	}
}

// startReceiverLoop builds the per-service receiver.Loop and runs it. The Loop owns the connect / reconnect / backoff / heartbeat
// machinery; this function only wires the agent's enqueue sink + proctable into OnEvent and (for the ESF service) the
// application_control Dispatcher into OnConnected / OnDisconnected. dispatcher may be nil for non-ESF services that do not receive
// outbound pushes. enqueue is the coalescer's Handle: network_connect / dns_query are coalesced before reaching the queue, every
// other event passes straight through.
// receiverLoopParams configures startReceiverLoop. ctx is passed separately so the call sites read like a normal context-first
// function; everything else is grouped here. dispatcher may be nil for non-ESF services that do not receive outbound pushes.
type receiverLoopParams struct {
	logger *slog.Logger
	// serviceLabel scopes this loop's log lines (the "service" field) and, for the default macOS factory, is the XPC Mach service
	// name passed to receiver.New. When connectorFactory is set (the Windows ETW sensor) it is only a log/heartbeat label.
	serviceLabel string
	// enqueueBatch writes the events gathered from one drain of the receiver channel together (issue #1584).
	enqueueBatch func(context.Context, [][]byte) error
	pt           *proctable.Table
	updateTable  bool
	dispatcher   *receiver.Dispatcher
	upgradeProbe func() bool
	// health + component wire this service's connect/disconnect transitions into the agent-health registry (issue #359). Both must be
	// set together; when either is nil the loop reports no health for the service.
	health    *health.Registry
	component string
	// providerLiveness makes this loop grade health on which capture providers the extension reports running, rather than on the XPC
	// session alone (issue #649). Set only for the network extension, whose XPC listener comes up before its providers do, so a
	// connected session there has never meant anything is capturing.
	providerLiveness bool
	// selfHeal restores capture providers the extension reports stopped (issue #632). Nil disables remediation, which is what
	// the ESF loop and every non-darwin build get. Fed from the same report that drives health, so there is one account of
	// what is running rather than two that can disagree.
	selfHeal *selfheal.Controller
	// transitions records capture-provider state changes as durable events (issue #684). Nil disables the recording, which
	// is what the ESF loop and every non-darwin build get.
	transitions *sensorevent.Transitions
	// containment receives the network extension's containment status (#948). Nil for every loop but the network extension's.
	containment *containment.Manager
	// connectorFactory overrides how the loop builds its Connector. Nil uses the default XPC receiver (macOS); the Windows sensor seam
	// sets it to build an ETW-backed Connector instead, so both platforms share the same reconnect/backoff/heartbeat + health machinery.
	connectorFactory func() receiver.Connector
	// upgradeDiagnostics returns what the host shows about the extensions, logged with the reboot-required hint (issue #1542). Nil
	// on every loop but the network extension's.
	upgradeDiagnostics func() []string
	// contained reports whether the host is network contained, which makes the content filter required (issue #1540). Nil, as on
	// every loop but the network extension's, never requires it.
	contained func() bool
	// filterConfig reads the content filter's configuration, checked while the host is contained (issue #1540). Nil, as on the
	// security extension's loop and off darwin, checks nothing.
	filterConfig selfheal.FilterConfigReader
	// filterConfigEvery is how often filterConfig is read while contained. Zero is filterConfigInterval; tests set it shorter.
	filterConfigEvery time.Duration
	// onDrop is told of each event the default receiver drops because its channel is full (issue #1584). Nil reports nothing.
	onDrop func()
}

// withHealthHooks composes the agent-health transitions on top of any dispatcher wiring: a successful connect marks the component
// healthy, a drop marks it connection_lost (issue #359), and a connect failure the receiver attributes to a staged upgrade marks it
// reboot_required (issue #985). Composed (not overwritten) so the ESF loop still publishes into the dispatcher. Returns hooks unchanged
// when the loop reports no health.
func withHealthHooks(hooks receiver.LoopHooks, p receiverLoopParams) receiver.LoopHooks {
	if p.health == nil || p.component == "" {
		return hooks
	}
	priorConnected, priorDisconnected := hooks.OnConnected, hooks.OnDisconnected
	hooks.OnConnected = func(c receiver.Connector) {
		if priorConnected != nil {
			priorConnected(c)
		}
		// A connected XPC session is proof the extension PROCESS is up, which for the network extension is not the same as
		// its providers capturing (issue #649). Hold at degraded until the extension says which providers are running; it
		// re-publishes that on every hello, so this resolves within milliseconds in practice.
		if p.providerLiveness {
			p.health.MarkAwaitingProviders(p.component)
			return
		}
		p.health.MarkConnected(p.component)
	}
	hooks.OnDisconnected = func() {
		if priorDisconnected != nil {
			priorDisconnected()
		}
		p.health.MarkDisconnected(p.component)
	}
	hooks.OnUpgradeStale = func() { p.health.MarkRebootRequired(p.component) }
	return hooks
}

func startReceiverLoop(ctx context.Context, p receiverLoopParams) {
	factory := p.connectorFactory
	if factory == nil {
		factory = func() receiver.Connector {
			recv := receiver.New(p.serviceLabel, receiverEventBuffer)
			if p.onDrop != nil {
				recv.OnDrop(p.onDrop)
			}
			return recv
		}
	}
	// Reading a launchctl exec's plists touches the user's files, which can block (a stalled mount, a pipe), so the event loop waits
	// for it only so long, one read at a time (issue #1341).
	launchdJobs := enrich.BoundedReader(enrich.ReadLaunchdJobs, launchdReadWait)
	// pending is what OnEvent gathered since the channel was last drained, written together by OnDrained (issue #1584). Both run on
	// the loop's goroutine, so it needs no lock.
	var pending [][]byte
	// The extension's reports and the filter configuration watch both reach observeProviderStatus through obs, so health, the
	// self-heal and the transition record see them in one sequence.
	obs := &providerObserver{params: p}
	hooks := receiver.LoopHooks{
		OnEvent: func(ctx context.Context, evt receiver.Event) {
			// The network extension's control messages ride the event channel because the XPC bridge only surfaces messages carrying a
			// `data` blob; they are consumed here and never uploaded. Their type is peeked at once, since ordinary telemetry (a
			// network_connect per flow) is the overwhelmingly common case.
			if p.providerLiveness {
				switch peekEventType(evt.Data) {
				case containment.StatusEventType:
					// Dropped whether or not there is a manager to record it.
					if p.containment != nil {
						p.containment.Observe(ctx, containment.DecodeStatus(evt.Data))
					}
					return
				case providerStatusEventType:
					obs.report(ctx, decodeProviderStatus(evt.Data))
					return
				}
			}
			// Fill a btm_launch_item_add event's executable_code_signing from the on-disk signing of the registered
			// executable, and an installer script's exec with the signature of its package (issue #1161): the sandboxed
			// extension cannot read either on a SIP-enabled host, so the agent (unsandboxed root, off the ES callback thread)
			// computes them here. No-op for every other event and on the linux headless build.
			data := enrich.BtmExecutableSigning(evt.Data, codesign.Evaluate)
			data = enrich.PackageScriptSigning(data, p.parentPath, pkgsign.Evaluate)
			// And a TCC permission change with the signature of the app it is about (issue #1185), found by its bundle ID.
			data = enrich.TccSubjectSigning(data, appbundle.Paths, codesign.Evaluate)
			// And a launchctl load or bootstrap with the job definitions of the plists it names (issue #1341), which the
			// server needs to link the command to the job launchd starts and a persistence detection wants to see.
			data = enrich.LaunchdJobs(data, launchdJobs)
			if p.updateTable {
				updateProcTable(p.pt, data)
			}
			pending = append(pending, data)
		},
		OnDrained: func(ctx context.Context) {
			if len(pending) == 0 {
				return
			}
			if err := p.enqueueBatch(ctx, pending); err != nil {
				p.logger.WarnContext(ctx, "enqueue", "events", len(pending), "err", err)
			}
			pending = pending[:0]
		},
	}
	if p.dispatcher != nil {
		hooks.OnConnected = p.dispatcher.Set
		if p.containment != nil {
			hooks.OnConnected = func(c receiver.Connector) { //nolint:contextcheck // the OnConnected hook carries no context to pass on
				p.dispatcher.Set(c)
				p.containment.Reconnected()
			}
		}
		hooks.OnDisconnected = p.dispatcher.Clear
	}
	hooks = withHealthHooks(hooks, p)
	// The observer forgets the session's report before health records the disconnect, so no reading can replay it in between.
	recordDisconnect := hooks.OnDisconnected
	hooks.OnDisconnected = func() {
		obs.sessionEnded()
		if recordDisconnect != nil {
			recordDisconnect()
		}
	}
	// Only the network-extension loop wires UpgradeProbe (nil for ESF): after a staged upgrade the NE's nesessionmanager-owned
	// Mach service stays bound to the terminated old version until reboot, so a sustained NE connect failure paired with a
	// pending-uninstall old version and an enabled new one means "reboot required", not "needs approval" (#399, #1598).
	hooks.UpgradeProbe = p.upgradeProbe
	hooks.UpgradeDiagnostics = p.upgradeDiagnostics
	loop := receiver.NewLoop(factory, receiver.LoopConfig{
		ServiceName:       p.serviceLabel,
		HeartbeatInterval: xpcHeartbeatInterval,
		HeartbeatTimeout:  xpcHeartbeatPingTimeout,
	}, hooks, p.logger)
	var watch sync.WaitGroup
	if p.filterConfig != nil && p.contained != nil {
		every := cmp.Or(p.filterConfigEvery, filterConfigInterval)
		watch.Go(func() { watchFilterConfig(ctx, obs, p.contained, p.filterConfig, every, p.logger) })
	}
	loop.Run(ctx)
	watch.Wait()
}

// providerStatusEventType is the control event_type the network extension broadcasts its provider liveness under. Wire contract
// shared with ProviderStatusReporter.eventType in the extension; changing one without the other silently leaves health stuck at
// "awaiting provider status".
const providerStatusEventType = "ne_provider_status"

// providerStatus is a decoded provider-liveness control message: the graded state per provider, plus the raw platform stop
// reason for stopped ones. The reasons map is nil against an extension too old to send it, which is a supported skew.
type providerStatus struct {
	Providers   map[string]string
	StopReasons map[string]int
	// Decoded distinguishes "the extension told us nothing is running" from "we could not read what it told us". Both
	// produce an empty Providers map, and health treats them the same (either way nothing is capturing), but transition
	// recording must not: feeding an undecodable report to the recorder would drop every provider from its baseline and
	// make the next valid report look like a fresh set of transitions, manufacturing tamper evidence out of a parse error.
	Decoded bool
	// FilterConfigOff is the agent's own reading, not the extension's: the content filter's configuration was last read as switched
	// off (see watchFilterConfig).
	FilterConfigOff bool
}

// peekEventType reads event_type ALONE. It runs on every network-extension event and ordinary telemetry (a network_connect per flow)
// is the overwhelmingly common case, so the common path must touch the payload as little as possible: with no payload field declared,
// encoding/json walks past it without allocating. Capturing it as a json.RawMessage would copy the payload bytes for every flow the
// host makes, and decoding it into a struct would additionally build a map.
func peekEventType(data []byte) string {
	var hdr struct {
		EventType string `json:"event_type"`
	}
	if err := json.Unmarshal(data, &hdr); err != nil {
		return ""
	}
	return hdr.EventType
}

// decodeProviderStatus decodes a message peekEventType identified as provider status.
func decodeProviderStatus(data []byte) providerStatus {
	// event_type has identified a control message, which must be kept out of the upload queue whether or not its payload
	// decodes. This second pass costs a re-parse, which is free in aggregate because it only runs on the rare control message.
	// An empty map is meaningful rather than a parse failure, because it is what the extension sends when NO provider has
	// started, the condition this whole mechanism exists to surface.
	var envelope struct {
		Payload struct {
			Providers   map[string]string `json:"providers"`
			StopReasons map[string]int    `json:"stop_reasons"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil || envelope.Payload.Providers == nil {
		return providerStatus{Providers: map[string]string{}}
	}
	// An explicitly decoded `{}` IS valid and meaningful: it is what the extension sends when no provider has started.
	return providerStatus{
		Providers:   envelope.Payload.Providers,
		StopReasons: envelope.Payload.StopReasons,
		Decoded:     true,
	}
}

// observeProviderStatus records a provider-liveness report. Whether we can RECORD the status is a separate question from whether it is
// telemetry: the caller drops the control message either way, so each nil check guards only its recording.
func observeProviderStatus(ctx context.Context, p receiverLoopParams, status providerStatus) {
	if status.Decoded {
		status.Providers = requiredProviders(status.Providers, p.contained != nil && p.contained(), status.FilterConfigOff)
	}
	if p.health != nil {
		p.health.MarkProviders(p.component, status.Providers, status.Decoded)
	}
	// Remediation reads the same report health just graded, so "what is unhealthy" and "what gets fixed" cannot drift apart
	// (issue #632).
	if p.selfHeal != nil {
		p.selfHeal.Observe(ctx, status.Providers)
	}
	// Health is level state, so it forgets a stop the moment the self-heal repairs it. This writes the transition down so the tamper
	// evidence outlives the repair (issue #684). Only a report we could actually read may move the transition baseline; see
	// providerStatus.Decoded.
	if p.transitions != nil && status.Decoded {
		p.transitions.Observe(ctx, status.Providers, status.StopReasons)
	}
}

// requiredProviders returns the providers a liveness report names, with the content filter reported stopped when the host is
// contained and either the report does not name it (issue #1540) or its configuration was read as switched off.
//
// A contained host's content filter is what isolates it, so it is not optional there. A filter whose NetworkExtension configuration
// was switched off never starts, so the extension never reports it at all, neither running nor stopped, and health, the self-heal
// and the tamper record all read the absence as "nothing to say". On edr-qa a contained host sat uncontained like that, health
// reading healthy, until the filter was enabled by hand. Reporting it stopped puts it through the same three paths as any stopped
// filter: health shows it unhealthy, the self-heal re-enables it, and its stop is recorded.
//
// A configuration switched off while the filter was starting can leave the provider reporting itself running with no flows reaching
// it (see watchFilterConfig), so filterConfigOff overrides whatever the report says.
//
// Only a report that decoded is changed, since an undecodable one arrives empty and would read as every provider missing.
func requiredProviders(providers map[string]string, contained, filterConfigOff bool) map[string]string {
	if !contained {
		return providers
	}
	if _, ok := providers[health.ProviderContentFilter]; ok && !filterConfigOff {
		return providers
	}
	out := make(map[string]string, len(providers)+1)
	maps.Copy(out, providers)
	out[health.ProviderContentFilter] = health.ProviderStopped
	return out
}

// eventHeader is a minimal struct for peeking at event_type, pid, path, and uid.
type eventHeader struct {
	EventType   string          `json:"event_type"`
	TimestampNs int64           `json:"timestamp_ns"`
	Payload     json.RawMessage `json:"payload"`
}

type execFields struct {
	PID      int32  `json:"pid"`
	Path     string `json:"path"`
	UID      uint32 `json:"uid"`
	Snapshot bool   `json:"snapshot"`
}

type exitFields struct {
	PID int32 `json:"pid"`
}

// parentPath is the executable path of pid, from the process table when it has the process and from the kernel when it does not.
// The installer-script enrichment asks it for an exec's parent, PackageKit's package_script_service. That service is an XPC
// service that stays running between installs, so after an agent restart or upgrade it is live but was never seen to exec, and
// the table alone would miss it (found on edr-dev for issue #1161). The parent is waiting on the script, so it is still running
// when the kernel is asked.
func (p receiverLoopParams) parentPath(pid int) (string, bool) {
	if p.pt != nil {
		if info, ok := p.pt.Lookup(int32(pid)); ok { //nolint:gosec // a kernel pid fits in int32
			return info.Path, true
		}
	}
	return procpath.Path(pid)
}

func updateProcTable(pt *proctable.Table, data []byte) {
	var hdr eventHeader
	if err := json.Unmarshal(data, &hdr); err != nil {
		return
	}

	switch hdr.EventType {
	case "exec":
		var fields execFields
		if err := json.Unmarshal(hdr.Payload, &fields); err != nil {
			return
		}
		pt.Update(fields.PID, proctable.ProcessInfo{
			Path:       fields.Path,
			UID:        fields.UID,
			StartTime:  hdr.TimestampNs,
			IsSnapshot: fields.Snapshot,
		})
	case "exit":
		var fields exitFields
		if err := json.Unmarshal(hdr.Payload, &fields); err != nil {
			return
		}
		pt.Remove(fields.PID)
	}
}
